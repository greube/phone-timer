package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	quiet   = 2 * time.Hour // this long without a tap, and the next start is a new service
	keepFor = 365 * 24 * time.Hour
	idForm  = "2006-01-02-150405"
)

// Current is the service being logged now.
type Current struct {
	ID      string    // its file name, without the ending
	Last    time.Time // the last tap
	Service string    // the Elvanto service it is, if it is one
	Key     string    // date and start time of its run sheet
	Sheet   *Sheet    // the last run sheet loaded, maybe for the next service
	Stopped bool      // somebody tapped Stop, so nothing is logged until Start or the next service
	Ended   bool      // the service was ended, so the next start opens a new log
	Split   bool      // a run sheet for another service was loaded, so the next start opens a new log
}

type logged struct {
	id   string
	line []byte
}

func (s *Sheet) key() string {
	if s == nil || s.Date == "" {
		return ""
	}
	return s.Date + " " + s.At
}

// tidySheet keeps only a sheet with a real date and time.
func tidySheet(s *Sheet) *Sheet {
	if s == nil {
		return nil
	}
	if _, ok := s.time(s.At); !ok {
		return nil
	}
	t := *s
	t.Name = tidy(t.Name)
	t.Items = slices.Clone(t.Items)
	for i := range t.Items {
		t.Items[i].Label, t.Items[i].Songs = tidy(t.Items[i].Label), tidySongs(t.Items[i].Songs)
	}
	return &t
}

func (s *Store) logDir() string { return filepath.Join(filepath.Dir(s.path), "log") }

// finished says whether the service being logged is long over.
func (s *Store) finished(now time.Time) bool {
	return now.Sub(s.cur.Last) > quiet && (s.cur.Stopped || s.cur.Ended || !s.going(now))
}

// recording is the service being logged now, or nothing. Call it with the lock held.
func (s *Store) recording() string {
	if s.cur.Stopped || s.cur.Ended || s.finished(s.now()) {
		return ""
	}
	return s.cur.ID
}

// openLog starts a new file.
func (s *Store) openLog(now time.Time, hand bool) {
	c := &s.cur
	open := Tap{At: now, Do: "open", Hand: hand}
	id := now
	for id.Format(idForm) <= c.ID && now.Sub(c.Last) < time.Minute { // started again in the same second
		id = id.Add(time.Second)
	}
	c.ID, c.Key, c.Last, c.Split, c.Stopped, c.Ended = id.Format(idForm), "", now, false, false, false
	s.tapped = nil
	if c.Sheet != nil && c.Sheet.Date == now.Format(time.DateOnly) {
		open.Sheet, c.Key = c.Sheet, c.Sheet.key()
	}
	s.write(open)
	go s.dropOldLogs(now)
}

// startReport is the Start button. A section already going is counted from now.
func (s *Store) startReport() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" || s.recording() != "" {
		return
	}
	now := s.now()
	s.openLog(now, true)
	if sec := s.section; sec != nil {
		tap := Tap{At: now, Do: "start", Cue: sec.Cue, Label: sec.Label, Songs: sec.Songs, Set: sec.Planned, Planned: sec.Planned, Hand: true}
		if i := s.find(sec.Cue); i >= 0 {
			tap.Set = s.cues[i].Seconds
		}
		if t := s.timer; t != nil && t.Kind == "time" {
			tap.Finish = t.End
		}
		s.write(tap)
		if !sec.Held.IsZero() {
			s.write(Tap{At: now, Do: "hold"})
		}
	}
	if s.undo != nil && s.undo.did != "start" && s.undo.did != "end" {
		s.undo = nil // the new report knows nothing of it
	}
	s.save()
}

// stopReport is the Stop button. The section and the stage carry on, unrecorded.
func (s *Store) stopReport() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recording() == "" {
		return
	}
	s.note(Tap{Do: "stop"})
	s.cur.Stopped = true
	s.save()
}

// note adds a tap to the log. Call it with the lock held, before save. Starting a timer opens a new
// service when it should; anything else tapped between services isn't logged.
func (s *Store) note(t Tap) {
	now := s.now()
	t.At = now
	c := &s.cur
	over := s.finished(now)
	if t.Do == "start" && (c.ID == "" || over || c.Split || c.Ended) {
		if c.ID != "" && !c.Stopped && !c.Ended && s.section != nil {
			s.write(Tap{At: now, Do: "end"})
		}
		s.past = s.tapped
		s.openLog(now, false)
	} else if c.ID == "" || over || c.Stopped || c.Ended {
		return
	}
	c.Last = now
	s.write(t)
}

func (s *Store) write(t Tap) {
	s.tapped = append(s.tapped, t)
	if s.path == "" {
		return
	}
	b, _ := json.Marshal(t)
	s.taps = append(s.taps, logged{s.cur.ID, append(b, '\n')})
}

// noteSheet remembers a loaded run sheet. One for a different service waits for the next start.
func (s *Store) noteSheet(sheet *Sheet) {
	if v := s.serviceByID(s.cur.Service); v == nil || sheet.key() != v.sheet().key() {
		s.cur.Service = ""
	}
	s.cur.Sheet = sheet
	k := sheet.key()
	if k != "" && s.cur.Key != "" && k != s.cur.Key {
		// After Stop, trying out next week's timers mustn't start a report.
		s.cur.Split = !s.cur.Stopped || sheet.Date == s.now().Format(time.DateOnly)
		return
	}
	t := Tap{Do: "load"}
	if sheet != nil && sheet.Date == s.now().Format(time.DateOnly) {
		t.Sheet = sheet
		s.cur.Split = false
		if s.cur.ID != "" && !s.cur.Stopped {
			s.cur.Key = k
		}
	}
	s.note(t)
}

// writeTaps runs in the background, holding fileMu.
func (s *Store) writeTaps(taps []logged) {
	for _, t := range taps {
		os.MkdirAll(s.logDir(), 0o755)
		if f, err := os.OpenFile(filepath.Join(s.logDir(), t.id+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.Write(t.line)
			f.Close()
		}
	}
}

var logID = regexp.MustCompile(`^\d{4}-\d\d-\d\d-\d{6}$`)

// logs lists the services, newest first.
func (s *Store) logs() (ids []string) {
	if s.path == "" {
		return
	}
	files, _ := os.ReadDir(s.logDir())
	for _, f := range files {
		if id := strings.TrimSuffix(f.Name(), ".jsonl"); logID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return
}

func (s *Store) readLog(id string) (taps []Tap, ok bool) {
	if s.path == "" || !logID.MatchString(id) {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(s.logDir(), id+".jsonl"))
	if err != nil {
		return nil, false
	}
	for l := range bytes.Lines(b) {
		var t Tap
		if json.Unmarshal(l, &t) == nil { // a line cut short by a power cut is skipped
			taps = append(taps, t)
		}
	}
	return taps, true
}

// serviceLog works out one service from its file.
func (s *Store) serviceLog(id string) (ServiceLog, bool) {
	s.flush()
	taps, ok := s.readLog(id)
	if !ok {
		return ServiceLog{}, false
	}
	s.mu.Lock()
	recording, now := s.recording() == id, s.now()
	running := recording && s.section != nil
	s.mu.Unlock()
	l := workOut(taps, now, running)
	l.sumUp(recording)
	return l, true
}

// dropLog removes a report that was only opened by a tap somebody took back.
func (s *Store) dropLog(id string) {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if logID.MatchString(id) {
		os.Remove(filepath.Join(s.logDir(), id+".jsonl"))
	}
}

func (s *Store) dropOldLogs(now time.Time) {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	for _, id := range s.logs() {
		if t, err := time.ParseInLocation(idForm, id, time.Local); err == nil && now.Sub(t) > keepFor {
			os.Remove(filepath.Join(s.logDir(), id+".jsonl"))
		}
	}
}

// sectionNow is how phones show the running order: the section going on, and how the earlier ones went.
// It comes from the same rules as the report, so the two always agree. Call it with the lock held.
func (s *Store) sectionNow(now time.Time) (section map[string]any, done map[string]map[string]string) {
	on := s.recording() != ""
	done = map[string]map[string]string{}
	var l ServiceLog
	if !s.cur.Split && !s.finished(now) { // otherwise the log is about a service before this list
		l = workOut(s.tapped, now, on && s.section != nil)
		l.sumUp(on)
	}
	sec := s.section
	if sec != nil {
		section = map[string]any{"cue": sec.Cue, "service": sec.Service, "label": sec.Label, "songs": sec.Songs, "ms": sec.took(now).Milliseconds(), "planned": sec.Planned, "paused": !sec.Held.IsZero(), "recording": on}
	}
	for _, g := range l.Segments {
		switch {
		case g.Gap:
		case sec != nil && g.cue == sec.Cue:
			if g.Running {
				section["ms"], section["planned"] = int64(g.prior)*1000+g.part.Milliseconds(), g.Planned
			}
		default:
			done[g.cue] = map[string]string{"result": g.Result, "says": g.Says}
		}
	}
	return
}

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
	ID    string    // its file name, without the ending
	Last  time.Time // the last tap
	Key   string    // date and start time of its run sheet
	Sheet *Sheet    // the last run sheet loaded, maybe for the next service
	Split bool      // a run sheet for another service was loaded, so the next start opens a new log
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
		t.Items[i].Label = tidy(t.Items[i].Label)
	}
	return &t
}

func (s *Store) logDir() string { return filepath.Join(filepath.Dir(s.path), "log") }

// note adds a tap to the log. Call it with the lock held, before save. Starting a timer opens a new
// service when it should; anything else tapped between services isn't logged.
func (s *Store) note(t Tap) {
	if s.path == "" {
		return
	}
	now := s.now()
	t.At = now
	c := &s.cur
	over := now.Sub(c.Last) > quiet && (s.timer == nil || s.timer.remaining(now) < -quiet)
	if t.Do == "start" && (c.ID == "" || over || c.Split) {
		if c.ID != "" && s.timer != nil {
			s.write(Tap{At: now, Do: "end"})
		}
		open := Tap{At: now, Do: "open"}
		c.ID, c.Key, c.Split = now.Format(idForm), "", false
		if c.Sheet != nil && c.Sheet.Date == now.Format(time.DateOnly) {
			open.Sheet, c.Key = c.Sheet, c.Sheet.key()
		}
		s.write(open)
		go s.dropOldLogs(now)
	} else if c.ID == "" || over {
		return
	}
	c.Last = now
	s.write(t)
}

func (s *Store) write(t Tap) {
	b, _ := json.Marshal(t)
	s.taps = append(s.taps, logged{s.cur.ID, append(b, '\n')})
}

// noteSheet remembers a loaded run sheet. One for a different service waits for the next start.
func (s *Store) noteSheet(sheet *Sheet) {
	s.cur.Sheet = sheet
	k := sheet.key()
	if k != "" && s.cur.Key != "" && k != s.cur.Key {
		s.cur.Split = true
		return
	}
	t := Tap{Do: "load"}
	if sheet != nil && sheet.Date == s.now().Format(time.DateOnly) {
		t.Sheet = sheet
		s.cur.Split = false
		if s.cur.ID != "" {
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
	running, now := s.timer != nil && s.cur.ID == id, s.now()
	s.mu.Unlock()
	return workOut(taps, now, running), true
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

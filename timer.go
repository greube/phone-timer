package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Timer is the countdown on stage. While running it is defined by End; while paused by Left.
type Timer struct {
	Cue    string        `json:"cue"`  // which saved timer started it
	Kind   string        `json:"kind"` // "length" or "time"
	Label  string        `json:"label"`
	End    time.Time     `json:"end"`
	Paused bool          `json:"paused"`
	Left   time.Duration `json:"left"`
	Hidden bool          `json:"hidden,omitempty"` // cleared from the stage, still counting
}

// Section is the part of the service going on now. Its time runs from when it started until another one
// starts or the service ends, whatever happens to the countdown on stage.
type Section struct {
	Cue     string        `json:"cue"`
	Service string        `json:"service,omitempty"`
	Label   string        `json:"label"`
	Songs   string        `json:"songs,omitempty"` // for a song set
	Start   time.Time     `json:"start"`
	Planned int           `json:"planned"`        // seconds, 0 if it has no length
	Held    time.Time     `json:"held,omitzero"`  // paused since then
	Away    time.Duration `json:"away,omitempty"` // paused before that
}

// before is what Undo goes back to.
type before struct {
	did     string // start, end, hold, go, again or drop
	timer   *Timer
	section *Section
	cur     Current // the report then
}

func (t Timer) remaining(now time.Time) time.Duration {
	if t.Paused {
		return t.Left
	}
	return t.End.Sub(now)
}

// Cue is one saved timer in the service list.
type Cue struct {
	ID      string   `json:"id"`
	Service string   `json:"service,omitempty"` // the Elvanto service it belongs to
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Seconds int      `json:"seconds"`           // 0 only for a loaded item that has no length
	Minutes int      `json:"minutes,omitempty"` // how lengths were stored before; still accepted
	At      string   `json:"at"`
	Plan    bool     `json:"plan,omitempty"` // loaded from a service run and not edited since
	From    PlanItem `json:"from,omitzero"`  // what the service run said, kept when edited, so the log can compare
}

// planned is what the service run said, or the timer's own length if it isn't from one.
func (c Cue) planned() int {
	if c.Kind == "time" && c.From.Until != "" { // it has a time to be done by, not a length
		return 0
	}
	if c.From.Seconds > 0 {
		return c.From.Seconds
	}
	return c.Seconds
}

func (c *Cue) convert() {
	if c.Seconds == 0 {
		c.Seconds = c.Minutes * 60
	}
	c.Minutes = 0
}

// PlanItem is one line of a service run.
type PlanItem struct {
	Label   string `json:"label"`
	Seconds int    `json:"seconds"`
	At      string `json:"at,omitempty"`    // planned start, 10:00:00
	Until   string `json:"until,omitempty"` // for something before the service: when it has to be done
	Songs   string `json:"songs,omitempty"` // what a song set is made of, "One · Two · Three"
}

const (
	maxCues = 100
	undoFor = 5 * time.Second // how long phones offer Undo
)

var errFull = errors.New("That's the most timers the list can hold")

var ids atomic.Uint32 // the clock alone can give the same answer twice

func newID() string { return fmt.Sprintf("%x.%x", time.Now().UnixNano(), ids.Add(1)) }

// tidySongs is tidy for a list of songs, which needs more room.
func tidySongs(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400])
	}
	return s
}

func tidy(label string) string {
	label = strings.Join(strings.Fields(label), " ")
	if r := []rune(label); len(r) > 60 {
		label = string(r[:60])
	}
	return label
}

type Settings struct {
	Screen int     `json:"screen"` // 0 = automatic, otherwise 1-based
	Height float64 `json:"height"` // percent of screen height
}

type saved struct {
	Log      Current
	Timer    *Timer
	Section  *Section
	Cues     []Cue
	Settings Settings
	Services []savedService
	Elvanto  ElvantoSet
	Read     time.Time // when Elvanto was last read
	Link     string
	Display  Display
}

type Store struct {
	mu            sync.Mutex
	timer         *Timer
	section       *Section
	undo          *before
	undoUntil     time.Time
	cues          []Cue
	services      []Service // from Elvanto, in order of time
	elvanto       ElvantoSet
	elvantoNow    ElvantoNow
	elvantoWake   chan struct{}
	elvantoLog    []string // what happened, to work out what went wrong
	set           Settings
	pc            string // tells one running copy from another, so a PC can't be linked to itself
	link          string // the PC whose timers this one shows, or "" for its own
	linked        bool   // whether it can be reached
	linkWake      chan struct{}
	far           *farBar
	display       Display // the PC that shows the bar for this one
	displaySaved  time.Time
	identifyUntil time.Time
	addressUntil  time.Time
	path          string
	ver           int           // goes up with every change
	changed       chan struct{} // closed at the next change
	unsaved       []byte
	taps          []logged // waiting to be written to the log
	tapped        []Tap    // everything tapped in the service being logged
	cur           Current
	past          []Tap      // the report before this one, in case starting it is undone
	fileMu        sync.Mutex // held while writing the file
	now           func() time.Time
	timing        timing
}

func wall() time.Time { return time.Now().Round(0) } // wall clock, so finish times follow the PC clock

func newStore(path string) *Store {
	s := &Store{pc: newID(), path: path, now: wall, set: Settings{Height: 30}, changed: make(chan struct{}), elvantoWake: make(chan struct{}, 1), linkWake: make(chan struct{}, 1)}
	if b, err := os.ReadFile(path); err == nil {
		var v saved
		if json.Unmarshal(b, &v) == nil {
			if v.Settings.Height >= 5 && v.Settings.Height <= 60 {
				s.set = v.Settings
			}
			s.cues = v.Cues
			s.cur = v.Log
			s.link, s.display = v.Link, v.Display
			s.elvanto, s.elvantoNow.Read = v.Elvanto, v.Read
			if b, err := os.ReadFile(notesFile(path)); err == nil && len(b) > 0 {
				s.elvantoLog = strings.Split(string(b), "\n")
			}
			if v.Elvanto.On {
				s.elvantoNow.State = "reading"
			}
			for _, x := range v.Services {
				x.Service.Items, x.Service.Next = x.Items, x.Next
				s.services = append(s.services, x.Service)
			}
			for i := range s.cues {
				s.cues[i].convert()
			}
			// Bring a timer back after a restart, unless it finished ages ago.
			if v.Timer != nil && v.Timer.remaining(s.now()) > -2*time.Hour {
				s.timer = v.Timer
			}
			s.section = v.Section
			if t := s.timer; t != nil && s.section == nil { // saved by a version without sections
				s.section = &Section{Cue: t.Cue, Label: t.Label, Start: s.now()}
			}
			if !s.going(s.now()) {
				s.section = nil
			}
			s.tapped, _ = s.readLog(s.cur.ID)
		}
	}
	return s
}

// notify wakes the bar and any waiting phones.
func (s *Store) notify() {
	s.ver++
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Store) changes() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// save writes in the background, so a slow disk never holds up the bar or the phones.
func (s *Store) save() {
	s.notify()
	if s.path == "" {
		return
	}
	keep := make([]savedService, len(s.services))
	for i, v := range s.services {
		keep[i] = savedService{v, v.Items, v.Next}
	}
	s.unsaved, _ = json.Marshal(saved{Services: keep, Elvanto: s.elvanto, Read: s.elvantoNow.Read, Log: s.cur, Timer: s.timer, Section: s.section, Cues: s.cues, Settings: s.set, Link: s.link, Display: s.display})
	go s.flush()
}

// flush writes the newest state, if it isn't on disk yet.
func (s *Store) flush() {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	s.mu.Lock()
	b, taps := s.unsaved, s.taps
	s.unsaved, s.taps = nil, nil
	s.mu.Unlock()
	s.writeTaps(taps)
	if b == nil {
		return
	}
	os.MkdirAll(filepath.Dir(s.path), 0o755)
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, s.path)
	}
}

// finishAt picks which 10:00 is meant: one up to an hour ago (already running over), else the next one.
func finishAt(hhmm string, now time.Time) (time.Time, error) {
	c, err := time.Parse(time.TimeOnly, hhmm)
	if err != nil {
		c, err = time.Parse("15:04", hhmm)
	}
	if err != nil {
		return time.Time{}, errors.New("Pick a finish time")
	}
	at := func(day int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+day, c.Hour(), c.Minute(), c.Second(), 0, now.Location())
	}
	for d := -1; d <= 1; d++ {
		if t := at(d); now.Sub(t) <= time.Hour {
			return t, nil
		}
	}
	return at(1), nil
}

func (s *Store) find(id string) int {
	return slices.IndexFunc(s.cues, func(c Cue) bool { return c.ID == id })
}

// saveCue adds a timer, or updates it if the ID exists. index places a new one (-1 for the end).
func (s *Store) saveCue(c Cue, index int) error {
	c.Label = tidy(c.Label)
	c.convert()
	s.mu.Lock()
	defer s.mu.Unlock()
	now, i := s.now(), s.find(c.ID)
	switch c.Kind {
	case "length":
		noLength := c.Seconds == 0 && (c.Plan || i >= 0 && s.cues[i].Kind == "length" && s.cues[i].Seconds == 0)
		if !noLength && (c.Seconds < 1 || c.Seconds > 36000) {
			return errors.New("Pick a length between 1 and 600 minutes")
		}
		c.At = ""
	case "time":
		if _, err := finishAt(c.At, now); err != nil {
			return err
		}
		c.Seconds = 0
	default:
		return errors.New("Unknown timer type")
	}
	if i >= 0 {
		old := s.cues[i]
		c.Plan, c.From, c.Service = old.Plan, old.From, old.Service
		if c != old {
			c.Plan = false
			e := Tap{Do: "edit", Cue: c.ID, Label: c.Label, Set: c.Seconds, Was: old.Seconds}
			if c.Kind == "time" {
				e.Finish, _ = finishAt(c.At, now)
			}
			s.note(e)
		}
		s.cues[i] = c
		if sec := s.section; sec != nil && sec.Cue == c.ID {
			sec.Label = c.Label
		}
		// If it's on screen right now, the edit shows straight away.
		if t := s.timer; t != nil && t.Cue == c.ID {
			t.Label = c.Label
			if c.Kind == "time" && (old.Kind != "time" || old.At != c.At) {
				t.End, _ = finishAt(c.At, now)
				t.Kind, t.Paused = "time", false
			} else if c.Kind == "length" && old.Kind == "length" {
				d := time.Duration(c.Seconds-old.Seconds) * time.Second
				t.End, t.Left = t.End.Add(d), t.Left+d
			} else if c.Kind == "length" && old.Kind == "time" {
				t.Kind, t.End = "length", now.Add(time.Duration(c.Seconds)*time.Second)
			}
		} else if t == nil && c != old && s.section != nil && s.section.Cue == c.ID { // it had no length until now
			s.timer, _ = newTimer(c, now)
		}
	} else {
		if s.serviceByID(c.Service) == nil {
			c.Service = ""
		}
		mine := s.mine(c.Service)
		if len(mine) >= maxCues {
			return errFull
		}
		if c.ID == "" || len(c.ID) > 40 {
			c.ID = newID()
		}
		if index < 0 || index >= len(mine) {
			index = len(s.cues)
		} else {
			index = s.find(mine[index].ID)
		}
		s.cues = slices.Insert(s.cues, index, c)
	}
	s.save()
	return nil
}

// loadPlan puts a service run in the list, in place of whatever is left untouched from the last one.
// The countdown on screen, and timers people added or edited, stay as they are.
func (s *Store) loadPlan(items []PlanItem, sheet *Sheet) error {
	if sheet != nil {
		sheet.Items = items
	}
	sheet = tidySheet(sheet)
	if len(items) == 0 {
		return errors.New("There's nothing to load")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	begins := ""
	if sheet != nil {
		begins = sheet.At
	}
	if err := s.place(items, "", begins); err != nil {
		return err
	}
	s.noteSheet(sheet)
	s.save()
	return nil
}

func (s *Store) deleteCue(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(id); i >= 0 {
		s.cues = slices.Delete(s.cues, i, i+1)
		s.save()
	}
}

func (s *Store) moveCue(id string, by int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return
	}
	mine := s.mine(s.cues[i].Service)
	if j := slices.IndexFunc(mine, func(c Cue) bool { return c.ID == id }) + by; j >= 0 && j < len(mine) {
		k := s.find(mine[j].ID)
		s.cues[i], s.cues[k] = s.cues[k], s.cues[i]
		s.save()
	}
}

// took is how long the section has gone for, without the time it was paused.
func (c *Section) took(now time.Time) time.Duration {
	if !c.Held.IsZero() {
		now = c.Held
	}
	return now.Sub(c.Start) - c.Away
}

// change does one of the things people can do to the section clock itself: hold it, let it go on, start it
// again from zero, or drop the section. id is the section the phone was showing, in case it has moved on.
func (s *Store) change(do, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, now := s.section, s.now()
	if c == nil || id != c.Cue {
		return
	}
	was := *c
	back := &before{do, s.timer, &was, s.cur}
	switch do {
	case "hold":
		if !c.Held.IsZero() {
			return
		}
		c.Held = now
	case "go":
		if c.Held.IsZero() {
			return
		}
		c.Away += now.Sub(c.Held)
		c.Held = time.Time{}
	case "again":
		if c.Held.IsZero() && c.took(now) < 2*time.Second {
			return // two phones tapped it together
		}
		c.Start, c.Away, c.Held = now, 0, time.Time{}
	case "drop":
		s.timer, s.section = nil, nil
	}
	s.note(Tap{Do: do})
	s.undo, s.undoUntil = back, now.Add(undoFor)
	s.save()
}

func newTimer(c Cue, now time.Time) (*Timer, error) {
	t := &Timer{Cue: c.ID, Kind: c.Kind, Label: c.Label, End: now.Add(time.Duration(c.Seconds) * time.Second)}
	if c.Kind == "time" {
		var err error
		if t.End, err = finishAt(c.At, now); err != nil {
			return nil, err
		}
	} else if c.Seconds == 0 {
		return nil, nil
	}
	return t, nil
}

// start moves the service on to a section, and starts its countdown on stage if it has a length.
func (s *Store) start(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return errors.New("That timer was deleted")
	}
	c, now := s.cues[i], s.now()
	if sec := s.section; sec != nil && sec.Cue == id && now.Sub(sec.Start) < 2*time.Second {
		return nil // two phones tapped it together
	}
	t, err := newTimer(c, now)
	if err != nil {
		return err
	}
	tap := Tap{Do: "start", Cue: c.ID, Label: c.Label, Songs: c.From.Songs, Set: c.Seconds, Planned: c.planned()}
	if c.Kind == "time" {
		tap.Finish = t.End
	}
	was := &before{"start", s.timer, s.section, s.cur}
	s.follow(c.Service)
	s.note(tap)
	s.undo, s.undoUntil = was, now.Add(undoFor) // a mis-tap can be taken back
	s.timer, s.section = t, &Section{Cue: c.ID, Service: c.Service, Label: c.Label, Songs: c.From.Songs, Start: now, Planned: c.planned()}
	s.addressUntil, s.identifyUntil = time.Time{}, time.Time{}
	s.save()
	return nil
}

func (s *Store) adjust(sec int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil {
		return
	}
	d := time.Duration(sec) * time.Second
	// Taking time off never jumps a live countdown straight into overtime.
	if r := s.timer.remaining(s.now()); r > 0 && r+d < 0 {
		d = -r
	}
	s.timer.End = s.timer.End.Add(d)
	s.timer.Left += d
	if by := int(d.Round(time.Second) / time.Second); by != 0 {
		s.note(Tap{Do: "adjust", By: by})
	}
	s.save()
}

func (s *Store) pause(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.timer
	if t == nil || t.Paused == on || t.Kind == "time" {
		return
	}
	if on {
		t.Left = t.remaining(s.now())
	} else {
		t.End = s.now().Add(t.Left)
	}
	t.Paused = on
	if on {
		s.note(Tap{Do: "pause"})
	} else {
		s.note(Tap{Do: "resume"})
	}
	s.save()
}

// hide takes the countdown off the stage, or puts it back. The section carries on either way.
func (s *Store) hide(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil || s.timer.Hidden == on {
		return
	}
	s.timer.Hidden = on
	s.note(Tap{Do: map[bool]string{true: "hide", false: "show"}[on]})
	s.save()
}

// finish ends the service: the section stops, and the stage is cleared.
func (s *Store) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.section == nil && s.timer == nil && s.recording() == "" {
		return
	}
	s.note(Tap{Do: "finish"})
	if v := s.serviceByID(s.cur.Service); v != nil { // also when one of their own timers was the last
		v.Done = true
	}
	s.cur.Ended = true
	s.undo, s.undoUntil = &before{"end", s.timer, s.section, s.cur}, s.now().Add(undoFor)
	s.timer, s.section = nil, nil
	s.save()
}

// going says whether the section, or its countdown, could still be under way rather than forgotten.
func (s *Store) going(now time.Time) bool {
	return s.timer != nil && s.timer.remaining(now) >= -quiet ||
		s.section != nil && now.Sub(s.section.Start) < quiet+time.Duration(s.section.Planned)*time.Second
}

func (s *Store) restore() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.undo != nil && s.now().Before(s.undoUntil.Add(time.Second)) { // a second more, for a tap already on its way
		if u := s.undo; u.did == "hold" || u.did == "go" || u.did == "again" { // only the section clock changed
			s.note(Tap{Do: "undo"})
			s.section.Start, s.section.Away, s.section.Held, s.undo = u.section.Start, u.section.Away, u.section.Held, nil
			s.save()
			return
		}
		if s.undo.did == "end" {
			s.cur.Ended = false
			if v := s.serviceByID(s.cur.Service); v != nil {
				v.Done = false
			}
		} else if was := s.undo.cur; was.ID != s.cur.ID { // the tap had opened a new report
			id := s.cur.ID
			s.cur, s.tapped = was, s.past
			s.taps = slices.DeleteFunc(s.taps, func(l logged) bool { return l.id == id })
			go s.dropLog(id)
		} else {
			s.cur.Service, s.cur.Sheet, s.cur.Split = was.Service, was.Sheet, was.Split
		}
		s.note(Tap{Do: "undo"})
		s.timer, s.section, s.undo = s.undo.timer, s.undo.section, nil
		s.save()
	}
}

func (s *Store) settings(v Settings) error {
	if v.Height < 5 || v.Height > 60 || v.Screen < 0 || v.Screen > 16 {
		return errors.New("Out of range")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.set = v
	s.identifyUntil = s.now().Add(5 * time.Second)
	s.save()
	return nil
}

func (s *Store) showAddress(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addressUntil = s.now().Add(d)
	s.notify()
}

// clock matches the backstage display: 03:14 counting down, -03:14 once over.
func clock(r time.Duration) (text string, over bool) {
	over = r <= 0
	n := int64((r + time.Second - 1) / time.Second)
	if over {
		n = int64(-r / time.Second)
	}
	text = fmt.Sprintf("%02d:%02d", n/60, n%60)
	if n >= 3600 {
		text = fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	if over && n > 0 {
		text = "-" + text
	}
	return
}

// nextSecond is how long until the clock text changes.
func nextSecond(left time.Duration) time.Duration {
	if d := (left%time.Second + time.Second) % time.Second; d > 0 {
		return d
	}
	return time.Second
}

// wait is how long the current frame lasts, if nobody changes anything. Never more than a second.
func (s *Store) wait() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t, _ := s.onBar(now)
	if t == nil || t.Paused || t.Hidden {
		return time.Second
	}
	return nextSecond(t.remaining(now))
}

const soon = 5 * time.Minute // from here the countdown is blue

// Frame is everything the bar needs to draw. A zero Mode means "show nothing".
type Frame struct {
	Mode  string // "", "run", "soon", "over", "paused", "address", "identify"
	Text  string
	Label string
}

func (s *Store) frame(address string) (Frame, Settings) { return s.frameIn(0, address) }

// frameIn is the frame that will be due a little later, if nobody changes anything.
func (s *Store) frameIn(d time.Duration, address string) (Frame, Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().Add(d)
	t, set := s.onBar(now)
	switch {
	case t != nil && !t.Hidden:
		txt, over := clock(t.remaining(now))
		m := "run"
		if over {
			m = "over"
		} else if t.Paused {
			m = "paused"
		} else if t.remaining(now) <= soon {
			m = "soon"
		}
		return Frame{m, txt, t.Label}, set
	case now.Before(s.identifyUntil) && s.displayed(now) == "":
		return Frame{"identify", "", "The timer will sit here"}, set
	case now.Before(s.addressUntil):
		return Frame{"address", address, ""}, set
	}
	return Frame{}, set
}

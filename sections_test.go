package main

import (
	"testing"
	"time"
)

// The section clock on phones runs until the next section, whatever happens on stage, and agrees with the report.
func TestSectionKeepsRunning(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	step := func(sec int) { now = now.Add(time.Duration(sec) * time.Second) }
	for _, c := range []Cue{{ID: "a", Label: "A", Seconds: 300}, {ID: "b", Label: "B", Seconds: 600}, {ID: "p", Label: "Pray", Plan: true}} {
		c.Kind = "length"
		if err := s.saveCue(c, -1); err != nil {
			t.Fatal(err)
		}
	}
	took := func(want int) {
		t.Helper()
		sec, _ := s.sectionNow(now)
		if sec == nil || sec["ms"] != int64(want*1000) {
			t.Fatalf("want %d s, got %v", want, sec)
		}
	}
	says := func(cue, want string) {
		t.Helper()
		if _, done := s.sectionNow(now); done[cue]["says"] != want {
			t.Fatalf("%s: want %q, got %v", cue, want, done)
		}
	}
	s.start("a")
	step(60)
	s.pause(true)
	step(60)
	s.adjust(60)
	s.pause(false)
	step(60)
	s.hide(true)
	if f, _ := s.frame(""); f.Mode != "" {
		t.Error("stage not clear")
	}
	step(60)
	took(240)
	s.hide(false)
	if f, _ := s.frame(""); f.Text != "03:00" { // 5 min + 1, less the 3 that counted
		t.Error("the countdown should have carried on out of sight", f.Text)
	}
	step(90)
	took(330)

	s.start("b")
	says("a", "0:30 over")
	step(3)
	s.restore() // wrong tap: no time lost, on either clock
	took(333)
	if _, done := s.sectionNow(now); len(done) != 0 {
		t.Error("undone section still listed", done)
	}
	s.start("b")
	step(60)
	s.start("p") // no length: the section is timed, the stage stays empty
	if s.timer != nil {
		t.Error("countdown without a length")
	}
	step(45)
	took(45)
	s.saveCue(Cue{ID: "p", Kind: "length", Label: "Pray", Seconds: 60}, -1)
	if s.timer == nil || s.timer.remaining(now) != time.Minute {
		t.Error("a length given now should start the countdown", s.timer)
	}
	s.start("b") // back to an earlier one
	step(30)
	took(90)
	says("p", "Took 0:45")

	s.finish()
	step(2)
	says("b", "8:30 under")
	s.restore()
	took(92)
	s.stopReport() // the report ends, the section doesn't
	step(10)
	if sec, _ := s.sectionNow(now); sec == nil || sec["recording"] != false || s.timer == nil {
		t.Error("stop took the section with it", sec)
	}
	s.finish()
	one(t, s, 1)
	step(60)
	s.start("a") // after End service, the next tap is a new service
	if l := one(t, s, 2); len(l.Segments) != 1 || !l.Running {
		t.Error(table(l))
	}
	if _, done := s.sectionNow(now); len(done) != 0 {
		t.Error("results from the service before", done)
	}
}

func TestTwoPhonesTapTogether(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 300}, -1)
	s.start("a")
	now = now.Add(time.Second)
	s.start("a")
	if s.timer.remaining(now) != 299*time.Second || len(s.tapped) != 2 {
		t.Error("counted twice", s.tapped)
	}
}

// A state file from before sections, with a timer still going.
func TestOldStateFile(t *testing.T) {
	now := wall()
	s := logStore(t, &now)
	s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 300, Label: "A"}, -1)
	now = now.Add(-10 * time.Minute)
	s.start("a")
	now = now.Add(10 * time.Minute)
	s.flush()
	r := newStore(s.path) // a restart keeps both clocks
	if sec, _ := r.sectionNow(now); sec == nil || sec["ms"] != int64(600000) || r.timer.remaining(now) != -5*time.Minute {
		t.Error("lost in a restart", sec, r.timer)
	}
	s.mu.Lock()
	s.section = nil
	s.save()
	s.mu.Unlock()
	s.flush()
	if r := newStore(s.path); r.section == nil || r.section.Label != "A" {
		t.Error("no section for the timer on screen")
	}
}

// What the section clock's own menu does, on phones and in the report alike, and that Undo takes each back.
func TestSectionClockMenu(t *testing.T) {
	now := wall()
	s := logStore(t, &now)
	step := func(sec int) { now = now.Add(time.Duration(sec) * time.Second) }
	s.saveCue(Cue{ID: "a", Kind: "length", Label: "A", Seconds: 300}, -1)
	s.saveCue(Cue{ID: "b", Kind: "length", Label: "B", Seconds: 600}, -1)
	sees := func(want int, paused bool) {
		t.Helper()
		for _, on := range []bool{true, false} { // the report's sum, and the one used when nothing is recorded
			stopped := s.cur.Stopped
			s.cur.Stopped = stopped || !on
			sec, _ := s.sectionNow(now)
			s.cur.Stopped = stopped
			if sec == nil || sec["ms"] != int64(want*1000) || sec["paused"] != paused {
				t.Fatalf("recording %v: want %d s, got %v", on, want, sec)
			}
		}
	}
	s.start("a")
	step(60)
	s.change("hold", "a")
	step(100)
	s.change("hold", "a") // a second phone
	step(30)
	sees(60, true)
	if s.timer.remaining(now) != 110*time.Second {
		t.Error("the stage should carry on", s.timer.remaining(now))
	}
	s.flush()
	r := newStore(s.path)
	if sec, _ := r.sectionNow(now); sec["ms"] != int64(60000) || sec["paused"] != true {
		t.Error("lost in a restart", sec)
	}
	s.change("go", "a")
	step(3)
	sees(63, false)
	s.adjust(60)
	s.restore() // the resume, not the minute
	step(7)
	sees(60, true)
	if s.timer.remaining(now) != 160*time.Second {
		t.Error("undo touched the stage", s.timer.remaining(now))
	}
	s.change("go", "a")
	step(40)
	sees(100, false)
	s.change("again", "a")
	step(3)
	sees(3, false)
	s.restore()
	sees(103, false)
	s.change("drop", "b") // a phone that's behind
	sees(103, false)
	s.change("drop", "a")
	if s.section != nil || s.timer != nil || s.recording() == "" {
		t.Error("not cleared")
	}
	step(3)
	s.restore()
	sees(106, false)
	if s.timer == nil {
		t.Error("undo should bring the stage back too")
	}
	s.start("b")
	step(120)
	s.change("drop", "b")
	step(20)
	if _, done := s.sectionNow(now); len(done) != 1 || done["a"]["says"] == "" {
		t.Error("only A was done", done)
	}
	s.finish()
	if l := one(t, s, 1); len(l.Segments) != 1 || l.Took != 106 || s.recording() != "" {
		t.Error(table(l))
	}
	s.restore() // the service goes on, with nothing running
	if s.recording() == "" || s.section != nil {
		t.Error("undo after a cleared section")
	}
}

// A report started by hand while the section clock is paused keeps it paused.
func TestReportStartedWhilePaused(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	s.saveCue(Cue{ID: "a", Kind: "length", Label: "A", Seconds: 300}, -1)
	s.start("a")
	s.stopReport()
	now = now.Add(time.Minute)
	s.change("hold", "a")
	now = now.Add(2 * time.Second)
	s.startReport()
	s.restore() // nothing to take back in the new report
	now = now.Add(time.Minute)
	if sec, _ := s.sectionNow(now); sec["paused"] != true || sec["ms"] != int64(0) {
		t.Error(sec)
	}
	if l := one(t, s, 2); len(l.Segments) != 1 || !l.Segments[0].Paused {
		t.Error(table(l))
	}
}

// A section always starts at 0:00 on phones, even when the report gives it the time of one skipped just before.
func TestSectionStartsAtZero(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	for _, id := range []string{"a", "b", "c"} {
		s.saveCue(Cue{ID: id, Kind: "length", Label: id, Seconds: 300}, -1)
	}
	for _, id := range []string{"a", "b", "c"} {
		s.start(id)
		if sec, _ := s.sectionNow(now); sec["ms"] != int64(0) {
			t.Error(id, sec["ms"])
		}
		now = now.Add(8 * time.Second)
	}
	if sec, _ := s.sectionNow(now); sec["ms"] != int64(8000) {
		t.Error(sec["ms"])
	}
}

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
	if s.timer.remaining(now) != 299*time.Second || len(s.service) != 2 {
		t.Error("counted twice", s.service)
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

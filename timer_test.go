package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		s    string
		over bool
	}{{25 * time.Minute, "25:00", false}, {25*time.Minute - time.Millisecond, "25:00", false}, {time.Millisecond, "00:01", false},
		{0, "00:00", true}, {-999 * time.Millisecond, "00:00", true}, {-time.Second, "-00:01", true}, {-194 * time.Second, "-03:14", true},
		{time.Hour, "1:00:00", false}, {59*time.Minute + 59*time.Second, "59:59", false}, {-3661 * time.Second, "-1:01:01", true}} {
		if s, o := clock(c.d); s != c.s || o != c.over {
			t.Errorf("%v: %q %v", c.d, s, o)
		}
	}
}

func TestFinishAt(t *testing.T) {
	d := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		now  time.Time
		in   string
		want time.Time
	}{{d(27, 9, 46), "10:00", d(27, 10, 0)}, {d(27, 10, 2), "10:00", d(27, 10, 0)}, {d(27, 14, 0), "10:00", d(28, 10, 0)},
		{d(27, 23, 50), "00:10", d(28, 0, 10)}, {d(27, 0, 5), "23:55", d(26, 23, 55)}} {
		if g, _ := finishAt(c.in, c.now); !g.Equal(c.want) {
			t.Errorf("%v %s: got %v", c.now, c.in, g)
		}
	}
	if _, e := finishAt("x", time.Now()); e == nil {
		t.Error("bad time accepted")
	}
}

func TestFlow(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.Local)
	p := filepath.Join(t.TempDir(), "s.json")
	s := newStore(p)
	s.now = func() time.Time { return now }
	left := func(want time.Duration) {
		t.Helper()
		if s.timer == nil || s.timer.remaining(now) != want {
			t.Fatalf("want %v got %+v", want, s.timer)
		}
	}
	s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 300, Label: " End   Rehearsal "}, -1)
	s.start("a")
	if s.timer.Label != "End Rehearsal" {
		t.Error(s.timer.Label)
	}
	now = now.Add(time.Minute)
	s.pause(true)
	now = now.Add(time.Hour)
	left(4 * time.Minute)
	s.adjust(60)
	left(5 * time.Minute)
	s.pause(false)
	now = now.Add(270 * time.Second)
	left(30 * time.Second)
	s.adjust(-60)
	left(0)
	now = now.Add(90 * time.Second)
	left(-90 * time.Second)
	s.finish()
	if f, _ := s.frame(""); f.Mode != "" {
		t.Error("still showing")
	}
	s.restore()
	left(-90 * time.Second)
	s.saveCue(Cue{ID: "b", Kind: "time", At: "12:00"}, -1)
	s.start("b")
	s.restore() // mis-tap taken back
	left(-90 * time.Second)
	s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 420, Label: "New"}, -1) // edit while on screen
	left(30 * time.Second)
	if s.timer.Label != "New" {
		t.Error("label not updated live")
	}
	s.moveCue("b", -1)
	s.moveCue("b", -1)
	if s.cues[0].ID != "b" || len(s.cues) != 2 {
		t.Error("move", s.cues)
	}
	if s.saveCue(Cue{Kind: "length"}, -1) == nil || s.saveCue(Cue{Kind: "time", At: "9"}, -1) == nil {
		t.Error("bad timer accepted")
	}
	s.start("b")
	s.pause(true) // finish times cannot be paused
	if s.timer.Paused {
		t.Error("paused")
	}
	s.timer.End = wall().Add(time.Hour)
	s.mu.Lock()
	s.save()
	s.mu.Unlock()
	s.flush()
	if r := newStore(p); r.timer == nil || !r.timer.End.Equal(s.timer.End) || len(r.cues) != 2 {
		t.Error("not restored after restart")
	}
}

func TestBlueFromFiveMinutes(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 600}, -1)
	s.start("a")
	for _, c := range []struct {
		at   time.Duration
		want Frame
	}{{299 * time.Second, Frame{"run", "05:01", ""}}, {300 * time.Second, Frame{"soon", "05:00", ""}}, {599 * time.Second, Frame{"soon", "00:01", ""}}, {603 * time.Second, Frame{"over", "-00:03", ""}}} {
		now = ten.Add(c.at)
		if f, _ := s.frame(""); f != c.want {
			t.Errorf("%v: got %v, want %v", c.at, f, c.want)
		}
	}
	now = ten.Add(400 * time.Second)
	s.pause(true)
	if f, _ := s.frame(""); f.Mode != "paused" {
		t.Error(f)
	}
}

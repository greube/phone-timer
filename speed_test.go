package main

import (
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestNextSecond(t *testing.T) {
	for _, c := range []struct{ left, want time.Duration }{
		{5 * time.Second, time.Second}, {5*time.Second - 1, time.Second - 1}, {4200 * time.Millisecond, 200 * time.Millisecond},
		{time.Millisecond, time.Millisecond}, {0, time.Second}, {-300 * time.Millisecond, 700 * time.Millisecond}, {-time.Second, time.Second}} {
		if g := nextSecond(c.left); g != c.want {
			t.Errorf("%v: got %v, want %v", c.left, g, c.want)
		}
		before, _ := clock(c.left)
		if early, _ := clock(c.left - c.want + 1); c.left != 0 && early != before {
			t.Errorf("%v: %s changed to %s before the wake", c.left, before, early)
		}
	}
}

func woken(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestEveryActionWakes(t *testing.T) {
	s := newStore("")
	do := func(name string, f func()) {
		t.Helper()
		ch := s.changes()
		if woken(ch) {
			t.Error(name, "woke early")
		}
		if f(); !woken(ch) {
			t.Error(name, "did not wake the bar")
		}
	}
	do("save", func() { s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 60}, -1) })
	do("start", func() { s.start("a") })
	do("adjust", func() { s.adjust(60) })
	do("pause", func() { s.pause(true) })
	do("resume", func() { s.pause(false) })
	do("hide", func() { s.hide(true) })
	do("show", func() { s.hide(false) })
	do("end", s.finish)
	do("undo", s.restore)
	do("settings", func() { s.settings(Settings{0, 30}) })
	do("address", func() { s.showAddress(time.Second) })
	do("load", func() { s.loadPlan([]PlanItem{{Label: "x", Seconds: 1}}, nil) })
	do("delete", func() { s.deleteCue("a") })
}

func TestPhonesHearAtOnce(t *testing.T) {
	s := newStore("")
	h := handler(s, func() []ScreenInfo { return nil })
	get := func(q string) time.Duration {
		at := time.Now()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state"+q, nil))
		return time.Since(at)
	}
	if d := get(""); d > 100*time.Millisecond {
		t.Error("plain request waited", d)
	}
	if d := get("?after=99"); d > 100*time.Millisecond {
		t.Error("out of date phone waited", d)
	}
	time.AfterFunc(50*time.Millisecond, func() { s.showAddress(time.Second) })
	if d := get("?after=0"); d < 40*time.Millisecond || d > 500*time.Millisecond {
		t.Error("change took", d)
	}
}

func TestSlowDiskHoldsNothingUp(t *testing.T) {
	s := newStore(filepath.Join(t.TempDir(), "s.json"))
	s.fileMu.Lock() // a disk that has stopped answering
	done := make(chan bool)
	go func() {
		s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 60}, -1)
		s.start("a")
		s.frame("")
		done <- true
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("waited for the disk")
	}
	s.fileMu.Unlock()
	s.flush()
	if r := newStore(s.path); r.timer == nil || len(r.cues) != 1 {
		t.Error("last change not saved")
	}
}

func TestFrameIn(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.Local)
	s := newStore("")
	s.now = func() time.Time { return now }
	s.saveCue(Cue{ID: "a", Kind: "length", Seconds: 2}, -1)
	s.start("a")
	now = now.Add(300 * time.Millisecond)
	for range 5 { // through zero and into overtime
		w := s.wait()
		next, _ := s.frameIn(w, "")
		was, _ := s.frame("")
		now = now.Add(w)
		if got, _ := s.frame(""); got != next || got == was {
			t.Error(was, next, got)
		}
	}
}

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLink(t *testing.T) {
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 200 {
			if ok() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("never: " + what)
	}
	two := func() []ScreenInfo { return []ScreenInfo{{1920, 1080, true}, {1280, 720, false}} }
	hub, stage := newStore(""), newStore(filepath.Join(t.TempDir(), "state.json"))
	defer stage.flush()
	stage.now = func() time.Time { return wall().Add(-70 * time.Minute) } // its clock is way out
	site := httptest.NewServer(handler(hub, func() []ScreenInfo { return []ScreenInfo{{800, 600, true}} }))
	defer site.Close()
	own := handler(stage, two)
	mirror := httptest.NewServer(own)
	defer mirror.Close()
	at := strings.TrimPrefix(site.URL, "http://")
	bar := func(s *Store) Frame { f, _ := s.frame("x"); return f }

	stage.settings(Settings{2, 24})
	for _, bad := range []string{"", " ", "https://a.b", "a b", "x@y", "127.0.0.1:1"} {
		if err := stage.setLink(bad); err == nil && strings.TrimSpace(bad) != "" {
			t.Error("linked to", bad)
		}
	}
	if err := stage.setLink(strings.TrimPrefix(mirror.URL, "http://")); err == nil || !strings.Contains(err.Error(), "this PC") {
		t.Error(err)
	}
	stage.saveCue(Cue{ID: "old", Kind: "length", Seconds: 60, Label: "Old"}, -1)
	stage.start("old")
	if err := stage.setLink(site.URL + "/"); err != nil {
		t.Fatal(err)
	}
	if hub.set != (Settings{2, 24}) || stage.timer != nil {
		t.Error("the bar changed size, or its old timer kept going", hub.set, stage.timer)
	}
	go followLink(stage, two)
	wait("linked", func() bool { stage.mu.Lock(); defer stage.mu.Unlock(); return stage.linked })
	if err := hub.setLink(strings.TrimPrefix(mirror.URL, "http://")); err != errMoved {
		t.Error("linked in a circle", err)
	}

	hub.saveCue(Cue{ID: "a", Kind: "length", Seconds: 600, Label: "Preaching"}, -1)
	hub.start("a")
	begun := time.Now()
	wait("on the bar", func() bool {
		return bar(stage) == Frame{"run", "10:00", "Preaching"} || bar(stage) == Frame{"run", "09:59", "Preaching"}
	})
	if took := time.Since(begun); took > 500*time.Millisecond {
		t.Error("slow to show", took)
	}
	if bar(hub).Mode != "" {
		t.Error("the bar also shows on the PC that runs everything", bar(hub))
	}
	hub.adjust(-540)
	wait("a minute left", func() bool { return strings.HasPrefix(bar(stage).Text, "00:5") || bar(stage).Text == "01:00" })
	hub.pause(true)
	wait("paused", func() bool { return bar(stage).Mode == "paused" })
	hub.pause(false)
	hub.hide(true)
	wait("cleared", func() bool { return bar(stage).Mode == "" })
	hub.hide(false)
	wait("back", func() bool { return bar(stage).Mode == "soon" })

	get := func(path string) (*http.Response, string) {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		own.ServeHTTP(w, r)
		return w.Result(), w.Body.String()
	}
	for path, to := range map[string]string{"/": site.URL + "/", "/log": site.URL + "/log"} {
		if r, _ := get(path); r.StatusCode != 302 || r.Header.Get("Location") != to {
			t.Error(path, r.StatusCode, r.Header.Get("Location"))
		}
	}
	if r, says := get("/api/state"); r.StatusCode != 410 || !strings.Contains(says, at) {
		t.Error(r.StatusCode, says)
	}
	if r, _ := get("/link"); r.StatusCode != 403 {
		t.Error("anybody can open the link page")
	}

	// The other PC goes away: the countdown carries on.
	hub.mu.Lock()
	scr := hub.display.Screens
	if hub.displayed(wall()) != "on" || hub.displayed(wall().Add(10*time.Second)) != "off" || hub.displayed(wall().AddDate(0, 2, 0)) != "" || len(scr) != 2 || !scr[0].Primary || scr[1] != (ScreenInfo{1280, 720, false}) {
		t.Error(hub.display)
	}
	hub.mu.Unlock()
	site.CloseClientConnections()
	site.Listener.Close()
	wait("noticed", func() bool { stage.mu.Lock(); defer stage.mu.Unlock(); return !stage.linked })
	was := bar(stage)
	time.Sleep(1100 * time.Millisecond)
	if f := bar(stage); f.Mode != "soon" || f.Label != "Preaching" || f.Text >= was.Text {
		t.Error("stopped counting", was, f)
	}

	// Still linked after a restart. Unlinking goes back to its own timers.
	stage.flush()
	if r := newStore(stage.path); r.link != at {
		t.Error(r.link)
	}
	if err := stage.setLink(""); err != nil || bar(stage).Mode != "" {
		t.Error(err, bar(stage))
	}
	if r, _ := get("/"); r.StatusCode != 200 {
		t.Error(r.StatusCode)
	}
	hub.displayGone()
	if bar(hub).Mode != "soon" {
		t.Error("nobody shows the bar", bar(hub))
	}
}

// The network is never quite as quick twice, and that mustn't make the seconds uneven.
func TestLinkSteady(t *testing.T) {
	now := ten
	s := newStore("")
	s.now, s.link = func() time.Time { return now }, "x"
	st := func(left time.Duration) *farState {
		f := &farState{Settings: Settings{0, 30}}
		f.Timer = &struct {
			Cue, Kind, Label string
			Paused, Hidden   bool
			Left             int64
		}{Cue: "a", Label: "A", Left: left.Milliseconds()}
		return f
	}
	s.mirror("x", st(time.Minute))
	end, ver := s.far.timer.End, s.ver
	for i := 1; i < 20; i++ {
		now = ten.Add(time.Duration(i) * 2 * time.Second)
		s.mirror("x", st(time.Minute-now.Sub(ten)+time.Duration(i%5*18)*time.Millisecond))
	}
	if s.far.timer.End != end || s.ver != ver {
		t.Error("jumpy", s.far.timer.End.Sub(end), s.ver-ver)
	}
	s.mirror("x", st(2*time.Minute))
	if r := s.far.timer.remaining(now); r != 2*time.Minute {
		t.Error("a real change was missed", r)
	}
	s.mirror("y", st(time.Hour)) // an answer from before the link changed
	if r := s.far.timer.remaining(now); r != 2*time.Minute {
		t.Error(r)
	}
}

// Pausing and resuming must show the other PC's time at once, not one from before.
func TestLinkPause(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	s.link = "x"
	hears := func(paused bool, left time.Duration, want string) {
		t.Helper()
		var st farState
		b, _ := json.Marshal(map[string]any{"timer": map[string]any{"cue": "a", "kind": "length", "paused": paused, "left": left.Milliseconds()}})
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
		s.mirror("x", &st)
		if f, _ := s.frame(""); f.Text != want {
			t.Errorf("shows %s, want %s", f.Text, want)
		}
	}
	hears(false, 10*time.Minute, "10:00")
	now = now.Add(2 * time.Second)
	hears(false, 598*time.Second+20*time.Millisecond, "09:58")
	now = now.Add(30 * time.Second)
	hears(true, 568*time.Second, "09:28")
	now = now.Add(time.Minute)
	hears(true, 568*time.Second, "09:28")
	hears(false, 568*time.Second, "09:28")
	now = now.Add(8 * time.Second)
	hears(false, 560*time.Second, "09:20")
}

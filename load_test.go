package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func names(s *Store) string {
	var n []string
	for _, c := range s.cues {
		n = append(n, c.Label)
	}
	return strings.Join(n, ",")
}

func load(t *testing.T, s *Store, items ...PlanItem) {
	t.Helper()
	if err := s.loadPlan(items, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLoadPlan(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.Local)
	s := newStore("")
	s.now = func() time.Time { return now }
	s.saveCue(Cue{ID: "mine", Kind: "length", Seconds: 60, Label: "Mine"}, -1)
	load(t, s, PlanItem{Label: " Welcome  all ", Seconds: 270}, PlanItem{Label: "Worship", Seconds: 1200}, PlanItem{Label: "Message", Seconds: 2100}, PlanItem{Label: "Pray", Seconds: 0})
	s.saveCue(Cue{ID: "last", Kind: "length", Seconds: 60, Label: "Last"}, -1)
	if names(s) != "Mine,Welcome all,Worship,Message,Pray,Last" || s.cues[1].Seconds != 270 {
		t.Fatal(s.cues)
	}
	if s.start(s.cues[4].ID) != nil || s.timer != nil || s.section.Label != "Pray" {
		t.Error("an item with no length should start its section and leave the stage empty")
	}
	s.finish()

	// Saving without a change isn't an edit; a new length is.
	w := s.cues[2]
	s.saveCue(Cue{ID: w.ID, Kind: "length", Seconds: 1200, Label: "Worship"}, -1)
	if !s.cues[2].Plan {
		t.Error("unchanged timer counted as edited")
	}
	m := s.cues[3]
	s.saveCue(Cue{ID: m.ID, Kind: "length", Seconds: 2400, Label: "Message"}, -1)
	s.start(w.ID)
	now = now.Add(time.Minute)

	load(t, s, PlanItem{Label: "Intro", Seconds: 30}, PlanItem{Label: "Worship", Seconds: 900}, PlanItem{Label: "Message", Seconds: 1800})
	if names(s) != "Mine,Intro,Worship,Message,Message,Last" {
		t.Fatal(names(s))
	}
	if s.cues[4].ID != m.ID || s.cues[4].Seconds != 2400 {
		t.Error("edited timer changed", s.cues)
	}
	if s.cues[2].ID != w.ID || s.cues[2].Seconds != 900 {
		t.Error("same item should keep its place on screen", s.cues)
	}
	if s.timer.remaining(now) != 19*time.Minute {
		t.Error("load changed the countdown", s.timer.remaining(now))
	}

	before := names(s)
	for _, bad := range [][]PlanItem{nil, {{Label: "", Seconds: 60}}, {{Label: "x", Seconds: -1}}, {{Label: "x", Seconds: 36001}}, make([]PlanItem, 101)} {
		if s.loadPlan(bad, nil) == nil || names(s) != before {
			t.Error("bad plan accepted", bad)
		}
	}
	many := make([]PlanItem, 98) // plus Mine, the edited Message and Last is 101
	for i := range many {
		many[i] = PlanItem{Label: "x", Seconds: 60}
	}
	if s.loadPlan(many, nil) == nil || names(s) != before {
		t.Error("list overfilled")
	}
}

func TestNoLength(t *testing.T) {
	s := newStore("")
	load(t, s, PlanItem{Label: "Pray", Seconds: 0})
	c := s.cues[0]
	if s.saveCue(Cue{ID: c.ID, Kind: "length", Label: "Prayer"}, -1) != nil {
		t.Error("could not rename")
	}
	if s.saveCue(Cue{ID: c.ID, Kind: "length", Label: "Prayer", Seconds: 90}, -1) != nil || s.start(c.ID) != nil {
		t.Error("could not give it a length")
	}
	if s.saveCue(Cue{ID: c.ID, Kind: "length", Label: "Prayer"}, -1) == nil {
		t.Error("length taken away")
	}
	if s.saveCue(Cue{Kind: "length", Label: "Back", Plan: true}, 0) != nil { // undoing a delete
		t.Error("could not restore")
	}
}

func TestOldState(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(p, []byte(`{"Timer":null,"Cues":[{"id":"a","label":"Worship","kind":"length","minutes":20,"at":""},{"id":"b","label":"","kind":"time","minutes":0,"at":"09:30"}],"Settings":{"screen":0,"height":30}}`), 0o644)
	s := newStore(p)
	if len(s.cues) != 2 || s.cues[0].Seconds != 1200 || s.cues[0].Minutes != 0 || s.cues[1].At != "09:30" {
		t.Error(s.cues)
	}
}

func TestLoadAPI(t *testing.T) {
	s := newStore("")
	h := handler(s, func() []ScreenInfo { return nil })
	post := func(ct, path, body string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	big := `{"items":[` + strings.Repeat(`{"label":"`+strings.Repeat("x", 60)+`","seconds":270},`, 79) + `{"label":"y","seconds":1}]}`
	if c := post("application/json", "/api/load", big); c != 200 || len(s.cues) != 80 {
		t.Error(c, len(s.cues))
	}
	if post("text/plain", "/api/load", big) != 415 {
		t.Error("other websites could load")
	}
	if c := post("application/json", "/api/save", `{"label":"n","kind":"length","seconds":95,"index":0}`); c != 200 || s.cues[0].Seconds != 95 {
		t.Error(c, s.cues[0])
	}
	if c := post("application/json", "/api/save", `{"label":"o","kind":"length","minutes":2,"index":0}`); c != 200 || s.cues[0].Seconds != 120 {
		t.Error("minutes no longer accepted", c, s.cues[0])
	}
	s.start(s.cues[0].ID)
	was := s.timer.End
	if c := post("application/json", "/api/adjust", `{"seconds":-60}`); c != 200 || was.Sub(s.timer.End) != time.Minute {
		t.Error("adjust", c, was.Sub(s.timer.End))
	}
	for _, f := range []string{"/runsheet.js", "/pdf/pdf.min.mjs", "/pdf/pdf.worker.min.mjs"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, f, nil))
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
			t.Error(f, w.Code, w.Header())
		}
	}
}

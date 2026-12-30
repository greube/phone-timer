package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func logStore(t *testing.T, now *time.Time) *Store {
	s := newStore(filepath.Join(t.TempDir(), "state.json"))
	s.now = func() time.Time { return *now }
	t.Cleanup(func() { // let background writes finish before the folder goes
		s.flush()
		s.dropOldLogs(*now)
	})
	return s
}

func one(t *testing.T, s *Store, n int) ServiceLog {
	t.Helper()
	s.flush()
	ids := s.logs()
	if len(ids) != n {
		t.Fatalf("want %d services, got %v", n, ids)
	}
	l, ok := s.serviceLog(ids[0])
	if !ok {
		t.Fatal("no log")
	}
	return l
}

func sunday(at string, items ...PlanItem) ([]PlanItem, *Sheet) {
	return items, &Sheet{Name: "Sunday AM", Date: "2026-12-27", At: at}
}

func TestLogWholeService(t *testing.T) {
	now := ten.Add(-30 * time.Minute)
	s := logStore(t, &now)
	at := func(sec int) { now = ten.Add(time.Duration(sec) * time.Second) }
	s.loadPlan(sunday("10:00:00", PlanItem{Label: "Welcome", Seconds: 180, At: "10:00:00"}, PlanItem{Label: "Preaching", Seconds: 1800, At: "10:03:00"}, PlanItem{Label: "Close", Seconds: 60, At: "10:33:00"}))
	if len(s.logs()) != 0 {
		t.Error("loading alone opened a log")
	}
	id := func(n int) string { return s.cues[n].ID }
	s.saveCue(Cue{ID: id(1), Kind: "length", Label: "Preaching", Seconds: 2100}, -1) // edited beforehand
	at(0)
	s.start(id(0))
	at(180)
	s.start(id(1))
	at(200)
	s.adjust(60)
	at(300)
	s.start(id(2)) // wrong one
	at(305)
	s.restore()
	at(400)
	s.pause(true)
	at(410)
	s.pause(false)
	at(1000)
	s.flush()
	s2 := newStore(s.path) // the program restarts mid-service
	s2.now = s.now
	at(2220)
	s2.start(id(2))
	at(2300)
	if l := one(t, s2, 1); !l.Running || !l.Segments[2].Running || l.Late != nil {
		t.Error("still going", l)
	}
	s2.finish()
	at(9000)
	l := one(t, s2, 1)
	want := "Welcome 3:00/3:00 | Preaching 34:00/30:00 [Set to 35:00 before it started; 1 min added at 10:03 AM; Stage countdown paused at 10:06 AM] | Close 1:20/1:00"
	if table(l) != want || l.Running || l.Name != "Sunday AM" || *l.Late != 260 || l.Missed != nil {
		t.Error(table(l), l.Name, *l.Late, l.Missed)
	}
	s2.flush()
}

func TestLogSplitsServices(t *testing.T) {
	now := ten.Add(-time.Hour)
	s := logStore(t, &now)
	step := func(d time.Duration) { now = now.Add(d) }
	s.saveCue(Cue{ID: "x", Kind: "length", Seconds: 600}, -1)
	s.loadPlan(sunday("09:00:00", PlanItem{Label: "A", Seconds: 60, At: "09:00:00"}))
	s.start("x")
	step(time.Minute)
	s.loadPlan(sunday("09:00:00", PlanItem{Label: "A", Seconds: 90, At: "09:00:00"})) // the same service, updated
	s.start("x")
	one(t, s, 1)
	step(time.Minute)
	s.loadPlan(sunday("11:00:00", PlanItem{Label: "A", Seconds: 60, At: "11:00:00"})) // the next one, while this one finishes
	s.adjust(60)
	step(time.Minute)
	first := s.logs()[0]
	s.start("x")
	if l := one(t, s, 2); l.Start.Hour() != 11 {
		t.Error("second service", l)
	}
	if l, _ := s.serviceLog(first); l.Running || l.Segments[0].Took != 180 || l.Segments[0].Unknown {
		t.Error("first service left open", table(l))
	}
	step(time.Minute)
	s.finish()
	step(3 * time.Hour)
	s.saveCue(Cue{ID: "x", Kind: "length", Seconds: 660}, -1) // between services, not logged
	one(t, s, 2)
	s.start("x")
	one(t, s, 3)
	step(7 * 24 * time.Hour)
	s.start("x")
	if l := one(t, s, 4); l.Name != "" {
		t.Error("used last week's run sheet", l.Name)
	}
}

func TestLogFiles(t *testing.T) {
	now := ten
	s := logStore(t, &now)
	os.MkdirAll(s.logDir(), 0o755)
	for _, n := range []string{"2025-11-01-100000", "2026-12-20-100000", "notes"} {
		os.WriteFile(filepath.Join(s.logDir(), n+".jsonl"), []byte("{\"do\":\"open\"}\n{\"do\":\"sta"), 0o644)
	}
	s.dropOldLogs(now)
	if l := s.logs(); len(l) != 1 || l[0] != "2026-12-20-100000" {
		t.Error(l)
	}
	if taps, ok := s.readLog("2026-12-20-100000"); !ok || len(taps) != 1 {
		t.Error("half a line broke it", taps)
	}
	h := handler(s, func() []ScreenInfo { return nil })
	for _, id := range []string{"../state", "..%2Fstate", "2026-12-20-999999"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/log?id="+id, nil))
		if w.Code != 404 {
			t.Error(id, w.Code)
		}
	}
	if tidySheet(&Sheet{Date: "rubbish", At: "x"}) != nil || tidySheet(nil) != nil {
		t.Error("kept a sheet with no date")
	}
}

func TestTunnelNeedsLogin(t *testing.T) {
	s := newStore("")
	h := handler(s, func() []ScreenInfo { return nil })
	try := func(method, path string, head ...string) int {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		for _, k := range head {
			r.Header.Set(k, "x")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, p := range []string{"/", "/log", "/api/state", "/api/log", "/timing"} {
		if try("GET", p) != 200 || try("GET", p, "Cf-Ray", "Cf-Access-Jwt-Assertion") != 200 {
			t.Error(p, "closed")
		}
		for _, k := range []string{"Cf-Ray", "Cf-Connecting-Ip", "Cdn-Loop"} {
			if try("GET", p, k) != 403 {
				t.Error(p, "open to the internet by", k)
			}
		}
	}
	if try("POST", "/api/clear", "Cf-Ray") != 403 || try("POST", "/api/clear") != 200 {
		t.Error("clear")
	}
}

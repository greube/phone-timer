package main

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPlanItems(t *testing.T) {
	got, sets := "", ""
	for _, i := range planItems([]planRow{{"9:50 AM", "09:00", "Pre Service - Someone", false}, {"", "", "Worship", false}, {"10:00 AM", "16:00", "One", true}, {"10:16 AM", "00:00", "Two", true},
		{"10:16 AM", "00:00", "Three", true}, {"10:16:00 AM", "01:25", "News", false}, {"10:17:25 AM", "00:00", "Pray", false}, {"10:17:25 AM", "05:16", "A - B", true}, {"10:22:41 AM", "04:00", "Four", true}, {"10:26 AM", "00:00", "Talk", false}, {"10:26:41 AM", "07:00", "Solo", true}, {"12:05 PM", "1:05:00", "Long", false}, {"1:10 PM", "71:16", "Longer", false}}) {
		got += i.Label + " " + span(i.Seconds) + " " + i.At + " | "
		sets += i.Songs + "/"
	}
	if want := "Pre Service 9:00 09:50:00 | Song set 1 16:00 10:00:00 | News 1:25 10:16:00 | Pray 0:00 10:17:25 | Song set 2 9:16 10:17:25 | Talk 0:00 10:26:00 | Solo 7:00 10:26:41 | Long 1:05:00 12:05:00 | Longer 1:11:16 13:10:00 | "; got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if sets != "/One · Two · Three///A - B · Four/////" {
		t.Error(sets)
	}
	if d, ok := longDate("Sunday, 3 January, 2027"); !ok || d != "2027-01-03" {
		t.Error(d)
	}
	for _, bad := range []string{"http://x.elvanto.com.au", "elvanto.com.au.evil.com", "https://evil.com/.elvanto.com", "x.elvanto.com:8443", "localhost", ""} {
		if u, err := elvantoSite(bad); err == nil {
			t.Error("accepted", bad, u)
		}
	}
}

func TestServices(t *testing.T) {
	now := ten.Add(-3 * time.Hour) // 7 am on Sunday 27 December
	s := logStore(t, &now)
	at := func(h, m int) { now = time.Date(2026, 12, 27, h, m, 0, 0, time.Local) }
	plan := func(more ...PlanItem) []PlanItem {
		return append([]PlanItem{{Label: "Welcome", Seconds: 180, At: "09:15:00"}, {Label: "Preaching", Seconds: 1800, At: "09:18:00"}}, more...)
	}
	early, late, next := Service{ID: "a", Name: "Early", Date: "2026-12-27", At: "09:15:00", Items: plan()}, Service{ID: "b", Name: "Late", Date: "2026-12-27", At: "11:15:00", Items: plan()}, Service{ID: "c", Name: "Next", Date: "2027-01-03", At: "10:00:00", Items: plan()}
	list := func(id string) (out string) {
		for _, c := range s.mine(id) {
			out += c.Label + " "
		}
		return strings.TrimSpace(out)
	}
	view := func(want string) {
		t.Helper()
		if got := s.suggested(now); got != want {
			t.Errorf("%s: showing %q, want %q", hm(now), got, want)
		}
	}
	s.saveCue(Cue{ID: "own", Kind: "length", Seconds: 60, Label: "Own"}, -1)
	view("")
	s.takeServices([]Service{next, late, early})
	view("a")
	if s.services[0].ID != "a" || list("a") != "Welcome Preaching" || list("") != "Own" || len(s.cues) != 7 {
		t.Fatal(s.services, s.cues)
	}
	id := func(service string, n int) string { return s.mine(service)[n].ID }

	// Changes to one service leave the others alone.
	s.saveCue(Cue{ID: "new", Service: "a", Kind: "length", Seconds: 60, Label: "Extra"}, 1)
	s.moveCue("new", -1)
	s.saveCue(Cue{ID: id("b", 1), Kind: "length", Seconds: 2400, Label: "Preaching"}, -1)
	if list("a") != "Extra Welcome Preaching" || list("b") != "Welcome Preaching" {
		t.Error(list("a"), "/", list("b"))
	}

	// Before it starts, a new plan goes straight in. After, somebody has to accept it.
	early.Items = plan(PlanItem{Label: "Close", Seconds: 60, At: "09:48:00"})
	s.takeServices([]Service{early})
	if list("a") != "Extra Welcome Preaching Close" {
		t.Error(list("a"))
	}
	at(9, 15)
	s.start(id("a", 1))
	view("a")
	at(9, 18)
	early.Items = plan(PlanItem{Label: "Altar Call", Seconds: 300, At: "09:48:00"})
	s.takeServices([]Service{early})
	if list("a") != "Extra Welcome Preaching Close" || s.serviceByID("a").Next == nil {
		t.Error("a running service changed by itself", list("a"))
	}
	s.takeNext("a")
	if list("a") != "Extra Welcome Preaching Altar Call" || s.section.Cue != id("a", 1) {
		t.Error(list("a"))
	}

	// A wrong tap in another service, taken back, leaves one report with nothing missing.
	s.start(id("a", 2))
	at(9, 28)
	s.start(id("b", 0))
	now = now.Add(3 * time.Second)
	s.restore()
	time.Sleep(20 * time.Millisecond) // the report it had opened is removed in the background
	at(9, 48)
	s.start(id("a", 3))
	at(9, 53)
	s.finish()
	l := one(t, s, 1)
	if want := "Welcome 3:00/3:00 | Preaching 30:00/30:00 | AltarCall 5:00/5:00"; table(l) != want || l.Name != "Early" || l.Late == nil || *l.Late != 0 {
		t.Errorf("%s %s\nwant %s", l.Name, table(l), want)
	}
	view("a") // still up, to look over
	at(10, 4)
	view("b")

	// The next service gets its own report.
	at(11, 15)
	s.start(id("b", 0))
	at(11, 18)
	if l := one(t, s, 2); l.Name != "Late" || l.Start.Hour() != 11 {
		t.Error(l.Name, l.Start)
	}
	s.start("own") // one of their own timers belongs to the service going on
	at(11, 19)
	s.finish()
	one(t, s, 2)
	at(11, 40)
	view("c")

	// It all survives a restart, and old services go.
	s.flush()
	r := newStore(s.path)
	r.now = s.now
	if len(r.services) != 3 || len(r.services[2].Items) != 2 || r.suggested(now) != "c" {
		t.Error(r.services)
	}
	now = now.AddDate(0, 0, 3)
	s.takeServices(nil)
	if len(s.services) != 1 || len(s.cues) != 3 {
		t.Error(s.services, s.cues)
	}
}

// Before the service, a countdown is to a time, however late somebody taps it. After, it's for a length.
func TestBeforeTheService(t *testing.T) {
	now := ten.Add(-17 * time.Minute) // 9:43
	s := logStore(t, &now)
	v := Service{ID: "a", Name: "Sunday", Date: "2026-12-27", At: "10:00:00", Items: []PlanItem{
		{Label: "Music", Seconds: 600, At: "09:40:00"}, {Label: "Video", Seconds: 570, At: "09:50:00"}, {Label: "Lights", Seconds: 30, At: "09:59:30"},
		{Label: "Doors", At: "09:59:30"}, {Label: "Songs", Seconds: 960, At: "10:00:00"}, {Label: "Welcome", Seconds: 180, At: "10:16:00"}}}
	times := func() (out string) {
		for _, c := range s.mine("a") {
			out += c.Kind + " " + c.At + " " + strconv.Itoa(c.Seconds) + " | "
		}
		return
	}
	s.takeServices([]Service{v})
	if want := "time 09:50 0 | time 09:59:30 0 | time 10:00 0 | length  0 | length  960 | length  180 | "; times() != want {
		t.Fatalf("\n got %s\nwant %s", times(), want)
	}
	cues := s.mine("a")

	s.saveCue(cues[1], -1) // opened and saved with nothing changed
	if !s.mine("a")[1].Plan {
		t.Error("counted as edited")
	}
	s.start(cues[0].ID) // 3 minutes late, and still done at 9:50
	if r := s.timer.remaining(now); r != 7*time.Minute {
		t.Error(r)
	}
	now = ten.Add(-9 * time.Minute) // a minute over
	s.start(cues[1].ID)
	if r := s.timer.remaining(now); r != 8*time.Minute+30*time.Second {
		t.Error(r)
	}
	now = ten.Add(time.Minute)
	s.start(cues[4].ID) // from here on the full length, however late
	if r := s.timer.remaining(now); r != 16*time.Minute {
		t.Error(r)
	}
	now = now.Add(16 * time.Minute)
	s.finish()
	l := one(t, s, 1)
	if g := l.Segments; len(g) != 3 || g[0].Until != "9:50 AM" || g[0].Over != 60 || g[0].Result != "over" || !g[0].Before || g[1].Over != 90 || g[2].Until != "" || g[2].Planned != 960 || g[2].Result != "ok" {
		t.Errorf("%+v", g)
	}

	// If Elvanto moves the service, what counts as before it moves too.
	w := v
	w.ID, w.Date = "b", "2027-01-03"
	s.takeServices([]Service{w})
	w.At, w.Items = "09:50:00", nil
	s.takeServices([]Service{w})
	if c := s.mine("b"); c[0].Kind != "time" || c[1].Kind != "length" || c[1].Seconds != 570 {
		t.Error(c)
	}
}

func TestElvantoSetupOnlyHere(t *testing.T) {
	h := handler(newStore(""), func() []ScreenInfo { return nil })
	try := func(from, host string, head ...string) int {
		r := httptest.NewRequest("GET", "/elvanto", nil)
		r.RemoteAddr, r.Host = from, host
		for _, k := range head {
			r.Header.Set(k, "x")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		post := httptest.NewRequest("POST", "/api/elvanto", strings.NewReader(`{"on":false}`))
		post.RemoteAddr, post.Host, post.Header = from, host, r.Header.Clone()
		post.Header.Set("Content-Type", "application/json")
		p := httptest.NewRecorder()
		h.ServeHTTP(p, post)
		if p.Code != w.Code {
			t.Error("page and button disagree", w.Code, p.Code)
		}
		return w.Code
	}
	if c := try("127.0.0.1:5", "localhost:8090"); c != 200 {
		t.Error("closed on the PC itself", c)
	}
	for name, c := range map[string]int{
		"a phone":           try("192.168.1.9:5", "192.168.1.2"),
		"a phone that lies": try("192.168.1.9:5", "localhost"),
		"another website":   try("127.0.0.1:5", "evil.example.com"),
		"a tunnel":          try("127.0.0.1:5", "localhost", "Cf-Ray", "Cf-Access-Jwt-Assertion"),
		"some other tunnel": try("127.0.0.1:5", "localhost", "X-Forwarded-For"),
	} {
		if c != 403 {
			t.Error("open to", name, c)
		}
	}
}

package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// One PC can run everything while another only shows the bar. The one with the bar is linked to the other:
// it asks for the state like a phone does, and counts on its own clock from the time that's left. So the
// two clocks needn't agree, and a lost connection doesn't stop the countdown.

//go:embed assets/link.html
var linkHTML []byte

// Display is the PC that shows the bar for this one, as last heard from.
type Display struct {
	Screens []ScreenInfo
	Seen    time.Time
}

// farBar is what the PC we're linked to wants on the bar.
type farBar struct {
	timer *Timer
	set   Settings
}

const (
	hearing   = 6 * time.Second     // a linked display asks at least every 2 seconds
	remembers = 30 * 24 * time.Hour // how long without a word until this PC shows the bar itself again
)

var linkForm = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:\d{1,5})?$`)

// linkAddress takes the phone link as somebody would type it, and leaves the name and port.
func linkAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(strings.ToLower(s), "http://"); ok {
		s = rest
	}
	s, _, _ = strings.Cut(s, "/")
	if !linkForm.MatchString(s) {
		return "", errors.New("Type the phone link of the other PC, like 192.168.1.20")
	}
	return s, nil
}

// farState is the part of the other PC's state that the bar needs.
type farState struct {
	PC       string   `json:"pc"`
	Ver      int      `json:"ver"`
	Display  string   `json:"display"`
	Settings Settings `json:"settings"`
	Timer    *struct {
		Cue, Kind, Label string
		Paused, Hidden   bool
		Left             int64 // milliseconds
	} `json:"timer"`
}

var errMoved = errors.New("That PC shows the timers of another one. Link to that one instead")

// The other PC is on the same network, so never go through a proxy, or follow it anywhere else.
var linkClient = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: time.Minute},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func askFar(address, query string) (*farState, error) {
	r, err := linkClient.Get("http://" + address + "/api/state" + query)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusGone {
		return nil, errMoved
	}
	var st farState
	if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&st) != nil || st.PC == "" || st.Settings.Height == 0 {
		return nil, errors.New("That isn't an up-to-date EastTimers")
	}
	return &st, nil
}

func tellFar(address, what string, body any) error {
	b, _ := json.Marshal(body)
	r, err := linkClient.Post("http://"+address+"/api/"+what, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Body.Close()
	return nil
}

// setLink makes this PC show another one's timers. An empty address goes back to its own.
func (s *Store) setLink(address string) error {
	s.mu.Lock()
	was, set := s.link, s.set
	s.mu.Unlock()
	if strings.TrimSpace(address) != "" {
		var err error
		if address, err = linkAddress(address); err != nil {
			return err
		}
		st, err := askFar(address, "")
		var lost *url.Error
		switch {
		case errors.As(err, &lost):
			return errors.New("Couldn't find EastTimers at " + address + ". Check it's running on that PC, and that Windows Firewall lets it through")
		case err != nil:
			return err
		case st.PC == s.pc:
			return errors.New("That's this PC. Type the phone link of the other one")
		case st.Display == "" && was == "":
			tellFar(address, "settings", set) // so the bar keeps its size and screen
		}
		s.finish() // whatever was going on here
	} else {
		address = ""
	}
	if was != "" && was != address {
		go tellFar(was, "display-gone", struct{}{})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if address != was {
		s.far, s.linked = nil, false
	}
	s.link = address
	s.undo = nil
	s.save()
	for _, c := range []chan struct{}{s.linkWake, s.elvantoWake} {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *Store) linkedTo() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.link
}

// followLink keeps the bar up to date with the other PC, for as long as the program runs.
func followLink(s *Store, screens func() []ScreenInfo) {
	ver := ""
	last := ""
	for {
		to := s.linkedTo()
		if to == "" {
			<-s.linkWake
			continue
		}
		if to != last {
			ver, last = "", to
		}
		st, err := askFar(to, "?after="+ver+"&display="+url.QueryEscape(screensText(screens())))
		if err != nil {
			ver = ""
			s.lostFar(to)
			select {
			case <-s.linkWake:
			case <-time.After(time.Second):
			}
			continue
		}
		ver = strconv.Itoa(st.Ver)
		s.mirror(to, st)
	}
}

func (s *Store) lostFar(to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link == to && s.linked {
		s.linked = false
		s.notify()
	}
}

// mirror puts what the other PC says on this one's bar.
func (s *Store) mirror(to string, st *farState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link != to {
		return
	}
	now, old := s.now(), s.far
	n := &farBar{set: st.Settings}
	if t := st.Timer; t != nil {
		left := time.Duration(t.Left) * time.Millisecond
		n.timer = &Timer{Cue: t.Cue, Kind: t.Kind, Label: t.Label, Paused: t.Paused, Hidden: t.Hidden, Left: left, End: now.Add(left)}
		if old != nil && old.timer != nil && old.timer.Paused == t.Paused { // only one of End and Left is right, so not across a pause
			// The network is never quite as quick twice. Small differences would only make the seconds uneven.
			if d := n.timer.remaining(now) - old.timer.remaining(now); d.Abs() < 100*time.Millisecond {
				n.timer.End, n.timer.Left = old.timer.End, old.timer.Left
			}
		}
	}
	if old != nil && old.set != n.set {
		s.identifyUntil = now.Add(5 * time.Second)
	}
	same := old != nil && s.linked && old.set == n.set && (old.timer == nil) == (n.timer == nil) && (n.timer == nil || *old.timer == *n.timer)
	s.far, s.linked = n, true
	if !same {
		s.notify()
	}
}

// onBar is what this PC's own bar shows.
func (s *Store) onBar(now time.Time) (*Timer, Settings) {
	switch {
	case s.link != "" && s.far == nil:
		return nil, s.set
	case s.link != "":
		if t := s.far.timer; t != nil && !s.linked && t.remaining(now) < -quiet {
			return nil, s.far.set // nobody is coming back to it
		}
		return s.far.timer, s.far.set
	case s.displayed(now) != "":
		return nil, s.set
	}
	return s.timer, s.set
}

// displayed says whether another PC shows the bar: "on", "off" while it can't be heard, or "" if none does.
func (s *Store) displayed(now time.Time) string {
	switch ago := now.Sub(s.display.Seen); {
	case s.display.Seen.IsZero() || ago > remembers:
		return ""
	case ago > hearing:
		return "off"
	}
	return "on"
}

// heard notes that a linked display asked for the state.
func (s *Store) heard(screens []ScreenInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	news := s.displayed(now) != "on" || !slices.Equal(screens, s.display.Screens)
	s.display = Display{screens, now}
	if news || now.Sub(s.displaySaved) > time.Hour {
		s.displaySaved = now
		s.save()
	}
}

func (s *Store) displayGone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.display = Display{}
	s.save()
}

// screensText and screensFrom carry a PC's screens in a web address, the main one marked: 1920x1080m,1280x720
func screensText(list []ScreenInfo) string {
	var out []string
	for _, x := range list {
		m := ""
		if x.Primary {
			m = "m"
		}
		out = append(out, fmt.Sprintf("%dx%d%s", x.W, x.H, m))
	}
	return cmp.Or(strings.Join(out, ","), "none")
}

func screensFrom(s string) []ScreenInfo {
	out := []ScreenInfo{}
	for _, p := range strings.Split(s, ",") {
		var x ScreenInfo
		p, x.Primary = strings.CutSuffix(p, "m")
		if n, _ := fmt.Sscanf(p, "%dx%d", &x.W, &x.H); n == 2 && x.W > 0 && x.H > 0 && len(out) < 16 {
			out = append(out, x)
		}
	}
	return out
}

// whenLinked sends phones on to the PC that has the timers. Only this PC's own pages stay.
func whenLinked(s *Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := s.linkedTo()
		switch p := r.URL.Path; {
		case to == "" || p == "/link" || p == "/api/link" || p == "/timing" || strings.HasPrefix(p, "/icon-"):
			next.ServeHTTP(w, r)
		case r.Method == "GET" && (p == "/" || p == "/log"):
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "http://"+to+p, http.StatusFound)
		default:
			http.Error(w, "The timers are now on http://"+to, http.StatusGone)
		}
	})
}

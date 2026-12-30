package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// This file reads services from Elvanto's own pages, in a browser window that a person signed in to.
// It opens the services list and the plans, turns the list's pages, and nothing else: it never types,
// and never sees the password or codes. elvanto.js is the only file that knows how the pages are laid out.

//go:embed assets/elvanto.js
var elvantoJS string

// ElvantoSet is what somebody set up on the PC.
type ElvantoSet struct {
	On      bool   `json:"on"`
	Address string `json:"address"` // yourchurch.elvanto.com.au
	Place   string `json:"place"`   // only services at this location
}

// ElvantoNow is how it's going, for the phones and the setup page.
type ElvantoNow struct {
	State string    `json:"state"` // "" when off, reading, signin, ok, trouble
	Says  string    `json:"says"`
	Read  time.Time `json:"read,omitzero"` // the last time it all worked
}

const (
	ahead   = 28 * 24 * time.Hour // how far ahead services are read
	apart   = 15 * time.Minute    // between readings
	dayOf   = 5 * time.Minute     // the same, on the day of a service
	breathe = 2 * time.Second     // between pages, to go easy on Elvanto
)

// elvantoSite turns what was typed into the church's Elvanto address, and refuses anything else.
func elvantoSite(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, errors.New("That doesn't look like a web address")
	}
	h := u.Hostname()
	if os.Getenv("TEST_BROWSER") != "" && h == "127.0.0.1" { // only for test/elvanto_test.py
		return &url.URL{Scheme: "http", Host: u.Host}, nil
	}
	if u.Scheme != "https" || u.Port() != "" || !(strings.HasSuffix(h, ".elvanto.com") || strings.HasSuffix(h, ".elvanto.com.au") || strings.HasSuffix(h, ".elvanto.eu")) {
		return nil, errors.New("The address should look like yourchurch.elvanto.com.au")
	}
	return &url.URL{Scheme: "https", Host: h}, nil
}

func (s *Store) setElvanto(v ElvantoSet) error {
	if v.On {
		u, err := elvantoSite(v.Address)
		if err != nil {
			return err
		}
		v.Address = u.Host
	}
	v.Place = tidy(v.Place)
	s.mu.Lock()
	defer s.mu.Unlock()
	read := s.elvantoNow.Read
	if v.Address != s.elvanto.Address {
		read = time.Time{}
	}
	s.elvanto, s.elvantoNow = v, ElvantoNow{Read: read}
	if v.On {
		s.elvantoNow.State = "reading"
	}
	s.save()
	select {
	case s.elvantoWake <- struct{}{}:
	default:
	}
	return nil
}

func (s *Store) elvantoSays(state, says string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.elvantoNow
	if !s.elvanto.On {
		return
	}
	s.elvantoNow.State, s.elvantoNow.Says = state, says
	if state == "ok" {
		s.elvantoNow.Read = s.now()
	}
	if s.elvantoNow != was {
		s.save()
	}
}

// watchElvanto keeps the services up to date for as long as the program runs. The answer closes the browser.
func watchElvanto(s *Store) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w := &watcher{s: s}
		s.mu.Lock()
		on := s.elvanto.On
		s.mu.Unlock()
		if on {
			s.keepNote("EastTimers opened")
		}
		defer func() {
			w.close()
			if w.set.On {
				s.keepNote("EastTimers closed")
			}
		}()
		for ctx.Err() == nil {
			s.mu.Lock()
			set := s.elvanto
			set.On = set.On && s.link == "" // the PC with the timers reads it
			s.mu.Unlock()
			wait := time.Hour
			if set != w.set {
				w.close()
				w.set = set
			}
			if set.On {
				wait = w.round(ctx)
			}
			select {
			case <-ctx.Done():
			case <-s.elvantoWake:
			case <-time.After(wait):
			}
		}
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second): // a restarted copy only waits 10 seconds for this one
		}
	}
}

type watcher struct {
	s      *Store
	set    ElvantoSet
	base   *url.URL
	tab    context.Context // nil while there's no browser
	shut   context.CancelFunc
	shown  bool
	fresh  bool // just opened, on the services list or its sign-in page
	failed bool // it didn't open last time either
}

var (
	errSignIn = errors.New("sign in")
	errOpen   = errors.New("The browser didn't open. If an Elvanto window is still open from before, close it")
	errAdmin  = errors.New("The browser won't open while EastTimers runs as administrator. Quit it, then open it normally")
)

// round reads everything once and says how long to wait before the next.
func (w *watcher) round(ctx context.Context) time.Duration {
	err := w.read(ctx)
	for errors.Is(err, errSignIn) && ctx.Err() == nil {
		w.note("Waiting for somebody to sign in")
		w.s.elvantoSays("signin", "Elvanto needs somebody to sign in, in the browser window on the PC")
		w.window(true)
		if !w.signedIn(ctx) {
			return time.Second // set up again, closed, or shutting down
		}
		err = w.read(ctx)
	}
	switch {
	case ctx.Err() != nil:
		return 0
	case err != nil:
		w.note("Trouble: %v. Browser still open: %v", err, w.tab != nil && w.tab.Err() == nil)
		w.s.elvantoSays("trouble", "Couldn't read Elvanto. "+err.Error())
		if w.tab != nil && w.tab.Err() != nil {
			w.close()
		}
		if errors.Is(err, errOpen) && !w.failed { // an old copy may still be closing its window
			w.failed = true
			return 30 * time.Second
		}
		return dayOf
	}
	w.failed = false
	w.window(false)
	w.s.elvantoSays("ok", "")
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	today := w.s.now().Format(time.DateOnly)
	if slices.ContainsFunc(w.s.services, func(v Service) bool { return v.Date == today }) {
		return dayOf
	}
	return apart
}

// browserPath finds Edge or Chrome, one of which every Windows PC has.
func browserPath() string {
	if p := os.Getenv("TEST_BROWSER"); p != "" {
		return p
	}
	for _, dir := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		for _, exe := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			if p := filepath.Join(dir, exe); dir != "" {
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
	}
	return ""
}

func (w *watcher) open(ctx context.Context) error {
	if w.tab != nil && w.tab.Err() == nil {
		return nil
	}
	w.close()
	var err error
	if w.base, err = elvantoSite(w.set.Address); err != nil {
		return err
	}
	exe := browserPath()
	if exe == "" {
		return errors.New("This PC has no Microsoft Edge or Google Chrome")
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	profile := filepath.Join(dir, "EastTimers", "elvanto")
	if n := closeLeftovers(profile); n > 0 {
		w.note("Closed %d left over from before", n)
	}
	w.note("Opening %s. As administrator: %v", exe, elevated())
	// The first way is exactly how the test program opened Edge, which worked. The second talks to it over
	// a local port instead of a pipe, in case something on this PC cuts the pipe.
	for _, port := range []bool{false, true} {
		var said bytes.Buffer
		out := &locked{w: &said}
		opts := []chromedp.ExecAllocatorOption{chromedp.ExecPath(exe), chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck,
			chromedp.UserDataDir(profile), // its own profile, apart from anyone's normal browsing
			chromedp.CombinedOutput(out)}
		if port {
			opts = append(opts, remote.WebSocket)
		}
		if os.Getenv("TEST_BROWSER") != "" {
			opts = append(opts, chromedp.NoSandbox, chromedp.Headless)
		}
		alloc, stop := chromedp.NewExecAllocator(context.WithoutCancel(ctx), opts...)
		tab, stopTab := chromedp.NewContext(alloc)
		w.tab, w.shut, w.shown = tab, func() { stopTab(); stop() }, true
		err = chromedp.Do(tab, chromedp.Navigate(w.base.String()+"/admin/services/"))
		if err == nil {
			w.fresh = true
			w.note("It opened. Over a port: %v", port)
			return nil
		}
		c := chromedp.FromContext(tab)
		w.note("Over a port: %v. Browser running: %v. %v", port, c != nil && c.Browser != nil && tab.Err() == nil, err)
		out.mu.Lock()
		w.note("It said: %s", said.String())
		out.mu.Unlock()
		if c != nil && c.Browser != nil && tab.Err() == nil { // the browser is fine, the page isn't
			return fmt.Errorf("The page didn't open. %w", err)
		}
		w.close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if elevated() {
		return errAdmin
	}
	return errOpen
}

// locked lets the browser's output be kept while it's still writing. Only the start matters.
type locked struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (l *locked) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w.Len() < 4<<10 {
		l.w.Write(b)
	}
	return len(b), nil
}

// note keeps what happened, for the details on the setup page. Nothing from inside Elvanto's pages goes in.
func (w *watcher) note(format string, args ...any) {
	s := fmt.Sprintf(format, args...)
	if home, err := os.UserHomeDir(); err == nil {
		s = strings.ReplaceAll(s, home, "~")
	}
	if w.base != nil {
		s = strings.ReplaceAll(s, w.base.Host, "(elvanto)")
	}
	w.s.keepNote(s)
}

func notesFile(state string) string { return filepath.Join(filepath.Dir(state), "elvanto-details.txt") }

// keepNote also writes it down, because what went wrong last time is lost with a restart otherwise.
func (s *Store) keepNote(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.elvantoLog = append(s.elvantoLog, s.now().Format("2 Jan 15:04:05  ")+strings.TrimSpace(what))
	if n := len(s.elvantoLog); n > 200 {
		s.elvantoLog = s.elvantoLog[n-200:]
	}
	if s.path != "" {
		os.WriteFile(notesFile(s.path), []byte(strings.Join(s.elvantoLog, "\n")), 0o600)
	}
}

// close shuts the browser gently, so it keeps the login.
func (w *watcher) close() {
	if w.tab == nil {
		return
	}
	if w.tab.Err() == nil {
		c, stop := context.WithTimeout(w.tab, 4*time.Second)
		chromedp.Cancel(c)
		stop()
	}
	w.shut()
	w.tab = nil
}

// window brings the browser forward for signing in, and puts it away after.
func (w *watcher) window(show bool) {
	if w.shown == show || w.tab == nil {
		return
	}
	state := browser.WindowStateMinimized
	if show {
		state = browser.WindowStateNormal
	}
	c, stop := context.WithTimeout(w.tab, 5*time.Second)
	defer stop()
	at, err := chromedp.Call(c, browser.GetWindowForTarget, browser.GetWindowForTargetParams{})
	if err == nil {
		_, err = chromedp.Call(c, browser.SetWindowBounds, browser.SetWindowBoundsParams{WindowID: at.WindowID, Bounds: &browser.Bounds{WindowState: state}})
	}
	if err == nil {
		w.shown = show
	}
}

// brief runs something in the tab with a time limit, and drops it when the program is closing.
func brief[T any](ctx, c context.Context, a chromedp.Action[T]) (T, error) {
	short, stop := context.WithTimeout(c, 45*time.Second)
	defer stop()
	defer context.AfterFunc(ctx, stop)()
	v, err := chromedp.Run(short, a)
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New("It took too long to answer")
	} else if c.Err() != nil {
		err = errors.New("Its browser window was closed")
	}
	return v, err
}

// What elvanto.js answers.
type (
	where struct {
		Host, Path string
		In         bool // signed in for certain: Elvanto's own menu is there
		SignIn     bool // a sign-in page, or anything else that isn't Elvanto's admin area
	}
	listRow struct {
		ID, Name, Plan, Date, Time, Place string
	}
	listPage struct {
		Ready, More bool
		Rows        []listRow
	}
	planRow struct {
		Time, Length, Label string
		Song                bool
	}
	planPage struct {
		Ready bool
		Rows  []planRow
	}
)

func look[T any](ctx context.Context, w *watcher, what string) (T, error) {
	return brief(ctx, w.tab, chromedp.Evaluate[T]("("+elvantoJS+")('"+what+"')"))
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// signedIn waits for the person, without touching the page. It gives up if the setup changes.
func (w *watcher) signedIn(ctx context.Context) bool {
	was := ""
	for pause(ctx, 2*time.Second) {
		w.s.mu.Lock()
		same := w.s.elvanto == w.set
		w.s.mu.Unlock()
		if !same || w.tab.Err() != nil {
			return false
		}
		at, err := look[where](ctx, w, "where")
		if err != nil || at.Host != w.base.Host {
			continue
		}
		if at.In {
			w.note("Signed in, at %s", at.Path)
			return true
		}
		if at.Path != was {
			w.note("Still signing in, at %s", at.Path)
			was = at.Path
		}
	}
	return false
}

// visit opens a page of the church's own Elvanto and waits for it to be ready.
func visit[T any](ctx context.Context, w *watcher, path, what string, ready func(T) bool) (T, error) {
	var none T
	to, err := w.base.Parse(path)
	if err != nil || to.Host != w.base.Host || to.Scheme != w.base.Scheme || !strings.HasPrefix(to.Path, "/admin/services/") {
		return none, errors.New("A link went somewhere unexpected")
	}
	if w.fresh && path == "/admin/services/" { // loading it again could wipe what somebody is typing
		w.fresh = false
		return until(ctx, w, what, ready)
	}
	if !pause(ctx, breathe) {
		return none, ctx.Err()
	}
	if _, err := brief(ctx, w.tab, chromedp.Navigate(to.String())); err != nil {
		return none, err
	}
	return until(ctx, w, what, ready)
}

func until[T any](ctx context.Context, w *watcher, what string, ready func(T) bool) (T, error) {
	var none T
	in := false
	for range 40 {
		if !pause(ctx, 500*time.Millisecond) {
			return none, ctx.Err()
		}
		at, err := look[where](ctx, w, "where")
		if err != nil {
			if w.tab.Err() != nil {
				return none, err
			}
			continue // between pages
		}
		in = at.In
		if at.Host != w.base.Host || at.SignIn {
			w.note("A sign-in page, at %s", at.Path)
			return none, errSignIn
		}
		if v, err := look[T](ctx, w, what); err == nil && ready(v) {
			return v, nil
		}
	}
	if !in { // most likely part of signing in, such as the 2FA page
		return none, errSignIn
	}
	return none, errors.New("Its pages look different from what was expected")
}

func (w *watcher) read(ctx context.Context) error {
	if err := w.open(ctx); err != nil {
		return err
	}
	now := w.s.now()
	last := now.Add(ahead).Format(time.DateOnly)
	page, err := visit(ctx, w, "/admin/services/", "list", func(p listPage) bool { return p.Ready })
	var found []Service
	var plans []string
	read := 0
	for n := 0; err == nil; n++ {
		further := false
		for _, r := range page.Rows {
			day, ok := longDate(r.Date)
			at, fine := clockTime(r.Time)
			if !ok || !fine || r.ID == "" {
				continue
			}
			read++
			further = day > last
			if further || day < now.Format(time.DateOnly) || !strings.Contains(strings.ToLower(r.Place), strings.ToLower(w.set.Place)) {
				continue
			}
			found, plans = append(found, Service{ID: r.ID, Name: r.Name, Date: day, At: at}), append(plans, r.Plan)
		}
		if len(page.Rows) > 0 && read == 0 {
			return errors.New("Its services list looks different from what was expected")
		}
		if further || !page.More || n >= 20 {
			break
		}
		first := page.Rows[0].ID
		if !pause(ctx, breathe) {
			return ctx.Err()
		}
		if _, err = look[bool](ctx, w, "next"); err == nil {
			page, err = until(ctx, w, "list", func(p listPage) bool { return p.Ready && len(p.Rows) > 0 && p.Rows[0].ID != first })
		}
	}
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return fmt.Errorf("It has no services at %q in the next 4 weeks. Check the location, and that the Elvanto window shows Upcoming Services", w.set.Place)
	}
	w.note("Found %d services", len(found))
	w.s.takeServices(found) // the list shows at once; the plans follow
	for i, v := range found {
		p, err := visit(ctx, w, plans[i], "plan", func(p planPage) bool { return p.Ready })
		if err != nil {
			return err
		}
		v.Items = planItems(p.Rows)
		if len(p.Rows) > 0 && len(v.Items) == 0 {
			return errors.New("Its plans look different from what was expected")
		}
		w.s.takeServices([]Service{v})
	}
	return nil
}

var longDay = regexp.MustCompile(`(\d{1,2}) (\p{L}+),? (\d{4})`)

// longDate reads "Sunday, 3 January, 2027".
func longDate(s string) (string, bool) {
	m := longDay.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	t, err := time.Parse("2 January 2006", m[1]+" "+m[2]+" "+m[3])
	return t.Format(time.DateOnly), err == nil
}

// clockTime reads "10:00 AM" or "10:05:16 AM" as 10:05:16.
func clockTime(s string) (string, bool) {
	s = strings.ToUpper(strings.Join(strings.Fields(s), " "))
	for _, form := range []string{"3:04 PM", "3:04:05 PM", "15:04", "15:04:05"} {
		if t, err := time.Parse(form, s); err == nil {
			return t.Format(time.TimeOnly), true
		}
	}
	return "", false
}

// lengthOf reads "05:16", "71:16" or "1:05:00".
func lengthOf(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	n := 0
	for _, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return 0, false
		}
		n = n*60 + v
	}
	return n, true
}

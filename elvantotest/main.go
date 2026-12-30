// Elvanto test: finds out whether a signed-in browser on the 24/7 PC can read Elvanto by itself.
//
// The person signs in and opens two pages. This notes how those pages are laid out, with the words
// scrambled, then opens them again every half hour to see how long the login lasts.
// It only opens pages. It never looks at the sign-in page beyond its address, and never clicks or types.
package main

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

//go:embed layout.js
var layoutJS string

const resultFile = "Elvanto test result.txt"

var in = bufio.NewReader(os.Stdin)

func ask(s string) string {
	fmt.Print("\n" + s + " ")
	t, err := in.ReadString('\n')
	if err != nil && t == "" {
		os.Exit(1)
	}
	return strings.TrimSpace(t)
}

// site turns what was typed into the church's Elvanto address, and refuses anything else.
func site(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, errors.New("That doesn't look like a web address")
	}
	h, local := u.Hostname(), u.Hostname() == "localhost" // localhost is only for trying this out
	if !local && (u.Scheme != "https" || !(strings.HasSuffix(h, ".elvanto.com") || strings.HasSuffix(h, ".elvanto.com.au") || strings.HasSuffix(h, ".elvanto.eu"))) {
		return nil, errors.New("It should look like yourchurch.elvanto.com.au")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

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

func note(f string, a ...any) {
	s := fmt.Sprintf(f, a...)
	fmt.Println(s)
	w, err := os.OpenFile(resultFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Println("Couldn't write the result file:", err)
		return
	}
	defer w.Close()
	fmt.Fprintln(w, time.Now().Format("2006-01-02 15:04"), " ", s)
}

type page struct {
	URL     string `json:"url"`
	Visible bool   `json:"visible"`
	Login   bool   `json:"login"`
}

const lookJS = `({url:location.href,visible:document.visibilityState==='visible',login:!!document.querySelector('input[type=password]')})`

type tester struct {
	base *url.URL
	main context.Context
	tabs map[target.ID]context.Context
}

// front is the Elvanto tab the person is looking at, leaving out a page already noted.
func (t *tester) front(noted string) (context.Context, page, error) {
	list, err := chromedp.Targets(t.main)
	if err != nil {
		return nil, page{}, err
	}
	for _, i := range list {
		u, err := url.Parse(i.URL)
		if i.Type != "page" || err != nil || u.Host != t.base.Host {
			continue
		}
		if t.tabs[i.TargetID] == nil {
			t.tabs[i.TargetID], _ = chromedp.NewContext(t.main, chromedp.WithTargetID(i.TargetID))
		}
		c := t.tabs[i.TargetID]
		if p, err := brief(c, chromedp.Evaluate[page](lookJS)); err == nil && p.Visible && (noted == "" || path(p.URL) != path(noted)) {
			return c, p, nil
		}
	}
	if noted != "" {
		return nil, page{}, errors.New("I can't see a new page yet, only the services list")
	}
	return nil, page{}, errors.New("I can't see an Elvanto page in that window")
}

// brief runs something with a time limit. The first Do ties the tab to c, so the limit doesn't close it.
func brief[T any](c context.Context, a chromedp.Action[T]) (T, error) {
	var none T
	if err := chromedp.Do(c); err != nil {
		return none, err
	}
	short, stop := context.WithTimeout(c, 45*time.Second)
	defer stop()
	v, err := chromedp.Run(short, a)
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New("Elvanto took too long to answer")
	}
	return v, err
}

func path(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return "?"
	}
	return strings.TrimSuffix(u.Path, "/")
}

// capture waits for the person to open a page, then notes its layout.
func (t *tester) capture(name, how, noted string) string {
	for {
		ask(how + "\nThen press Enter here.")
		c, p, err := t.front(noted)
		if err == nil && p.Login {
			err = errors.New("That's still the sign-in page")
		}
		if isPlan := strings.Contains(path(p.URL), "service_plan"); err == nil && isPlan != (noted != "") {
			err = errors.New("That's a plan. I need the services list first")
			if !isPlan {
				err = errors.New("That isn't a service plan")
			}
		}
		var layout string
		if err == nil {
			layout, err = brief(c, chromedp.Evaluate[string](layoutJS))
		}
		if err != nil {
			fmt.Println(err.Error() + ". Please try again.")
			continue
		}
		note("LAYOUT of %s, %s, names scrambled:\n%s\n", name, path(p.URL), layout)
		return p.URL
	}
}

// signedIn opens a page again and says whether Elvanto still shows it.
func signedIn(c context.Context, want string) (bool, error) {
	if _, err := brief(c, chromedp.Navigate(want)); err != nil {
		return false, err
	}
	time.Sleep(3 * time.Second) // a signed-out page may only move to the sign-in page after loading
	p, err := brief(c, chromedp.Evaluate[page](lookJS))
	if err != nil {
		return false, err
	}
	return !p.Login && path(p.URL) == path(want), nil
}

func run() error {
	every := flag.Duration("every", 30*time.Minute, "how often to check the login")
	flag.Parse()
	fmt.Println("ELVANTO TEST\n\nThis checks whether EastTimers can read Elvanto from this PC.\nIt only looks at pages. It changes nothing, and never sees your password or codes.")
	exe := browserPath()
	if exe == "" {
		return errors.New("Couldn't find Microsoft Edge or Google Chrome on this PC")
	}
	var base *url.URL
	for base == nil {
		var err error
		if base, err = site(ask("Your church's Elvanto address, such as yourchurch.elvanto.com.au:")); err != nil {
			fmt.Println(err.Error() + ". Please try again.")
		}
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	opts := []chromedp.ExecAllocatorOption{chromedp.ExecPath(exe), chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("disable-sync", true), chromedp.Flag("disable-extensions", true), // Edge can bring in the Windows user's own
		chromedp.UserDataDir(filepath.Join(dir, "EastTimers", "elvanto-test"))} // its own profile, apart from anyone's normal browsing
	if os.Getenv("TEST_BROWSER") != "" {
		opts = append(opts, chromedp.NoSandbox, chromedp.Headless)
	}
	alloc, stop := chromedp.NewExecAllocator(context.Background(), opts...)
	defer stop()
	main, stopMain := chromedp.NewContext(alloc)
	defer stopMain()
	t := &tester{base: base, main: main, tabs: map[target.ID]context.Context{}}
	if err := chromedp.Do(main, chromedp.Navigate(base.String()+"/admin/services/")); err != nil {
		return fmt.Errorf("Couldn't open Elvanto: %w", err)
	}
	t.tabs[chromedp.FromContext(main).Target.TargetID] = main

	fmt.Println("\nA browser window has opened.")
	list := t.capture("the services list", "1. In that window, sign in to Elvanto yourself, including your 2FA code.\n   If there's a box to stay signed in or trust this device, tick it.\n   Go to Services and search for Clayton.", "")
	plan := t.capture("a service plan", "2. Click a coming service in that list and open its Plan tab.", list)

	check, stopCheck := chromedp.NewContext(main)
	defer stopCheck()
	fmt.Printf("\nThat's all from you. Leave this window and the browser open, for a few days if you can.\nI'll check the login every %v and write it down.\nThe result is in: %s\n\n", *every, resultFile)
	began := time.Now()
	for {
		for _, p := range [][2]string{{"Services list", list}, {"Plan", plan}} {
			name := p[0]
			ok, err := signedIn(check, p[1])
			switch {
			case main.Err() != nil:
				note("The browser was closed after %v.", time.Since(began).Round(time.Minute))
				return nil
			case err != nil:
				note("%s: couldn't check. %v", name, err)
			case ok:
				note("%s opened by itself, still signed in after %v.", name, time.Since(began).Round(time.Minute))
			default:
				note("%s: SIGNED OUT after %v.", name, time.Since(began).Round(time.Minute))
				return nil
			}
		}
		select {
		case <-time.After(*every):
		case <-main.Done():
		}
	}
}

func main() {
	if err := run(); err != nil {
		note("STOPPED: %v", err)
	}
	ask("Finished. Press Enter to close.")
}

package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed assets/phone.html
var phoneHTML []byte

//go:embed assets/log.html
var logHTML []byte

//go:embed assets/elvanto.html
var elvantoHTML []byte

//go:embed assets/runsheet.js
var runsheetJS []byte

//go:embed assets/pdf/pdf.min.mjs
var pdfJS []byte

//go:embed assets/pdf/pdf.worker.min.mjs
var pdfWorkerJS []byte

// icons and the name for a phone's home screen. The pictures are made from assets/icon.svg.
//
//go:embed assets/app.webmanifest assets/icon-*.png
var appFiles embed.FS

type ScreenInfo struct {
	W       int  `json:"w"`
	H       int  `json:"h"`
	Primary bool `json:"primary"`
}

func handler(s *Store, screens func() []ScreenInfo) http.Handler {
	mux := http.NewServeMux()
	for path, html := range map[string][]byte{"/{$}": phoneHTML, "/log": logHTML} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(html)
		})
	}
	for name, kind := range map[string]string{"app.webmanifest": "application/manifest+json", "icon-180.png": "image/png", "icon-192.png": "image/png", "icon-512.png": "image/png"} {
		b, _ := appFiles.ReadFile("assets/" + name)
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", kind)
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(b)
		})
	}
	mux.HandleFunc("GET /elvanto", func(w http.ResponseWriter, r *http.Request) {
		if !onThisPC(r) {
			http.Error(w, "This page only opens on the PC that runs EastTimers.", http.StatusForbidden)
			return
		}
		s.mu.Lock()
		set, _ := json.Marshal(s.elvanto)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(bytes.Replace(elvantoHTML, []byte("/*SET*/null"), set, 1)) // Marshal escapes < and >
	})
	mux.HandleFunc("GET /elvanto/details", func(w http.ResponseWriter, r *http.Request) {
		if !onThisPC(r) {
			http.Error(w, "This page only opens on the PC that runs EastTimers.", http.StatusForbidden)
			return
		}
		s.mu.Lock()
		all := strings.Join(s.elvantoLog, "\n")
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintln(w, all)
	})
	// The list of services, or one of them worked out.
	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) {
		s.flush()
		s.mu.Lock()
		on := s.recording()
		s.mu.Unlock()
		var out any = map[string]any{"ids": append([]string{}, s.logs()...), "recording": on}
		if id := r.URL.Query().Get("id"); id != "" {
			l, ok := s.serviceLog(id)
			if !ok {
				http.Error(w, "That service isn't in the log", 404)
				return
			}
			out = l
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /api/report.pdf", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		l, ok := s.serviceLog(id)
		if !ok {
			http.Error(w, "That service isn't in the log", 404)
			return
		}
		b, err := l.pdf()
		if err != nil {
			http.Error(w, "Couldn't make the PDF: "+err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="Service report `+l.Start.Format("2006-01-02 1504")+`.pdf"`)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	for path, js := range map[string][]byte{"/runsheet.js": runsheetJS, "/pdf/pdf.min.mjs": pdfJS, "/pdf/pdf.worker.min.mjs": pdfWorkerJS} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(js)
		})
	}
	mux.HandleFunc("GET /timing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, s.timing.String())
	})
	state := func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		now := s.now()
		view := s.suggested(now) // the service to show, unless the phone has picked one
		if q := r.URL.Query(); q.Has("service") && (q.Get("service") == "" || s.serviceByID(q.Get("service")) != nil) {
			view = q.Get("service")
		}
		_, off := now.Zone()
		list, elsewhere := screens(), s.displayed(now)
		if elsewhere != "" {
			list = s.display.Screens
		}
		undo, did := int64(0), "" // milliseconds left to undo
		if s.undo != nil {
			did = s.undo.did
			undo = max(0, s.undoUntil.Sub(now).Milliseconds())
		}
		out := map[string]any{"ver": s.ver, "now": now.UnixMilli(), "tz": off, "settings": s.set, "screens": list,
			"pc": s.pc, "display": elsewhere,
			"cues": append([]Cue{}, s.mine(view)...),
			"view": view, "services": append([]Service{}, s.services...), "changed": s.serviceByID(view) != nil && s.serviceByID(view).Next != nil,
			"elvanto":   s.elvantoNow,
			"recording": s.recording() != "",
			"undo":      undo, "did": did}
		section, done := s.sectionNow(now)
		out["section"], out["done"] = section, done
		if t := s.timer; t != nil {
			out["timer"] = map[string]any{"cue": t.Cue, "kind": t.Kind, "label": t.Label, "paused": t.Paused, "hidden": t.Hidden,
				"left": t.remaining(now).Milliseconds()}
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(out)
	}
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		if d := r.URL.Query().Get("display"); d != "" {
			s.heard(screensFrom(d))
		}
		// A phone that says what it has seen is answered at the next change, so it shows at once.
		s.mu.Lock()
		same, ch := r.URL.Query().Get("after") == strconv.Itoa(s.ver), s.changed
		s.mu.Unlock()
		if same {
			select {
			case <-ch:
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		state(w, r)
	})
	mux.HandleFunc("POST /api/{do}", func(w http.ResponseWriter, r *http.Request) {
		// Requiring JSON stops other websites from pressing the buttons.
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "JSON only", http.StatusUnsupportedMediaType)
			return
		}
		var b struct {
			Cue    // its seconds is also how far adjust moves
			Index  int
			By     int
			Screen int
			Height float64
			Items  []PlanItem
			Sheet  *Sheet
			ElvantoSet
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b) != nil {
			http.Error(w, "Bad request", 400)
			return
		}
		var err error
		switch r.PathValue("do") {
		case "start":
			err = s.start(b.ID)
		case "save":
			err = s.saveCue(b.Cue, b.Index)
		case "load":
			err = s.loadPlan(b.Items, b.Sheet)
		case "delete":
			s.deleteCue(b.ID)
		case "move":
			s.moveCue(b.ID, b.By)
		case "adjust":
			s.adjust(b.Seconds)
		case "pause":
			s.pause(true)
		case "resume":
			s.pause(false)
		case "hold", "go", "again", "drop":
			s.change(r.PathValue("do"), b.ID)
		case "clear":
			s.hide(true)
		case "show":
			s.hide(false)
		case "take-plan":
			err = s.takeNext(b.ID)
		case "elvanto":
			if !onThisPC(r) {
				http.Error(w, "Set up Elvanto on the PC itself: right-click the tray icon and choose Elvanto.", http.StatusForbidden)
				return
			}
			err = s.setElvanto(b.ElvantoSet)
		case "display-gone":
			s.displayGone()
		case "end":
			s.finish()
		case "report-start":
			s.startReport()
		case "report-stop":
			s.stopReport()
		case "undo":
			s.restore()
		case "settings":
			err = s.settings(Settings{b.Screen, b.Height})
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		state(w, r)
	})
	mux.HandleFunc("GET /link", func(w http.ResponseWriter, r *http.Request) {
		if !onThisPC(r) {
			http.Error(w, "This page only opens on the PC itself.", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(linkHTML)
	})
	link := func(w http.ResponseWriter, r *http.Request) {
		if !onThisPC(r) || r.Method == "POST" && r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "Link the PCs on the PC itself: right-click the tray icon.", http.StatusForbidden)
			return
		}
		if r.Method == "POST" {
			var b struct{ Address string }
			err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b)
			if err == nil {
				err = s.setLink(b.Address)
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		s.mu.Lock()
		out := map[string]any{"link": s.link, "linked": s.linked}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(out)
	}
	mux.HandleFunc("GET /api/link", link)
	mux.HandleFunc("POST /api/link", link)
	return needLogin(whenLinked(s, mux))
}

// needLogin turns away anything that came through a Cloudflare Tunnel without a Cloudflare Access login,
// because there is no PIN here. It catches a forgotten setting. It doesn't check the login itself:
// Access and the tunnel's "Protect with Access" setting do that.
func needLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header
		if (h.Get("Cf-Ray") != "" || h.Get("Cf-Connecting-Ip") != "" || h.Get("Cdn-Loop") != "") && h.Get("Cf-Access-Jwt-Assertion") == "" {
			http.Error(w, "EastTimers is closed to the internet until a login is set up. Turn on Cloudflare Access for this address.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// onThisPC is whether a request comes from a browser on this PC. A tunnel also connects from here, so
// anything that came through Cloudflare doesn't count, nor does a website that points its own name here.
func onThisPC(r *http.Request) bool {
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	name := r.Host
	if h, _, err := net.SplitHostPort(name); err == nil {
		name = h
	}
	h := r.Header
	return net.ParseIP(from).IsLoopback() && (name == "localhost" || name == "127.0.0.1") &&
		h.Get("Cf-Ray") == "" && h.Get("Cf-Connecting-Ip") == "" && h.Get("Cdn-Loop") == "" && h.Get("X-Forwarded-For") == ""
}

// listen takes the first free port. After a restart it first waits for the old one to come free.
func listen(old int) (net.Listener, int, error) {
	var err error
	for i := 0; old > 0 && i < 50; i++ {
		if l, err := net.Listen("tcp4", fmt.Sprintf(":%d", old)); err == nil {
			return l, old, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, p := range []int{80, 8090, 8091, 8092} {
		var l net.Listener
		if l, err = net.Listen("tcp4", fmt.Sprintf(":%d", p)); err == nil {
			return l, p, nil
		}
	}
	return nil, 0, err
}

// addresses lists this PC's network addresses, the one used for normal traffic first.
func addresses(port int) (out []string) {
	main := ""
	if c, err := net.Dial("udp4", "8.8.8.8:80"); err == nil {
		main = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	var ips []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				ips = append(ips, n.IP.String())
			}
		}
	}
	sort.SliceStable(ips, func(i, j int) bool { return ips[i] == main && ips[j] != main })
	if len(ips) == 0 {
		ips = []string{"localhost"}
	}
	for _, ip := range ips {
		u := "http://" + ip
		if port != 80 {
			u += fmt.Sprintf(":%d", port)
		}
		out = append(out, u)
	}
	return
}

func serve(l net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	return srv.Serve(l)
}

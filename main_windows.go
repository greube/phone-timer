package main

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClass   = user32.NewProc("RegisterClassExW")
	pCreateWindow    = user32.NewProc("CreateWindowExW")
	pDefWindowProc   = user32.NewProc("DefWindowProcW")
	pGetMessage      = user32.NewProc("GetMessageW")
	pTranslate       = user32.NewProc("TranslateMessage")
	pDispatch        = user32.NewProc("DispatchMessageW")
	pPostQuit        = user32.NewProc("PostQuitMessage")
	pDestroyWindow   = user32.NewProc("DestroyWindow")
	pPostMessage     = user32.NewProc("PostMessageW")
	pFindWindow      = user32.NewProc("FindWindowW")
	pSetWindowPos    = user32.NewProc("SetWindowPos")
	pShowWindow      = user32.NewProc("ShowWindow")
	pUpdateLayered   = user32.NewProc("UpdateLayeredWindow")
	pEnumMonitors    = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfo  = user32.NewProc("GetMonitorInfoW")
	pRegisterMessage = user32.NewProc("RegisterWindowMessageW")
	pLoadIcon        = user32.NewProc("LoadIconW")
	pCreateMenu      = user32.NewProc("CreatePopupMenu")
	pAppendMenu      = user32.NewProc("AppendMenuW")
	pTrackMenu       = user32.NewProc("TrackPopupMenu")
	pDestroyMenu     = user32.NewProc("DestroyMenu")
	pForeground      = user32.NewProc("SetForegroundWindow")
	pGetCursor       = user32.NewProc("GetCursorPos")
	pMessageBox      = user32.NewProc("MessageBoxW")
	pCreateDC        = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIB       = gdi32.NewProc("CreateDIBSection")
	pSelectObject    = gdi32.NewProc("SelectObject")
	pDeleteObject    = gdi32.NewProc("DeleteObject")
	pNotifyIcon      = shell32.NewProc("Shell_NotifyIconW")
	pShellExecute    = shell32.NewProc("ShellExecuteW")
	pGetModule       = kernel32.NewProc("GetModuleHandleW")
	pSetProcessInfo  = kernel32.NewProc("SetProcessInformation")
)

const (
	appName   = "EastTimers"
	runName   = "Backstage Timer" // the old name, kept so Start with Windows stays on
	className = "BackstageTimerBar"
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	wmTray    = 0x8001
	wmAddress = 0x8002
	wmFrame   = 0x8003
	wmQuit    = 0x8004
	wmUpdate  = 0x8005
)

type rect struct{ L, T, R, B int32 }
type point struct{ X, Y int32 }
type msg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}
type wndClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	IconSm                             uintptr
}
type bitmapInfo struct {
	Size                         uint32
	W, H                         int32
	Planes, Bits                 uint16
	Compression, ImageSize       uint32
	XPels, YPels                 int32
	Used, Important, Red, Gr, Bl uint32
}
type monitorInfo struct {
	Size      uint32
	Mon, Work rect
	Flags     uint32
}
type notifyData struct {
	Size        uint32
	Hwnd        uintptr
	ID, Flags   uint32
	Callback    uint32
	Icon        uintptr
	Tip         [128]uint16
	State, Mask uint32
	Info        [256]uint16
	Version     uint32
	Title       [64]uint16
	InfoFlags   uint32
	GUID        windows.GUID
	BalloonIcon uintptr
}

type monitor struct {
	r       rect
	primary bool
}

// picture is one finished frame on its way to the window. No image means hide the bar.
type picture struct {
	im    *image.RGBA
	r     rect
	t     frameTime
	ready time.Time
}

type app struct {
	store    *Store
	port     int
	hwnd     uintptr
	icon     uintptr
	taskbar  uintptr
	next     atomic.Pointer[picture]
	updating atomic.Bool
	exe      string // where this program is, noted before an update moves it
	addr     atomic.Pointer[string]
	// Only for the window thread:
	shown        *picture
	raised       time.Time
	dc, bmp      uintptr
	bits         []byte
	bitsW, bitsH int32

	monMu sync.Mutex
	mons  []monitor
}

var a app

func w16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
func up(p *uint16) uintptr { return uintptr(unsafe.Pointer(p)) }

var enumBuf []monitor
var enumCB = syscall.NewCallback(func(h, dc uintptr, r *rect, l uintptr) uintptr {
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	if ok, _, _ := pGetMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi))); ok != 0 {
		enumBuf = append(enumBuf, monitor{mi.Mon, mi.Flags&1 != 0})
	}
	return 1
})

// refreshMonitors is only called from run, and once before it starts.
func (a *app) refreshMonitors() {
	enumBuf = nil
	pEnumMonitors.Call(0, 0, enumCB, 0)
	m := slices.Clone(enumBuf)
	slices.SortStableFunc(m, func(x, y monitor) int { // main screen first, then left to right
		if x.primary != y.primary {
			if x.primary {
				return -1
			}
			return 1
		}
		return int(x.r.L - y.r.L)
	})
	a.monMu.Lock()
	a.mons = m
	a.monMu.Unlock()
}

func (a *app) screens() []ScreenInfo {
	a.monMu.Lock()
	defer a.monMu.Unlock()
	out := []ScreenInfo{}
	for _, m := range a.mons {
		out = append(out, ScreenInfo{int(m.r.R - m.r.L), int(m.r.B - m.r.T), m.primary})
	}
	return out
}

func (a *app) barRect(s Settings) (rect, bool) {
	a.monMu.Lock()
	defer a.monMu.Unlock()
	n := len(a.mons)
	if n == 0 {
		return rect{}, false
	}
	i := s.Screen - 1
	if i < 0 || i >= n { // automatic: the second screen if there is one
		i = min(1, n-1)
	}
	r := a.mons[i].r
	r.B = r.T + int32(float64(r.B-r.T)*s.Height/100)
	return r, true
}

// paint makes the picture in the form Windows wants, with red and blue swapped.
func paint(fr Frame, r rect) *image.RGBA {
	im := render(fr, int(r.R-r.L), int(r.B-r.T))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+2] = im.Pix[i+2], im.Pix[i]
	}
	return im
}

// run works out what the bar should show and draws it. It wakes the moment the clock text is due
// to change, or something is changed on a phone, and never makes the window wait.
func (a *app) run() {
	var last Frame
	var lastRect rect
	var im *image.RGBA
	var early Frame // drawn ahead of time, so a busy PC still changes on the second
	var earlyRect rect
	var earlyIm *image.RGBA
	checked := time.Now()
	due := time.Now()
	for {
		woke := time.Now()
		ch := a.store.changes() // before looking, so nothing is missed
		if woke.Sub(checked) >= time.Second {
			a.refreshMonitors()
			checked = woke
		}
		fr, set := a.store.frame(*a.addr.Load())
		r, ok := a.barRect(set)
		if fr.Mode == "" || !ok {
			fr, im = Frame{}, nil
		} else if fr != last || r != lastRect {
			if earlyIm != nil && fr == early && r == earlyRect {
				im = earlyIm
			} else {
				im = paint(fr, r)
			}
		}
		last, lastRect = fr, r
		a.next.Store(&picture{im, r, frameTime{at: woke, wake: max(0, woke.Sub(due)), draw: time.Since(woke)}, time.Now()})
		pPostMessage.Call(a.hwnd, wmFrame, 0, 0)

		wait := a.store.wait()
		due = time.Now().Add(wait)
		if fr, _ := a.store.frameIn(wait, *a.addr.Load()); im != nil && fr.Mode != "" && fr != last && (earlyIm == nil || fr != early || r != earlyRect) {
			early, earlyRect, earlyIm = fr, r, paint(fr, r)
		}
		select {
		case <-ch:
			due = time.Now()
		case <-time.After(time.Until(due)):
		}
	}
}

// show puts the newest picture on screen. It runs on the window thread and only does quick work.
func (a *app) show() {
	p := a.next.Load()
	if p == nil {
		return
	}
	if p.im == nil {
		if a.shown != nil && a.shown.im != nil {
			pShowWindow.Call(a.hwnd, 0)
		}
		a.shown = p
		return
	}
	hidden := a.shown == nil || a.shown.im == nil
	if hidden || a.shown.im != p.im {
		ok := a.push(p)
		p.t.show = time.Since(p.ready)
		a.store.timing.add(p.t, ok)
	}
	a.shown = p
	// Stay on top even if the browser is reopened or goes fullscreen again.
	if hidden || time.Since(a.raised) >= time.Second {
		const noSize, noMove, noActivate, show = 0x1, 0x2, 0x10, 0x40
		pSetWindowPos.Call(a.hwnd, ^uintptr(0), 0, 0, 0, 0, noSize|noMove|noActivate|show)
		a.raised = time.Now()
	}
}

// push hands the picture straight to the Windows compositor, along with where it goes.
func (a *app) push(p *picture) bool {
	w, h := int32(p.im.Rect.Dx()), int32(p.im.Rect.Dy())
	if a.bits == nil || a.bitsW != w || a.bitsH != h {
		if a.dc == 0 {
			a.dc, _, _ = pCreateDC.Call(0)
		}
		bi := bitmapInfo{Size: 40, W: w, H: -h, Planes: 1, Bits: 32}
		var bits unsafe.Pointer
		bmp, _, _ := pCreateDIB.Call(a.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if bmp == 0 {
			return false
		}
		pSelectObject.Call(a.dc, bmp)
		if a.bmp != 0 {
			pDeleteObject.Call(a.bmp)
		}
		a.bmp, a.bitsW, a.bitsH = bmp, w, h
		a.bits = unsafe.Slice((*byte)(bits), int(w)*int(h)*4)
	}
	copy(a.bits, p.im.Pix)
	to, size, from := point{p.r.L, p.r.T}, point{w, h}, point{}
	const opaque = 4
	ok, _, _ := pUpdateLayered.Call(a.hwnd, 0, uintptr(unsafe.Pointer(&to)), uintptr(unsafe.Pointer(&size)),
		a.dc, uintptr(unsafe.Pointer(&from)), 0, 0, opaque)
	return ok != 0
}

// keepPace asks Windows not to slow this program down, however busy the PC is or however long
// nobody clicks on it. It uses very little, so nothing else notices.
func keepPace() {
	windows.SetPriorityClass(windows.CurrentProcess(), windows.HIGH_PRIORITY_CLASS)
	// Power throttling off: version 1, both kinds controlled, neither switched on. Ignored before Windows 10 1709.
	state := [3]uint32{1, 1 | 4, 0}
	if pSetProcessInfo.Find() == nil {
		pSetProcessInfo.Call(uintptr(windows.CurrentProcess()), 4, uintptr(unsafe.Pointer(&state)), unsafe.Sizeof(state))
	}
}

// findAddress can take a while on some networks, so it stays off the bar's threads.
func (a *app) findAddress() {
	s := a.urls()[0]
	a.addr.Store(&s)
}

// urls is where phones go: this PC, or the one it's linked to.
func (a *app) urls() []string {
	if to := a.store.linkedTo(); to != "" {
		return []string{"http://" + to}
	}
	return addresses(a.port)
}

func (a *app) tray(op uintptr) {
	d := notifyData{Hwnd: a.hwnd, ID: 1, Flags: 1 | 2 | 4, Callback: wmTray, Icon: a.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	copy(d.Tip[:], windows.StringToUTF16(appName))
	pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&d)))
}

func startupCmd() string {
	exe, _ := os.Executable()
	return `"` + exe + `" -quiet`
}

func startsWithWindows() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runName)
	return err == nil && v == startupCmd()
}

func setStartsWithWindows(on bool) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if on {
		k.SetStringValue(runName, startupCmd())
	} else {
		k.DeleteValue(runName)
	}
}

func (a *app) menu() {
	m, _, _ := pCreateMenu.Call()
	add := func(flags, id uintptr, s string) { pAppendMenu.Call(m, flags, id, up(w16(s))) }
	urls := a.urls()
	for i, u := range urls {
		add(0, uintptr(100+i), "Open "+u)
	}
	add(0, 1, "Show phone link on screen")
	add(0x800, 0, "")
	check := uintptr(0)
	if startsWithWindows() {
		check = 8
	}
	add(check, 2, "Start with Windows")
	if a.store.linkedTo() == "" {
		add(0, 6, "Elvanto")
	}
	add(0, 7, "Link to another PC")
	add(0x800, 0, "")
	add(0, 4, "Update")
	add(0, 5, "Restart")
	add(0, 3, "Quit")
	var p point
	pGetCursor.Call(uintptr(unsafe.Pointer(&p)))
	pForeground.Call(a.hwnd)
	id, _, _ := pTrackMenu.Call(m, 0x100|0x20, uintptr(p.X), uintptr(p.Y), 0, a.hwnd, 0)
	pDestroyMenu.Call(m)
	switch {
	case id == 1:
		a.store.showAddress(30 * time.Second)
	case id == 2:
		setStartsWithWindows(check == 0)
	case id == 3:
		a.quit()
	case id == 4:
		go a.update()
	case id == 5:
		go a.restart()
	case id == 6, id == 7:
		page := map[uintptr]string{6: "elvanto", 7: "link"}[id]
		pShellExecute.Call(0, up(w16("open")), up(w16(fmt.Sprintf("http://localhost:%d/%s", a.port, page))), 0, 0, 1)
	case id >= 100 && int(id-100) < len(urls):
		pShellExecute.Call(0, up(w16("open")), up(w16(urls[id-100])), 0, 0, 1)
	}
}

func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

func (a *app) quit() {
	a.tray(2)
	pPostQuit.Call(0)
}

// ask shows a message on top of everything. It is never called on the window thread, so the bar keeps going.
func ask(s string, buttons uintptr) bool {
	const front = 0x10000 | 0x40000
	r, _, _ := pMessageBox.Call(0, up(w16(s)), up(w16(appName)), buttons|front)
	return r == 6 // Yes
}

const (
	okInfo  = 0x40
	okError = 0x10
	yesNo   = 0x4 | 0x20
)

// update looks on GitHub, asks, swaps the program and starts the new one.
func (a *app) update() {
	if !a.updating.CompareAndSwap(false, true) {
		return
	}
	defer a.updating.Store(false)
	u, err := findUpdate(updateFrom, a.exe)
	if err != nil {
		ask(err.Error(), okError)
		return
	}
	if u == nil {
		ask("You have the latest version.", okInfo)
		return
	}
	q := "There's a new version. Update now?"
	if fr, _ := a.store.frame(""); fr.Mode != "" && fr.Mode != "address" && fr.Mode != "identify" {
		q = "There's a new version. Update now?\n\nA timer is on screen. It will disappear for a few seconds, then carry on at the right time."
	}
	if !ask(q, yesNo) {
		return
	}
	if err := u.install(a.exe); err != nil {
		ask(err.Error(), okError)
		return
	}
	if !a.restart() {
		putBack(a.exe)
	}
}

// restart starts the program again, then closes this copy. The new one waits for this one to finish.
func (a *app) restart() bool {
	a.store.flush()
	if err := exec.Command(a.exe, "-quiet", "-restart", fmt.Sprint(a.port)).Start(); err != nil {
		ask(fmt.Sprintf("Couldn't restart: %v", err), okError)
		return false
	}
	pPostMessage.Call(a.hwnd, wmQuit, 0, 0)
	return true
}

func wndProc(h, m, w, l uintptr) uintptr {
	switch m {
	case wmFrame:
		a.show()
		return 0
	case 0x84: // clicks go straight through
		return ^uintptr(0)
	case wmTray:
		if e := l & 0xffff; e == 0x202 || e == 0x205 {
			a.menu()
		}
		return 0
	case wmQuit:
		a.quit()
		return 0
	case wmUpdate:
		go a.update()
		return 0
	case wmAddress:
		a.store.showAddress(30 * time.Second)
		return 0
	}
	if a.taskbar != 0 && m == a.taskbar {
		a.tray(0)
	}
	r, _, _ := pDefWindowProc.Call(h, m, w, l)
	return r
}

func fatal(s string) {
	pMessageBox.Call(0, up(w16(s)), up(w16(appName)), 0x10)
	os.Exit(1)
}

func main() {
	runtime.LockOSThread()
	quiet := slices.Contains(os.Args[1:], "-quiet")
	a.exe, _ = os.Executable()
	oldPort := 0 // after a restart, the phones are still using this one
	if i := slices.Index(os.Args, "-restart"); i > 0 && i+1 < len(os.Args) {
		oldPort, _ = strconv.Atoi(os.Args[i+1])
	}

	// Only one copy at a time; opening it again just shows the phone link, and -update asks the running
	// copy to update. One that is closing can take 5 seconds, and loses its window first: wait for it.
	m1, err := windows.CreateMutex(nil, false, w16("BackstageTimerSingle"))
	for i, seen := 0, 0; err == windows.ERROR_ALREADY_EXISTS; i++ {
		h, _, _ := pFindWindow.Call(up(w16(className)), 0)
		if h != 0 && !slices.Contains(os.Args[1:], "-restart") {
			if slices.Contains(os.Args[1:], "-update") {
				pPostMessage.Call(h, wmUpdate, 0, 0)
				return
			}
			if seen++; seen == 1 {
				pPostMessage.Call(h, wmAddress, 0, 0)
			}
			if seen == 10 { // a second later it's still there, so it isn't just about to close
				return
			}
		}
		if i == 150 {
			if h != 0 {
				return
			}
			fatal("Another copy is still closing. Wait a moment, then open EastTimers again.")
		}
		windows.CloseHandle(m1)
		time.Sleep(100 * time.Millisecond)
		m1, err = windows.CreateMutex(nil, false, w16("BackstageTimerSingle"))
	}

	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	a.store = newStore(filepath.Join(dir, "BackstageTimer", "state.json"))
	l, port, err := listen(oldPort)
	if err != nil {
		fatal(fmt.Sprintf("Couldn't start the phone page: %v", err))
	}
	a.port = port
	a.findAddress()
	a.refreshMonitors()
	go func() {
		if err := serve(l, handler(a.store, a.screens)); err != nil {
			fatal(fmt.Sprintf("The phone page stopped: %v", err))
		}
	}()

	inst, _, _ := pGetModule.Call(0)
	a.icon, _, _ = pLoadIcon.Call(inst, 1)
	if a.icon == 0 {
		a.icon, _, _ = pLoadIcon.Call(0, 32512)
	}
	wc := wndClass{Proc: syscall.NewCallback(wndProc), Instance: inst, Icon: a.icon, Name: w16(className)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	// topmost | click-through | layered | no taskbar button | never takes focus
	const ex = 0x8 | 0x20 | 0x80000 | 0x80 | 0x8000000
	a.hwnd, _, err = pCreateWindow.Call(ex, up(wc.Name), up(w16(appName)), 0x80000000, 0, 0, 10, 10, 0, 0, inst, 0)
	if a.hwnd == 0 {
		fatal(fmt.Sprintf("Couldn't create the timer bar: %v", err))
	}
	a.taskbar, _, _ = pRegisterMessage.Call(up(w16("TaskbarCreated")))
	a.tray(0)
	if !quiet {
		a.store.showAddress(30 * time.Second)
	}
	keepPace()
	go a.run()
	closeElvanto := watchElvanto(a.store)
	go followLink(a.store, a.screens)
	go func() {
		for range time.Tick(10 * time.Second) {
			a.findAddress()
		}
	}()

	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			pDestroyWindow.Call(a.hwnd) // so a copy opened now knows this one is closing
			closeElvanto()
			a.store.flush()
			return
		}
		pTranslate.Call(uintptr(unsafe.Pointer(&m)))
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

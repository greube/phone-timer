package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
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
	pPostMessage     = user32.NewProc("PostMessageW")
	pFindWindow      = user32.NewProc("FindWindowW")
	pSetTimer        = user32.NewProc("SetTimer")
	pSetWindowPos    = user32.NewProc("SetWindowPos")
	pShowWindow      = user32.NewProc("ShowWindow")
	pSetLayered      = user32.NewProc("SetLayeredWindowAttributes")
	pInvalidate      = user32.NewProc("InvalidateRect")
	pBeginPaint      = user32.NewProc("BeginPaint")
	pEndPaint        = user32.NewProc("EndPaint")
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
	pStretchDIBits   = gdi32.NewProc("StretchDIBits")
	pNotifyIcon      = shell32.NewProc("Shell_NotifyIconW")
	pShellExecute    = shell32.NewProc("ShellExecuteW")
	pGetModule       = kernel32.NewProc("GetModuleHandleW")
)

const (
	appName   = "Backstage Timer"
	className = "BackstageTimerBar"
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	wmTray    = 0x8001
	wmAddress = 0x8002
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
type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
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

type app struct {
	store    *Store
	port     int
	hwnd     uintptr
	icon     uintptr
	taskbar  uintptr
	last     Frame
	lastRect rect
	pix      *image.RGBA
	visible  bool
	ticks    int
	monMu    sync.Mutex
	mons     []monitor
	addr     string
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

// refreshMonitors runs on the window thread only.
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

func (a *app) tick() {
	if a.ticks%10 == 0 {
		a.refreshMonitors()
	}
	if a.ticks%100 == 0 {
		a.addr = addresses(a.port)[0]
	}
	a.ticks++
	fr, set := a.store.frame(a.addr)
	r, ok := a.barRect(set)
	if fr.Mode == "" || !ok {
		if a.visible {
			pShowWindow.Call(a.hwnd, 0)
			a.visible = false
		}
		a.last = Frame{}
		return
	}
	if fr != a.last || r != a.lastRect {
		im := render(fr, int(r.R-r.L), int(r.B-r.T))
		for i := 0; i < len(im.Pix); i += 4 { // RGBA to the BGRA Windows wants
			im.Pix[i], im.Pix[i+2] = im.Pix[i+2], im.Pix[i]
		}
		a.pix = im
		a.last = fr
		pInvalidate.Call(a.hwnd, 0, 0)
	}
	// Stay on top even if the browser is reopened or goes fullscreen again.
	if !a.visible || r != a.lastRect || a.ticks%10 == 0 {
		const noActivate, show = 0x10, 0x40
		pSetWindowPos.Call(a.hwnd, ^uintptr(0), uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), noActivate|show)
		a.visible = true
		a.lastRect = r
	}
}

func (a *app) paint() {
	var ps paintStruct
	dc, _, _ := pBeginPaint.Call(a.hwnd, uintptr(unsafe.Pointer(&ps)))
	if im := a.pix; im != nil {
		w, h := im.Rect.Dx(), im.Rect.Dy()
		bi := bitmapInfo{Size: 40, W: int32(w), H: int32(-h), Planes: 1, Bits: 32}
		pStretchDIBits.Call(dc, 0, 0, uintptr(w), uintptr(h), 0, 0, uintptr(w), uintptr(h),
			uintptr(unsafe.Pointer(&im.Pix[0])), uintptr(unsafe.Pointer(&bi)), 0, 0x00CC0020)
	}
	pEndPaint.Call(a.hwnd, uintptr(unsafe.Pointer(&ps)))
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
	v, _, err := k.GetStringValue(appName)
	return err == nil && v == startupCmd()
}

func setStartsWithWindows(on bool) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if on {
		k.SetStringValue(appName, startupCmd())
	} else {
		k.DeleteValue(appName)
	}
}

func (a *app) menu() {
	m, _, _ := pCreateMenu.Call()
	add := func(flags, id uintptr, s string) { pAppendMenu.Call(m, flags, id, up(w16(s))) }
	urls := addresses(a.port)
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
		a.tray(2)
		pPostQuit.Call(0)
	case id >= 100 && int(id-100) < len(urls):
		pShellExecute.Call(0, up(w16("open")), up(w16(urls[id-100])), 0, 0, 1)
	}
}

func wndProc(h, m, w, l uintptr) uintptr {
	switch m {
	case 0x0F:
		a.paint()
		return 0
	case 0x14: // no background erase, so no flicker
		return 1
	case 0x113:
		a.tick()
		return 0
	case 0x84: // clicks go straight through
		return ^uintptr(0)
	case wmTray:
		if e := l & 0xffff; e == 0x202 || e == 0x205 {
			a.menu()
		}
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

	// Only one copy at a time; opening it again just shows the phone link.
	if _, err := windows.CreateMutex(nil, false, w16("BackstageTimerSingle")); err == windows.ERROR_ALREADY_EXISTS {
		if h, _, _ := pFindWindow.Call(up(w16(className)), 0); h != 0 {
			pPostMessage.Call(h, wmAddress, 0, 0)
		}
		return
	}

	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	a.store = newStore(filepath.Join(dir, "BackstageTimer", "state.json"))
	l, port, err := listen()
	if err != nil {
		fatal(fmt.Sprintf("Couldn't start the phone page: %v", err))
	}
	a.port = port
	a.addr = addresses(port)[0]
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
	pSetLayered.Call(a.hwnd, 0, 255, 2)
	a.taskbar, _, _ = pRegisterMessage.Call(up(w16("TaskbarCreated")))
	a.tray(0)
	if !quiet {
		a.store.showAddress(30 * time.Second)
	}
	pSetTimer.Call(a.hwnd, 1, 100, 0)

	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslate.Call(uintptr(unsafe.Pointer(&m)))
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

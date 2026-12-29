package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"shifrus/internal/browser"
)

const (
	panelShow = 0x8061 + iota
	panelMinimize
	panelDrag
	panelMove
	panelRelease
	panelExit
	panelSmokeHome
	panelSmokeSettings
	panelSmokeRestore
	wmPanelClose = 0x10
	panelTimer   = 73
	panelIdle    = 74
)

var (
	panelPost       = user32.NewProc("PostMessageW")
	panelDef        = user32.NewProc("DefWindowProcW")
	panelRectFor    = user32.NewProc("GetClientRect")
	panelShowWindow = user32.NewProc("ShowWindow")
	panelThreadDPI  = user32.NewProc("SetThreadDpiAwarenessContext")
	panelDPI        = user32.NewProc("GetDpiForWindow")
	panelMonitor    = user32.NewProc("MonitorFromWindow")
	panelArea       = user32.NewProc("MonitorFromRect")
	panelInfo       = user32.NewProc("GetMonitorInfoW")
	panelCursor     = user32.NewProc("GetCursorPos")
	panelWindowRect = user32.NewProc("GetWindowRect")
	panelDWM        = browser.SystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	panelWindowProc = syscall.NewCallback(nativeWndProc)
	panelClassName  = syscall.StringToUTF16Ptr("Shifrus.NativePanel")
	activePanel     atomic.Pointer[nativePanel]
)

// Only the window thread touches the WebView, ready state and closed flag.
// hwnd and done never change after publication via activePanel.
type nativePanel struct {
	access                   *panelAccess
	entry                    string
	hwnd                     uintptr
	controller               *webObject
	url                      string
	result                   chan bool
	done                     chan struct{}
	shown, closed            bool
	waking, activate, idleOK bool
	drag                     *panelDragState
	smokePhase               int
}
type panelPoint struct{ x, y int32 }
type panelDragState struct {
	from     panelRect
	pointer  panelPoint
	physical bool
	dpi      int32
}
type panelRect struct{ left, top, right, bottom int32 }
type monitorInfo struct {
	size          uint32
	monitor, work panelRect
	flags         uint32
}

func nativePanelWindow() uintptr {
	if p := activePanel.Load(); p != nil {
		return p.hwnd
	}
	return 0
}

func launchNativePanel(url string, access *panelAccess) <-chan struct{} {
	if os.Getenv("SHIFRUS_BROWSER_PANEL") == "1" || !isValidLocalInstanceURL(url) {
		return nil
	}
	if panel := activePanel.Load(); panel != nil {
		return panel.done
	}
	p := &nativePanel{access: access, url: url + "/#panel", result: make(chan bool, 1), done: make(chan struct{})}
	go p.run()
	// Signal success only once navigation finished. In particular, a missing
	// runtime or an unavailable profile directory leaves the old UI usable.
	if !<-p.result {
		return nil
	}
	return p.done
}

func closeNativePanel() {
	if p := activePanel.Load(); p != nil {
		panelPost.Call(p.hwnd, panelExit, 0, 0)
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
		}
	}
}

func (p *nativePanel) post(msg uintptr) {
	if !p.closed {
		panelPost.Call(p.hwnd, msg, 0, 0)
	}
}
func (p *nativePanel) failed(stage string) {
	if p.closed {
		return
	}
	log.Printf("WebView2 panel unavailable (%s)", stage)
	if smokeUI {
		panelSmokeFailed(stage)
	}
	p.post(panelExit)
}
func (p *nativePanel) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		activePanel.CompareAndSwap(p, nil)
		if !p.shown {
			p.result <- false
		}
		close(p.done)
	}()
	loader := createPanelEnvironment()
	if loader == 0 {
		return
	}
	profile := filepath.Join(panelFolder(), "panel")
	if !localPanelDir(profile) {
		return
	}
	if panelThreadDPI.Find() != nil || panelDPI.Find() != nil {
		return
	}
	dpiContext, _, _ := panelThreadDPI.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	if dpiContext == 0 {
		return
	}
	defer panelThreadDPI.Call(dpiContext)
	res, _, _ := panelOLE.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	if int32(res) < 0 {
		return
	}
	defer panelOLE.NewProc("CoUninitialize").Call()

	module, _, _ := panelKernel.NewProc("GetModuleHandleW").Call(0)
	icon, _, _ := user32.NewProc("LoadIconW").Call(module, 1)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	black, _, _ := browser.SystemDLL("gdi32.dll").NewProc("GetStockObject").Call(4) // BLACK_BRUSH
	wc := windowClass{proc: panelWindowProc, instance: module, icon: icon, smallIcon: icon, cursor: cursor, background: black, name: panelClassName}
	wc.size = uint32(unsafe.Sizeof(wc))
	atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(panelClassName)), module)
	var pt panelPoint
	panelCursor.Call(uintptr(unsafe.Pointer(&pt)))
	// WS_POPUP | WS_CLIPCHILDREN | WS_SYSMENU | WS_MINIMIZEBOX
	title := syscall.StringToUTF16Ptr("Shifrus")
	p.hwnd, _, _ = user32.NewProc("CreateWindowExW").Call(panelStyleForTray(0x8, trayAvailable()), uintptr(unsafe.Pointer(panelClassName)), uintptr(unsafe.Pointer(title)), 0x820a0000, uintptr(pt.x), uintptr(pt.y), 1, 1, 0, 0, module, 0)
	if p.hwnd == 0 {
		return
	}
	activePanel.Store(p)
	defer func() {
		p.closed = true
		p.releaseView()
		user32.NewProc("DestroyWindow").Call(p.hwnd)
	}()
	p.place(true, 0, 0)
	// Native Windows 11 corners and outline. Earlier versions draw a rectangle.
	p.appearance(20, 1)
	p.appearance(33, 2)
	p.appearance(34, 0x353330)
	timer, _, _ := user32.NewProc("SetTimer").Call(p.hwnd, panelTimer, 12000, 0)
	if timer == 0 || !p.createView(loader, profile) {
		return
	}
	get := user32.NewProc("GetMessageW")
	translate := user32.NewProc("TranslateMessage")
	dispatch := user32.NewProc("DispatchMessageW")
	for !p.closed {
		var msg trayMessage
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			return
		}
		translate.Call(uintptr(unsafe.Pointer(&msg)))
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
func (p *nativePanel) appearance(attr uintptr, value uint32) {
	panelDWM.Call(p.hwnd, attr, uintptr(unsafe.Pointer(&value)), 4)
}

func panelBounds(work, origin panelRect, dpi int32, center bool) panelRect {
	if dpi < 48 || dpi > 960 {
		dpi = 96
	}
	w := min((390*dpi+48)/96, work.right-work.left)
	h := min((466*dpi+48)/96, work.bottom-work.top)
	x, y := origin.left, origin.top
	if center {
		x = work.left + (work.right-work.left-w)/2
		y = work.top + (work.bottom-work.top-h)/2
	}
	x = max(work.left, min(x, work.right-w))
	y = max(work.top, min(y, work.bottom-h))
	return panelRect{x, y, x + w, y + h}
}

// Keep the same logical dimensions across DPI changes. Clamp to the current
// monitor work area so the title bar and its controls always remain reachable.
func (p *nativePanel) place(center bool, dpi, rect uintptr) {
	if dpi == 0 {
		dpi, _, _ = panelDPI.Call(p.hwnd)
	}
	var from panelRect
	var mon uintptr
	if rect != 0 {
		// WM_DPICHANGED provides the suggested physical rectangle.
		panelKernel.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&from)), rect, unsafe.Sizeof(from))
		mon, _, _ = panelArea.Call(rect, 2)
	} else {
		panelWindowRect.Call(p.hwnd, uintptr(unsafe.Pointer(&from)))
		mon, _, _ = panelMonitor.Call(p.hwnd, 2)
	}
	r, ok := fitPanel(mon, from, int32(dpi), center)
	if !ok {
		return
	}
	if !center && rect == 0 && r == from {
		return
	}
	positionPanel.Call(p.hwnd, ^uintptr(0), uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0x10)
}

func fitPanel(mon uintptr, from panelRect, dpi int32, center bool) (panelRect, bool) {
	var info monitorInfo
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := panelInfo.Call(mon, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return panelRect{}, false
	}
	return panelBounds(info.work, from, dpi, center), true
}

func (p *nativePanel) resize() bool {
	var rect panelRect
	ok, _, _ := panelRectFor.Call(p.hwnd, uintptr(unsafe.Pointer(&rect)))
	return ok != 0 && p.controller.call(6, uintptr(unsafe.Pointer(&rect))) // put_Bounds (Win64 passes RECT by reference)
}

func panelDragOffset(message string) (int32, int32, bool) {
	raw, ok := strings.CutPrefix(message, "move:")
	if !ok {
		return 0, 0, false
	}
	left, top, ok := strings.Cut(raw, ":")
	if !ok {
		return 0, 0, false
	}
	x, errX := strconv.ParseInt(left, 10, 20)
	y, errY := strconv.ParseInt(top, 10, 20)
	return int32(x), int32(y), errX == nil && errY == nil
}

func (p *nativePanel) startDrag() {
	var d panelDragState
	if ok, _, _ := panelWindowRect.Call(p.hwnd, uintptr(unsafe.Pointer(&d.from))); ok == 0 {
		return
	}
	dpi, _, _ := panelDPI.Call(p.hwnd)
	d.dpi = int32(dpi)
	ok, _, _ := panelCursor.Call(uintptr(unsafe.Pointer(&d.pointer)))
	d.physical = ok != 0 && d.pointer.x >= d.from.left && d.pointer.x < d.from.right && d.pointer.y >= d.from.top && d.pointer.y < d.from.top+36*d.dpi/96
	p.drag = &d
}

// Use physical cursor deltas across displays with different scale factors.
// A touch or pen can move the caption without moving the system cursor.
func (p *nativePanel) moveDrag(dx, dy int32) {
	d := p.drag
	if d == nil {
		return
	}
	dx = dx * d.dpi / 96
	dy = dy * d.dpi / 96
	var point panelPoint
	if d.physical {
		if ok, _, _ := panelCursor.Call(uintptr(unsafe.Pointer(&point))); ok != 0 {
			dx = point.x - d.pointer.x
			dy = point.y - d.pointer.y
		}
	}
	// Compute from the original position, not our last clamped position. The
	// pointer can still cross onto another display without losing the caption.
	from := panelRect{d.from.left + dx, d.from.top + dy, d.from.right + dx, d.from.bottom + dy}
	mon, _, _ := panelArea.Call(uintptr(unsafe.Pointer(&from)), 2)
	dpi, _, _ := panelDPI.Call(p.hwnd)
	if r, ok := fitPanel(mon, from, int32(dpi), false); ok {
		positionPanel.Call(p.hwnd, 0, uintptr(r.left), uintptr(r.top), 0, 0, 0x15) // no focus, size or z-order changes
	}
}

func panelStyleForTray(style uintptr, available bool) uintptr {
	const tool, app = 0x80, 0x40000 // WS_EX_TOOLWINDOW, WS_EX_APPWINDOW
	if available {
		return style&^app | tool
	}
	return style&^tool | app
}

// Keep the window handle alive while parked. Tray messages, the local API and
// the Firefox bridge have their own lifetime and do not require a renderer.
func (p *nativePanel) releaseView() {
	if c := p.controller; c != nil {
		p.controller = nil
		c.call(24) // Close, outside WebView2 callbacks
		c.release()
	}
}

func (p *nativePanel) restore(activate bool) {
	if !p.shown {
		return
	}
	user32.NewProc("KillTimer").Call(p.hwnd, panelIdle)
	p.idleOK = false
	if p.waking {
		p.activate = p.activate || activate
		return
	}
	if p.controller == nil {
		p.waking, p.activate = true, activate
		dir := filepath.Join(panelFolder(), "panel")
		timer, _, _ := user32.NewProc("SetTimer").Call(p.hwnd, panelTimer, 12000, 0)
		loader := createPanelEnvironment()
		if timer == 0 || loader == 0 || !localPanelDir(dir) || !p.createView(loader, dir) {
			p.failed("resume")
		}
		return
	}
	if minimized, _, _ := isIconic.Call(p.hwnd); minimized != 0 {
		panelShowWindow.Call(p.hwnd, 9) // SW_RESTORE
	}
	p.place(false, 0, 0)
	p.controller.call(4, 1)
	if activate {
		panelShowWindow.Call(p.hwnd, 5)
		setForegroundWindow.Call(p.hwnd)
		p.controller.call(12, 0) // MoveFocus(PROGRAMMATIC)
	} else {
		panelShowWindow.Call(p.hwnd, 8) // SW_SHOWNA
	}
}

func (p *nativePanel) hideToTray() bool {
	if !p.shown || !trayAvailable() {
		return false
	}
	if p.controller == nil || p.waking {
		return true
	}
	p.drag = nil
	panelShowWindow.Call(p.hwnd, 0)
	p.controller.call(4, 0)
	user32.NewProc("SetTimer").Call(p.hwnd, panelIdle, 6000, 0)
	return true
}

// Keep a way back to the panel if Explorer exits or the icon registration
// fails. Windows expects the window to be hidden during taskbar style changes.
func (p *nativePanel) syncTray() {
	const exStyle = ^uintptr(19) // GWL_EXSTYLE = -20
	available := trayAvailable()
	old, _, _ := panelStyle.Call(p.hwnd, exStyle)
	style := panelStyleForTray(old, available)
	if old == style {
		return
	}
	visible, _, _ := isWindowVisible.Call(p.hwnd)
	minimized, _, _ := isIconic.Call(p.hwnd)
	if visible != 0 {
		panelShowWindow.Call(p.hwnd, 0)
	}
	user32.NewProc("SetWindowLongPtrW").Call(p.hwnd, exStyle, style)
	positionPanel.Call(p.hwnd, 0, 0, 0, 0, 0, 0x37) // frame changed, no size, move, focus or z-order changes
	if !available || (visible != 0 && minimized == 0) {
		p.restore(false)
	}
}

func nativeWndProc(hwnd, msg, w, l uintptr) uintptr {
	p := activePanel.Load()
	if p != nil && p.hwnd == hwnd && !p.closed {
		switch msg {
		case panelSmokeHome, panelSmokeSettings, panelSmokeRestore:
			if smokeUI {
				p.onSmokeMessage(msg)
			}
			return 0
		case panelShow:
			if (!p.shown || p.waking) && p.controller != nil {
				first := !p.shown
				p.syncTray()
				p.shown, p.waking = true, false
				user32.NewProc("KillTimer").Call(hwnd, panelTimer)
				p.restore(first || p.activate)
				if first {
					p.result <- true
				}
			}
			return 0
		case panelTrayChanged:
			p.syncTray()
			return 0
		case panelRestore, panelToggle:
			if msg == panelToggle {
				visible, _, _ := isWindowVisible.Call(hwnd)
				minimized, _, _ := isIconic.Call(hwnd)
				if visible != 0 && minimized == 0 && p.hideToTray() {
					return 0
				}
			}
			p.restore(true)
			return 0
		case 0x0113: // WM_TIMER
			if w == panelIdle {
				if !p.idleOK {
					return 0
				}
				user32.NewProc("KillTimer").Call(hwnd, panelIdle)
				visible, _, _ := isWindowVisible.Call(hwnd)
				if visible == 0 && p.shown && !p.waking && trayAvailable() && p.controller != nil {
					p.releaseView()
					go debug.FreeOSMemory()
				}
				return 0
			}
			if w == panelTimer && (!p.shown || p.waking) {
				p.failed("timeout")
				return 0
			}
		case panelMinimize:
			if !p.hideToTray() {
				panelShowWindow.Call(hwnd, 6)
			}
			return 0
		case panelDrag:
			p.startDrag()
			return 0
		case panelMove:
			p.moveDrag(int32(w), int32(l))
			return 0
		case panelRelease, 0x0232: // WM_EXITSIZEMOVE
			p.drag = nil
			if minimized, _, _ := isIconic.Call(hwnd); minimized == 0 {
				p.place(false, 0, 0)
			}
			return 0
		case wmPanelClose:
			if !p.hideToTray() {
				p.post(panelExit)
			}
			return 0
		case panelExit:
			p.closed = true
			return 0
		case 0x02e0: // WM_DPICHANGED
			p.place(false, w&0xffff, l)
			return 0
		case 0x007e, 0x001a: // Display or work area change.
			if minimized, _, _ := isIconic.Call(hwnd); minimized == 0 {
				p.place(false, 0, 0)
			}
		case 0x0005: // WM_SIZE
			if p.controller != nil {
				if w == 1 {
					if !p.hideToTray() {
						p.controller.call(4, 0)
					}
				} else {
					p.resize()
					if visible, _, _ := isWindowVisible.Call(hwnd); visible != 0 {
						p.controller.call(4, 1)
					}
				}
			}
			return 0
		case 0x0003: // WM_MOVE
			if p.controller != nil {
				p.controller.call(23)
			}
		case 0x0007: // WM_SETFOCUS
			if p.controller != nil && p.shown {
				p.controller.call(12, 0)
			}
		case 0x0112: // WM_SYSCOMMAND
			if w&0xfff0 == 0xf020 && p.hideToTray() { // SC_MINIMIZE
				return 0
			}
			if w&0xfff0 == 0xf030 || w&0xfff0 == 0xf000 {
				return 0
			}
		}
	}
	result, _, _ := panelDef.Call(hwnd, msg, w, l)
	return result
}

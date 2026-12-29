package main

import (
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"shifrus/internal/browser"
)

// Win32 NOTIFYICONDATAW, MSG and WNDCLASSEXW.
type trayIcon struct {
	size               uint32
	hwnd               uintptr
	id, flags, message uint32
	icon               uintptr
	tip                [128]uint16
	state, mask        uint32
	info               [256]uint16
	timeout            uint32
	title              [64]uint16
	infoFlags          uint32
	guid               [16]byte
	balloon            uintptr
}
type trayMessage struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}
type windowClass struct {
	size, flags                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

const (
	trayClick = 0x8001 + iota
	trayQuit
	trayRefresh
	panelTrayChanged
	panelRestore
	panelToggle
)

const (
	trayAdd = iota
	trayModify
	trayDelete
)

var (
	activeTray  atomic.Pointer[trayWindow]
	trayReady   atomic.Bool
	trayProc    = syscall.NewCallback(trayWndProc)
	trayPost    = user32.NewProc("PostMessageW")
	trayDefault = user32.NewProc("DefWindowProcW")
	trayKernel  = browser.SystemDLL("kernel32.dll")
)

type trayWindow struct {
	icon            trayIcon
	created, shell  uintptr
	language, popup uintptr
	status          int
	tipPending      bool
	nextCheck       time.Time
	show, exit      func()
	stopping        bool
}

func init() {
	// The shield can change on an HTTP worker. Only post a wake-up here:
	// the tray thread reads the latest value even if events arrive out of order.
	shieldStatusChanged = func(int) {
		if t := activeTray.Load(); t != nil {
			trayPost.Call(t.icon.hwnd, trayRefresh, 0, 0)
		}
	}
}

func trayAvailable() bool { return trayReady.Load() }

func postToPanel(message uintptr) bool {
	hwnd := nativePanelWindow()
	if hwnd == 0 {
		return false
	}
	ok, _, _ := trayPost.Call(hwnd, message, 0, 0)
	return ok != 0
}

func trayExitText(language uintptr) string {
	if language&0x3ff == 0x19 { // LANG_RUSSIAN
		return "Выйти"
	}
	return "Exit"
}

func trayShieldText(language uintptr, status int) string {
	if language&0x3ff == 0x19 {
		switch status {
		case 1:
			return "Локальный щит выключен"
		case 2:
			return "Локальный щит включён"
		case 3:
			return "Локальный щит требует внимания"
		case 4:
			return "Локальный щит выключен · Фильтр трекеров включён"
		default:
			return "Состояние локального щита неизвестно"
		}
	}
	switch status {
	case 1:
		return "Local shield off"
	case 2:
		return "Local shield on"
	case 3:
		return "Local shield needs attention"
	case 4:
		return "Local shield off · Tracker filter on"
	default:
		return "Local shield status unknown"
	}
}

const (
	trayQuitItem   = 1
	trayStatusItem = 2
	trayDisabled   = 0x0003 // MF_GRAYED | MF_DISABLED
	trayTip        = 0x0004 // NIF_TIP
)

func (t *trayWindow) setStatus(status int) {
	if t.status == status && t.icon.tip[0] != 0 {
		return
	}
	t.status = status
	text := trayShieldText(t.language, status)
	clear(t.icon.tip[:])
	copy(t.icon.tip[:], syscall.StringToUTF16("Shifrus · "+text))
	t.tipPending = true
	if t.popup != 0 {
		label := syscall.StringToUTF16Ptr(text)
		user32.NewProc("ModifyMenuW").Call(t.popup, trayStatusItem, trayDisabled, trayStatusItem, uintptr(unsafe.Pointer(label)))
	}
}

func confirmExitFailure(reason string) bool {
	lang, _, _ := trayKernel.NewProc("GetUserDefaultUILanguage").Call()
	msg := "Some settings could not be restored. Choose No to return and retry, or Yes to exit with changes still applied."
	if reason == "elevation" {
		msg = "Windows did not grant permission to remove the tracker filter. Exit with the current settings still applied?"
	}
	if lang&0x3ff == 0x19 {
		msg = "Не все изменения удалось отменить. Нажмите «Нет», чтобы вернуться и повторить. Выйти с оставшимися изменениями?"
		if reason == "elevation" {
			msg = "Windows не дала разрешение убрать фильтр трекеров. Выйти и оставить текущие настройки?"
		}
	}
	body := syscall.StringToUTF16Ptr(msg)
	title := syscall.StringToUTF16Ptr("Shifrus")
	// Yes/No, warning, default No. The user can always choose to exit.
	answer, _, _ := user32.NewProc("MessageBoxW").Call(nativePanelWindow(), uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x00050134)
	return answer == 6
}

func appendTrayMenu(menu, language uintptr, state int) bool {
	appendItem := user32.NewProc("AppendMenuW")
	status := syscall.StringToUTF16Ptr(trayShieldText(language, state))
	if ok, _, _ := appendItem.Call(menu, trayDisabled, trayStatusItem, uintptr(unsafe.Pointer(status))); ok != 0 {
		appendItem.Call(menu, 0x0800, 0, 0) // MF_SEPARATOR
	}
	text := syscall.StringToUTF16Ptr(trayExitText(language))
	ok, _, _ := appendItem.Call(menu, 0, trayQuitItem, uintptr(unsafe.Pointer(text)))
	return ok != 0
}

func (t *trayWindow) menu() {
	if t.popup != 0 {
		return
	}
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	t.setStatus(currentShieldStatus())
	if !appendTrayMenu(menu, t.language, t.status) {
		return
	}
	t.popup = menu
	defer func() { t.popup = 0 }()
	var cursor struct{ x, y int32 }
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cursor)))
	setForegroundWindow.Call(t.icon.hwnd)
	// TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON. A dismiss sends
	// no command. Foreground ownership lets an outside click dismiss it.
	selected, _, _ := user32.NewProc("TrackPopupMenuEx").Call(menu, 0x182, uintptr(cursor.x), uintptr(cursor.y), t.icon.hwnd, 0)
	trayPost.Call(t.icon.hwnd, 0, 0, 0)
	if selected == trayQuitItem {
		t.exit()
	}
}

func (t *trayWindow) publish(shell uintptr, notify func(uintptr, *trayIcon) bool) bool {
	if shell == 0 || t.icon.icon == 0 {
		return false
	}
	// Explorer can re-create the taskbar without first sending a
	// destruction event. Refresh the existing ID or publish it anew.
	if shell == t.shell {
		probe := t.icon
		probe.flags = 0 // don't redraw the icon on periodic checks
		if t.tipPending {
			probe.flags = trayTip
		}
		if notify(trayModify, &probe) {
			t.tipPending = false
			return true
		}
	}
	ok := notify(trayAdd, &t.icon) || notify(trayModify, &t.icon)
	if ok {
		t.tipPending = false
	}
	return ok
}

func (t *trayWindow) refresh(force bool) {
	shell := trayDesktop()
	t.setStatus(currentShieldStatus())
	if !force && shell == t.shell && (shell == 0 || !t.tipPending && time.Now().Before(t.nextCheck)) {
		return
	}
	ok := t.publish(shell, trayNotify)
	t.shell = 0
	if ok {
		t.shell = shell
		t.nextCheck = time.Now().Add(30 * time.Second)
	}
	if trayReady.Swap(ok) != ok {
		postToPanel(panelTrayChanged)
	}
}

func trayWndProc(hwnd, msg, w, l uintptr) uintptr {
	t := activeTray.Load()
	if t != nil && t.icon.hwnd == hwnd && !t.stopping {
		switch {
		case msg == trayQuit:
			t.stopping = true
			if t.popup != 0 {
				user32.NewProc("EndMenu").Call()
			}
			return 0
		case msg == t.created && t.created != 0:
			// A broadcast can be synchronous. Don't call Explorer back
			// until the sending thread has received our reply.
			trayPost.Call(hwnd, trayRefresh, 0, 0)
			return 0
		case msg == trayRefresh || (msg == 0x0113 && w == 1): // WM_TIMER
			t.refresh(msg == trayRefresh)
			return 0
		case msg == trayClick && w == uintptr(t.icon.id):
			switch l {
			case 0x0202, 0x0400, 0x0401: // left release or keyboard activation
				if !postToPanel(panelToggle) {
					go t.show()
				}
			case 0x0205, 0x007b: // right release or context menu
				t.menu()
			}
			return 0
		case msg == 0x10: // Keep the hidden receiver alive until shutdown.
			return 0
		}
	}
	r, _, _ := trayDefault.Call(hwnd, msg, w, l)
	return r
}

func (t *trayWindow) run(started chan<- uintptr, done chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(done)
	defer close(started)
	if dpi := user32.NewProc("SetThreadDpiAwarenessContext"); dpi.Find() == nil {
		if old, _, _ := dpi.Call(^uintptr(3)); old != 0 { // PER_MONITOR_AWARE_V2
			defer dpi.Call(old)
		}
	}
	module, _, _ := trayKernel.NewProc("GetModuleHandleW").Call(0)
	name := syscall.StringToUTF16Ptr("Shifrus.Tray")
	wc := windowClass{proc: trayProc, instance: module, name: name}
	wc.size = uint32(unsafe.Sizeof(wc))
	if atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(name)), module)
	// Broadcasts such as TaskbarCreated don't reach message-only windows.
	hwnd, _, _ := user32.NewProc("CreateWindowExW").Call(0x80, uintptr(unsafe.Pointer(name)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, module, 0)
	if hwnd == 0 {
		return
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	event := syscall.StringToUTF16Ptr("TaskbarCreated")
	t.created, _, _ = user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(event)))
	if timer, _, _ := user32.NewProc("SetTimer").Call(hwnd, 1, 2500, 0); timer == 0 {
		return
	}
	var icon uintptr
	if exe, err := os.Executable(); err == nil {
		ptr, _ := syscall.UTF16PtrFromString(exe)
		browser.SystemDLL("shell32.dll").NewProc("ExtractIconExW").Call(uintptr(unsafe.Pointer(ptr)), 0, 0, uintptr(unsafe.Pointer(&icon)), 1)
	}
	if icon != 0 {
		defer user32.NewProc("DestroyIcon").Call(icon)
	} else {
		icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	t.icon = trayIcon{hwnd: hwnd, id: 1, flags: 7, message: trayClick, icon: icon}
	t.icon.size = uint32(unsafe.Sizeof(t.icon))
	t.language, _, _ = trayKernel.NewProc("GetUserDefaultUILanguage").Call()
	activeTray.Store(t)
	defer func() {
		activeTray.Store(nil)
		if trayReady.Swap(false) && !t.stopping {
			postToPanel(panelTrayChanged)
		}
		if trayDesktop() != 0 {
			trayNotify(trayDelete, &t.icon)
		}
	}()
	t.refresh(true)
	started <- hwnd
	get := user32.NewProc("GetMessageW")
	dispatch := user32.NewProc("DispatchMessageW")
	for !t.stopping {
		var msg trayMessage
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			return
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func startTray(show, exit func()) func() {
	started := make(chan uintptr, 1)
	done := make(chan struct{})
	t := &trayWindow{show: show, exit: exit}
	go t.run(started, done)
	var hwnd uintptr
	select {
	case hwnd = <-started:
	case <-time.After(time.Second): // show a regular window if Explorer stalls
	}
	return func() {
		if hwnd == 0 {
			select {
			case hwnd = <-started:
			case <-time.After(time.Second):
				return
			}
		}
		if hwnd != 0 {
			if sent, _, _ := trayPost.Call(hwnd, trayQuit, 0, 0); sent == 0 {
				return
			}
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second): // a stalled shell cannot block shutdown
		}
	}
}

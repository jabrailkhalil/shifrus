package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

// Win64 COM ABI for the small subset of WebView2.h used by the panel.
// All WebView methods and events run on the window's STA thread.
var (
	panelOLE      = browser.SystemDLL("ole32.dll")
	freeWebString = panelOLE.NewProc("CoTaskMemFree")
)

// Interface IDs and method slots are from the stable Microsoft WebView2 SDK.
// No host object, JavaScript execution API or arbitrary RPC is exposed.
func webIID(id string) syscall.GUID {
	var out syscall.GUID
	s := syscall.StringToUTF16Ptr("{" + id + "}")
	panelOLE.NewProc("CLSIDFromString").Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&out)))
	return out
}

type webObject struct{ table *[64]uintptr }

//go:uintptrescapes
func (o *webObject) call(slot int, args ...uintptr) bool {
	if o == nil {
		return false
	}
	hr, _, _ := syscall.SyscallN(o.table[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	runtime.KeepAlive(o)
	return int32(hr) >= 0
}
func (o *webObject) get(slot int) *webObject {
	var object *webObject
	if !o.call(slot, uintptr(unsafe.Pointer(&object))) {
		return nil
	}
	return object
}
func (o *webObject) query(id string) *webObject {
	var object *webObject
	iid := webIID(id)
	if !o.call(0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&object))) {
		return nil
	}
	return object
}
func (o *webObject) release() { o.call(2) }

// Only short loopback URLs and window messages are accepted.
func (o *webObject) text(slot int) string {
	var p *uint16
	if !o.call(slot, uintptr(unsafe.Pointer(&p))) || p == nil {
		return ""
	}
	defer freeWebString.Call(uintptr(unsafe.Pointer(p)))
	var buf [256]uint16
	for i := range buf {
		ch := *(*uint16)(unsafe.Add(unsafe.Pointer(p), i*2))
		if ch == 0 {
			return syscall.UTF16ToString(buf[:i])
		}
		buf[i] = ch
	}
	return ""
}

type webInvoke func(uintptr, *webObject)
type webHandler struct {
	table  *[4]uintptr
	iid    syscall.GUID
	refs   atomic.Int32
	pin    runtime.Pinner
	invoke webInvoke
}

var webHandlers sync.Map
var webHandlerTable = [4]uintptr{
	syscall.NewCallback(webQueryHandler),
	syscall.NewCallback(webRetain),
	syscall.NewCallback(webRelease),
	syscall.NewCallback(webInvokeHandler),
}
var iUnknown = webIID("00000000-0000-0000-c000-000000000046")

func webQueryHandler(h *webHandler, iid *syscall.GUID, out **webHandler) uintptr {
	if out == nil || iid == nil {
		return 0x80004003
	}
	*out = nil
	if *iid != iUnknown && *iid != h.iid {
		return 0x80004002
	}
	*out = h
	webRetain(h)
	return 0
}
func webRetain(h *webHandler) uintptr { return uintptr(h.refs.Add(1)) }
func webRelease(h *webHandler) uintptr {
	n := h.refs.Add(-1)
	if n == 0 {
		webHandlers.Delete(h)
		h.pin.Unpin()
	}
	return uintptr(n)
}
func webInvokeHandler(h *webHandler, first uintptr, arg *webObject) uintptr {
	h.invoke(first, arg)
	return 0
}
func webCallback(id string, fn webInvoke) *webHandler {
	h := &webHandler{table: &webHandlerTable, iid: webIID(id), invoke: fn}
	h.refs.Store(1)
	h.pin.Pin(h)
	webHandlers.Store(h, struct{}{})
	return h
}

// The control retains the registered handlers until Close.
func (o *webObject) on(slot int, id string, fn webInvoke) bool {
	h := webCallback(id, fn)
	defer webRelease(h)
	var token int64
	return o.call(slot, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token)))
}

func (p *nativePanel) createView(loader uintptr, dir string) bool {
	data, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return false
	}
	envHandler := webCallback("4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d", func(hr uintptr, env *webObject) {
		if p.closed {
			return
		}
		if int32(hr) < 0 || env == nil {
			p.failed("environment")
			return
		}
		handler := webCallback("6c4819f3-c9b7-4260-8127-c9f5bde7f68c", p.attach)
		defer webRelease(handler)
		if !env.call(3, p.hwnd, uintptr(unsafe.Pointer(handler))) {
			p.failed("controller")
		}
	})
	defer webRelease(envHandler)
	hr, _, _ := syscall.SyscallN(loader, 0, uintptr(unsafe.Pointer(data)), 0, uintptr(unsafe.Pointer(envHandler)))
	return int32(hr) >= 0
}

func (p *nativePanel) attach(hr uintptr, c *webObject) {
	if p.closed {
		return
	}
	if int32(hr) < 0 || c == nil {
		p.failed("attach")
		return
	}
	c.call(1) // AddRef: the callback itself holds only a borrowed reference.
	p.controller = c
	if c2 := c.query("c979903e-d4ca-4228-92eb-47ee3fa96eab"); c2 != nil {
		c2.call(27, 0x040303ff) // DefaultBackgroundColor. ARGB byte order.
		c2.release()
	}
	if c4 := c.query("97d418d5-a426-4e49-a151-e1a10f327d9e"); c4 != nil {
		c4.call(37, 0) // AllowExternalDrop
		c4.release()
	}
	core := c.get(25)
	if core == nil {
		p.failed("view")
		return
	}
	defer core.release()
	settings := core.get(3)
	if settings == nil {
		p.failed("settings")
		return
	}
	defer settings.release()
	// No browser dialogs, status bar, developer UI, context menu, host objects,
	// zoom shortcut or network error page in a fixed-size local panel.
	for _, slot := range []int{8, 10, 12, 14, 16, 18, 20} {
		settings.call(slot, 0)
	}
	if s3 := settings.query("fdb5ab74-af33-4854-84f0-0a631deb5eba"); s3 != nil {
		s3.call(24, 0) // AreBrowserAcceleratorKeysEnabled
		s3.release()
	}
	if !p.bind(core) || !p.resize() || !c.call(4, 1) {
		p.failed("configuration")
		return
	}
	entry, err := p.access.invite(p.url, false)
	if err != nil {
		p.failed("panel authorization")
		return
	}
	p.entry = entry
	dest := syscall.StringToUTF16Ptr(entry)
	if !core.call(5, uintptr(unsafe.Pointer(dest))) {
		p.failed("navigation")
	}
}

func (p *nativePanel) bind(v *webObject) bool {
	current := p.controller
	return v.on(7, "9adbe429-f36d-432b-9ddc-f8881fbd76e3", func(_ uintptr, a *webObject) {
		if a.text(3) != p.entry {
			a.call(8, 1)
		} // Cancel other navigations.
	}) && v.on(44, "d4c185fe-c81c-4989-97af-2d3fa7ab5651", func(_ uintptr, a *webObject) {
		a.call(6, 1) // NewWindowRequested.Handled
	}) && v.on(23, "15e1c6a3-c72a-4df3-91d7-d097fbec6bfd", func(_ uintptr, a *webObject) {
		a.call(7, 2) // PermissionRequested.State = DENY
	}) && v.on(34, "57213f19-00e6-49fa-8e07-898ea01ecbd2", func(_ uintptr, a *webObject) {
		if p.closed || current != p.controller || (a.text(3) != p.url && a.text(3) != p.entry) {
			return
		}
		// Never run a modal drag loop or destroy the control inside a COM callback.
		message := a.text(5)
		switch message {
		case "smoke:home", "smoke:settings", "smoke:error":
			if !smokeUI {
				return
			}
			switch message {
			case "smoke:home":
				p.post(panelSmokeHome)
			case "smoke:settings":
				p.post(panelSmokeSettings)
			case "smoke:error":
				panelSmokeFailed("JavaScript error")
			}
		case "park":
			p.idleOK = true
		case "minimize":
			p.post(panelMinimize)
		case "close":
			p.post(wmPanelClose)
		case "drag":
			p.post(panelDrag)
		case "release":
			p.post(panelRelease)
		default:
			if dx, dy, ok := panelDragOffset(message); ok {
				panelPost.Call(p.hwnd, panelMove, uintptr(dx), uintptr(dy))
			}
		}
	}) && v.on(15, "d33a35bf-1c49-4f98-93ab-006e0533fe1c", func(_ uintptr, a *webObject) {
		if current != p.controller {
			return
		}
		var ok int32
		if !a.call(3, uintptr(unsafe.Pointer(&ok))) || ok == 0 {
			p.failed("load")
			return
		}
		p.post(panelShow)
	}) && v.on(25, "79e0aea4-990b-42d9-aa1d-0fcc2e5bc7f1", func(_ uintptr, a *webObject) {
		if current != p.controller {
			return
		}
		var kind int32
		if a.call(3, uintptr(unsafe.Pointer(&kind))) && kind <= 1 {
			p.failed("renderer")
		}
	})
}

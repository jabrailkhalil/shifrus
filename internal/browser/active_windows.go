//go:build windows

package browser

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	enumTopLevel     = user.NewProc("EnumWindows")
	windowClass      = user.NewProc("GetClassNameW")
	windowVisible    = user.NewProc("IsWindowVisible")
	windowOwner      = user.NewProc("GetWindow")
	windowMinimized  = user.NewProc("IsIconic")
	windowProcess    = user.NewProc("GetWindowThreadProcessId")
	windowAttribute  = SystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	imagePath        = SystemDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")
	queryAssociation = SystemDLL("shlwapi.dll").NewProc("AssocQueryStringW")
	collectWindow    = syscall.NewCallback(browserWindow)
)

type windowOrder struct {
	exclude           uint32
	normal, minimized []uint32
}

// EnumWindows calls this synchronously in desktop order. Only check browser
// window classes, not window titles, URLs, profiles or process command lines.
func browserWindow(hwnd uintptr, found *windowOrder) uintptr {
	if visible, _, _ := windowVisible.Call(hwnd); visible == 0 {
		return 1
	}
	if owner, _, _ := windowOwner.Call(hwnd, 4 /* GW_OWNER */); owner != 0 {
		return 1
	}
	var cls [48]uint16
	windowClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
	switch syscall.UTF16ToString(cls[:]) {
	case "Chrome_WidgetWin_1", "MozillaWindowClass":
	default:
		return 1
	}
	var pid, cloaked uint32
	windowProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == found.exclude {
		return 1
	}
	windowAttribute.Call(hwnd, 14 /* DWMWA_CLOAKED */, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	if cloaked != 0 {
		return 1
	}
	if minimized, _, _ := windowMinimized.Call(hwnd); minimized != 0 {
		found.minimized = append(found.minimized, pid)
	} else {
		found.normal = append(found.normal, pid)
	}
	return 1
}

// Paths discovered from windows and protocol associations are only compared
// with the existing catalog. Never add, launch or return a discovered path.
func catalogID(catalog []Browser, path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	for _, b := range catalog {
		if strings.EqualFold(b.Path, path) {
			return b.ID
		}
	}
	return ""
}

func processBrowser(catalog []Browser, pid uint32, buf []uint16) string {
	h, err := syscall.OpenProcess(0x1000 /* PROCESS_QUERY_LIMITED_INFORMATION */, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	n := uint32(len(buf))
	ok, _, _ := imagePath.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || n >= uint32(len(buf)) {
		return ""
	}
	return catalogID(catalog, syscall.UTF16ToString(buf[:n]))
}

// WindowBrowsers reports only known IDs, frontmost first. Minimized windows
// rank below visible ones. The app-mode browser that hosts our panel is skipped.
func WindowBrowsers(catalog []Browser, panelPID int) []string {
	if len(catalog) == 0 {
		return nil
	}
	order := windowOrder{exclude: uint32(panelPID)}
	if ok, _, _ := enumTopLevel.Call(collectWindow, uintptr(unsafe.Pointer(&order))); ok == 0 {
		return nil
	}
	var ids []string
	seenPID := make(map[uint32]bool)
	seenID := make(map[string]bool)
	buf := make([]uint16, 32768)
	for _, pid := range append(order.normal, order.minimized...) {
		if seenPID[pid] {
			continue
		}
		seenPID[pid] = true
		if id := processBrowser(catalog, pid, buf); id != "" && !seenID[id] {
			ids = append(ids, id)
			seenID[id] = true
		}
	}
	return ids
}

func DefaultBrowser(catalog []Browser) string {
	const protocol, executable = 0x1000, 2 // ASSOCF_IS_PROTOCOL, ASSOCSTR_EXECUTABLE
	open, _ := syscall.UTF16PtrFromString("open")
	buf := make([]uint16, 32768)
	for _, scheme := range []string{"https", "http"} {
		name, _ := syscall.UTF16PtrFromString(scheme)
		n := uint32(len(buf))
		hr, _, _ := queryAssociation.Call(protocol, executable, uintptr(unsafe.Pointer(name)),
			uintptr(unsafe.Pointer(open)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		if hr == 0 && n > 0 && n <= uint32(len(buf)) {
			if id := catalogID(catalog, syscall.UTF16ToString(buf[:n])); id != "" {
				return id
			}
		}
	}
	return ""
}

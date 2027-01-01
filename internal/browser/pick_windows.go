//go:build windows

package browser

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const HasPicker = true

// Win32 OPENFILENAMEW. The caller cannot supply a path in the HTTP request.
// The Win32 ABI has no Macintosh-only lpEditInfo or lpstrPrompt fields.
type openFileName struct {
	size                               uint32
	owner, instance                    uintptr
	filter, custom                     *uint16
	maxCustom, index                   uint32
	file                               *uint16
	maxFile                            uint32
	fileTitle                          *uint16
	maxTitle                           uint32
	initialDir, title                  *uint16
	flags                              uint32
	offset, extension                  uint16
	defExt                             *uint16
	userData, hook, template, reserved uintptr
	reservedValue, flagsEx             uint32
}

func Pick(owner uintptr, ru bool) (string, error) {
	title, filter := "Choose browser executable", "Browser executables"
	if ru {
		title, filter = "Выберите файл браузера", "Браузеры"
	}
	return pickExecutable(owner, title, filter, "chrome.exe;msedge.exe;browser.exe;brave.exe;vivaldi.exe;opera.exe;chromium.exe;firefox.exe")
}

func PickReviewFile(owner uintptr, ru bool) (string, error) {
	if ru {
		return pickExecutable(owner, "Выберите файл для проверки", "Все файлы", "*.*")
	}
	return pickExecutable(owner, "Choose a file to check", "All files", "*.*")
}

func PickPortable(owner uintptr, ru bool) (string, error) {
	title, filter := "Select a trusted standalone program", "Windows executables"
	if ru {
		title, filter = "Выберите проверенную программу из одного файла", "Программы Windows"
	}
	return pickExecutable(owner, title, filter, "*.exe")
}

func pickExecutable(owner uintptr, title, filter, mask string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	filters := utf16.Encode([]rune(filter + "\x00" + mask + "\x00\x00"))
	caption, _ := syscall.UTF16PtrFromString(title)
	buf := make([]uint16, 32768)
	dialog := openFileName{owner: owner, title: caption, filter: &filters[0], file: &buf[0], maxFile: uint32(len(buf)),
		index: 1, flags: 0x80000 | 0x1000 | 0x800 | 0x8 | 0x4 | 0x02000000} // Explorer, existing file and path, no chdir, no recent files
	dialog.size = uint32(unsafe.Sizeof(dialog))
	dll := systemDLL("comdlg32.dll")
	if dll == nil {
		return "", errors.New("file dialog unavailable")
	}
	ok, _, _ := dll.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&dialog)))
	if ok == 0 {
		if code, _, _ := dll.NewProc("CommDlgExtendedError").Call(); code != 0 {
			return "", fmt.Errorf("file dialog: %d", code)
		}
		return "", nil
	}
	return syscall.UTF16ToString(buf), nil
}

// Read the product resource without starting the selected application.
// This is a compatibility check, not an Authenticode verification.
func productName(path string) string {
	dll := systemDLL("version.dll")
	if dll == nil {
		return ""
	}
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	n, _, _ := dll.NewProc("GetFileVersionInfoSizeW").Call(uintptr(unsafe.Pointer(file)), 0)
	if n == 0 || n > 4<<20 {
		return ""
	}
	data := make([]byte, n)
	start := uintptr(unsafe.Pointer(&data[0]))
	if ok, _, _ := dll.NewProc("GetFileVersionInfoW").Call(uintptr(unsafe.Pointer(file)), 0, n, uintptr(unsafe.Pointer(&data[0]))); ok == 0 {
		return ""
	}
	query := func(path string) []uint16 {
		name, _ := syscall.UTF16PtrFromString(path)
		var ptr unsafe.Pointer
		var length uint32
		ok, _, _ := dll.NewProc("VerQueryValueW").Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&ptr)), uintptr(unsafe.Pointer(&length)))
		if ok == 0 || length == 0 || ptr == nil {
			return nil
		}
		units := uintptr(length)
		if path == "\\VarFileInfo\\Translation" {
			units /= 2
		}
		if uintptr(ptr) < start || uintptr(ptr)-start >= n || units > (n-(uintptr(ptr)-start))/2 {
			return nil
		}
		return unsafe.Slice((*uint16)(ptr), units)
	}
	translations := query("\\VarFileInfo\\Translation")
	for i := 0; i+1 < len(translations); i += 2 {
		key := fmt.Sprintf("\\StringFileInfo\\%04x%04x\\ProductName", translations[i], translations[i+1])
		if value := syscall.UTF16ToString(query(key)); value != "" {
			return value
		}
	}
	return ""
}

func Manual(path string) (Browser, error) {
	bad := errors.New("unsupported browser")
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || strings.Contains(path[2:], ":") {
		return Browser{}, bad
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Browser{}, bad
	}
	name := strings.ToLower(filepath.Base(path))
	product := strings.ToLower(strings.TrimSpace(productName(path)))
	var family, label string
	if strings.Contains(product, "installer") || strings.Contains(product, "setup") {
		return Browser{}, bad
	}
	switch {
	case name == "firefox.exe" && (product == "firefox" || strings.HasPrefix(product, "mozilla firefox") || strings.HasPrefix(product, "firefox esr")):
		family, label = "firefox", "Firefox"
	case name == "chrome.exe" && (product == "cent browser" || product == "centbrowser"):
		family, label = "cent", "Cent Browser"
	case name == "chrome.exe" && strings.HasPrefix(product, "google chrome"):
		family, label = "chrome", "Chrome"
	case name == "msedge.exe" && strings.HasPrefix(product, "microsoft edge"):
		family, label = "edge", "Edge"
	case (name == "chromium.exe" || name == "chrome.exe") && strings.HasPrefix(product, "chromium"):
		family, label = "chromium", "Chromium"
	case name == "brave.exe" && strings.HasPrefix(product, "brave"):
		family, label = "brave", "Brave"
	case name == "browser.exe" && (strings.Contains(product, "yandex") || strings.Contains(product, "яндекс")):
		family, label = "yandex", "Yandex"
	case name == "vivaldi.exe" && strings.HasPrefix(product, "vivaldi"):
		family, label = "vivaldi", "Vivaldi"
	case name == "opera.exe" && strings.HasPrefix(product, "opera"):
		family, label = "opera", "Opera"
		if strings.Contains(product, "gx") {
			family, label = "operagx", "Opera GX"
		}
	default:
		return Browser{}, bad
	}
	sum := sha256.Sum256([]byte(strings.ToLower(path)))
	return Browser{ID: fmt.Sprintf("manual-%s-%x", family, sum[:8]), Family: family, Name: label, Path: path, Custom: true}, nil
}

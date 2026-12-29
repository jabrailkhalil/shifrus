//go:build windows

package browser

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"syscall"
	"unsafe"
)

func SystemDLL(name string) *syscall.LazyDLL {
	dll := systemDLL(name)
	if dll == nil {
		panic("Windows system directory unavailable")
	}
	return dll
}

// Fetch system components by absolute path even when a portable application
// is started in the same directory as arbitrary downloads.
func systemDLL(name string) *syscall.LazyDLL {
	var dir [32768]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&dir[0])), uintptr(len(dir)))
	if n == 0 || n >= uintptr(len(dir)) {
		return nil
	}
	return syscall.NewLazyDLL(syscall.UTF16ToString(dir[:n]) + "\\" + name)
}

var (
	shell = systemDLL("shell32.dll")
	gdi   = systemDLL("gdi32.dll")
	user  = systemDLL("user32.dll")
)

type bitmapHeader struct {
	size                   uint32
	width, height          int32
	planes, bits           uint16
	compression, imageSize uint32
	xppm, yppm             int32
	used, important        uint32
}

// IconPNG reads a single local icon resource. It never starts the browser.
// The UI falls back to its own globe if resources are missing or opaque.
func IconPNG(b Browser) []byte {
	if shell == nil || gdi == nil || user == nil || !Available(b) {
		return nil
	}
	name, err := syscall.UTF16PtrFromString(b.Path)
	if err != nil {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var icon uintptr
	n, _, _ := shell.NewProc("ExtractIconExW").Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&icon)), 0, 1)
	if n != 1 || icon == 0 {
		return nil
	}
	defer user.NewProc("DestroyIcon").Call(icon)
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		return nil
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	const side = 32
	header := bitmapHeader{width: side, height: -side, planes: 1, bits: 32}
	header.size = uint32(unsafe.Sizeof(header))
	var buffer unsafe.Pointer
	bitmap, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&buffer)), 0, 0)
	if bitmap == 0 {
		return nil
	}
	defer gdi.NewProc("DeleteObject").Call(bitmap)
	if buffer == nil {
		return nil
	}
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bitmap)
	if old == 0 || old == ^uintptr(0) {
		return nil
	}
	defer gdi.NewProc("SelectObject").Call(dc, old)
	pixels := unsafe.Slice((*byte)(buffer), side*side*4)
	clear(pixels)
	if ok, _, _ := user.NewProc("DrawIconEx").Call(dc, 0, 0, icon, side, side, 0, 0, 3); ok == 0 {
		return nil
	}
	if ok, _, _ := gdi.NewProc("GdiFlush").Call(); ok == 0 {
		return nil
	}
	// The DIB is top down, BGRA, with premultiplied alpha.
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	visible := false
	for i := 0; i < len(pixels); i += 4 {
		if pixels[i+3] == 0 {
			continue
		}
		visible = true
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], pixels[i+3]
	}
	if !visible {
		return nil
	}
	var result bytes.Buffer
	if png.Encode(&result, img) != nil {
		return nil
	}
	return result.Bytes()
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestPanelStylesWithAndWithoutTray(t *testing.T) {
	const topmost, tool, app = 8, 0x80, 0x40000
	style := uintptr(topmost | app)
	for _, ready := range []bool{true, true, false, false, true} {
		style = panelStyleForTray(style, ready)
		if style&topmost == 0 || (style&tool != 0) != ready || (style&app != 0) == ready {
			t.Fatalf("tray available=%v style=%#x", ready, style)
		}
	}
}

func TestPanelBoundsDPI(t *testing.T) {
	area := panelRect{-2560, 0, 0, 1368}
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		r := panelBounds(area, panelRect{}, dpi, true)
		if r.right-r.left != (390*dpi+48)/96 || r.bottom-r.top != (466*dpi+48)/96 {
			t.Fatalf("DPI %d unexpected panel dimensions %v", dpi, r)
		}
		for _, pos := range []int32{-11000, 11000} {
			clamped := panelBounds(area, panelRect{left: pos, top: pos}, dpi, false)
			if clamped.left < area.left || clamped.right > area.right || clamped.top < area.top || clamped.bottom > area.bottom {
				t.Fatalf("DPI %d caption out of bounds %v", dpi, clamped)
			}
		}
	}
	small := panelRect{20, 55, 330, 375}
	if r := panelBounds(small, panelRect{}, 144, true); r != small {
		t.Fatalf("small monitor %v", r)
	}
}

func TestPanelMessages(t *testing.T) {
	if x, y, ok := panelDragOffset("move:-1024:500"); !ok || x != -1024 || y != 500 {
		t.Fatal(x, y, ok)
	}
	for _, value := range []string{"", "move:0", "move:0:1:0", "drag:5:4", "move:1.9:2", "move:-99999999:1", "move:1:99999999"} {
		if _, _, ok := panelDragOffset(value); ok {
			t.Fatalf("unexpected move %q", value)
		}
	}
	if launchNativePanel("https://example.com", &panelAccess{}) != nil {
		t.Fatal("non-local navigation accepted")
	}
	t.Setenv("SHIFRUS_BROWSER_PANEL", "1")
	if launchNativePanel("http://127.0.0.1:8080", &panelAccess{}) != nil {
		t.Fatal("browser fallback disabled")
	}
}

func TestPanelLoaderVerification(t *testing.T) {
	root := filepath.Join(t.TempDir(), "проверка")
	file, err := openPanelLoader(root)
	if err != nil {
		t.Fatal(err)
	}
	name := file.Name()
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := openPanelLoader(root)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	bad := []byte("not the Microsoft loader")
	if err = os.WriteFile(name, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := openPanelLoader(root); err == nil {
		f.Close()
		t.Fatal("accepted other file")
	}
	data, err := os.ReadFile(name)
	if err != nil || !bytes.Equal(data, bad) {
		t.Fatal("overwrote unexpected file", err)
	}
}

func TestPanelCOMLifetime(t *testing.T) {
	h := webCallback("57213f19-00e6-49fa-8e07-898ea01ecbd2", func(uintptr, *webObject) {})
	var result *webHandler
	unknown := syscall.GUID{Data1: 1}
	if webQueryHandler(h, &unknown, &result) == 0 || result != nil {
		t.Fatal("unexpected interface")
	}
	if webQueryHandler(h, &iUnknown, &result) != 0 || result != h || webRelease(result) != 1 {
		t.Fatal("IUnknown reference")
	}
	if webQueryHandler(h, &h.iid, &result) != 0 || result != h || webRelease(result) != 1 {
		t.Fatal("handler reference")
	}
	if webRelease(h) != 0 {
		t.Fatal("leaked event handler")
	}
	if _, ok := webHandlers.Load(h); ok {
		t.Fatal("handler still retained")
	}
}

package main

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestTrayStatusLabels(t *testing.T) {
	for _, tc := range []struct {
		status int
		en, ru string
	}{
		{0, "Local shield status unknown", "Состояние локального щита неизвестно"},
		{4, "Local shield off · Tracker filter on", "Локальный щит выключен · Фильтр трекеров включён"},
		{1, "Local shield off", "Локальный щит выключен"},
		{2, "Local shield on", "Локальный щит включён"},
		{3, "Local shield needs attention", "Локальный щит требует внимания"},
	} {
		for language, want := range map[uintptr]string{0x419: tc.ru, 0x409: tc.en, 0: tc.en} {
			w := trayWindow{language: language}
			w.setStatus(tc.status)
			if got := syscall.UTF16ToString(w.icon.tip[:]); got != "Shifrus · "+want || w.icon.tip[127] != 0 {
				t.Fatalf("status %d language %x tooltip %q", tc.status, language, got)
			}
			if trayShieldText(language, tc.status) != want || trayShieldText(language, 100) != trayShieldText(language, 0) {
				t.Fatalf("status %d language %x menu", tc.status, language)
			}
		}
	}
}

func TestTrayStatusRefreshAndRecovery(t *testing.T) {
	w := trayWindow{language: 0x419, shell: 10, icon: trayIcon{icon: 20, flags: 7, id: 1, message: trayClick}}
	w.setStatus(4)
	check := func(action uintptr, flags uint32, status int, ok bool) func(uintptr, *trayIcon) bool {
		return func(got uintptr, data *trayIcon) bool {
			t.Helper()
			if got != action || data.flags != flags || syscall.UTF16ToString(data.tip[:]) != "Shifrus · "+trayShieldText(w.language, status) {
				t.Fatalf("action %d flags %d tooltip %q", got, data.flags, syscall.UTF16ToString(data.tip[:]))
			}
			return ok
		}
	}
	if !w.publish(10, check(trayModify, trayTip, 4, true)) || w.tipPending {
		t.Fatal("status update not acknowledged")
	}
	w.setStatus(4)
	if w.tipPending || !w.publish(10, check(trayModify, 0, 4, true)) {
		t.Fatal("unchanged status caused a redraw")
	}
	w.setStatus(1)
	if !w.tipPending {
		t.Fatal("missing tooltip update")
	}
	if w.publish(0, nil) || !w.tipPending {
		t.Fatal("lost the pending tooltip during Explorer restart")
	}
	if !w.publish(11, check(trayAdd, 7, 1, true)) || w.tipPending {
		t.Fatal("new Explorer did not receive the latest status")
	}
	w.shell = 11
	w.setStatus(3)
	var count int
	if !w.publish(11, func(action uintptr, data *trayIcon) bool {
		count++
		if count == 1 {
			return check(trayModify, trayTip, 3, false)(action, data)
		}
		return check(trayAdd, 7, 3, true)(action, data)
	}) || count != 2 || w.tipPending {
		t.Fatal("lost registration with a reused Explorer handle")
	}
}

func TestTrayStatusMenu(t *testing.T) {
	// Use a real detached Win32 menu. It is never displayed or attached to Explorer.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	menu, _, err := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	w := trayWindow{language: 0x419, popup: menu}
	if !appendTrayMenu(menu, w.language, 1) {
		t.Fatal("no Exit action")
	}
	check := func(position uintptr, required, forbidden uintptr, want string) {
		t.Helper()
		const byPosition = 0x400
		flags, _, _ := user32.NewProc("GetMenuState").Call(menu, position, byPosition)
		var buf [128]uint16
		user32.NewProc("GetMenuStringW").Call(menu, position, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), byPosition)
		if flags&required == 0 || flags&forbidden != 0 || syscall.UTF16ToString(buf[:]) != want {
			t.Fatalf("menu item %d flags %x text %q", position, flags, syscall.UTF16ToString(buf[:]))
		}
	}
	check(0, trayDisabled, 0x800, trayShieldText(w.language, 1))
	check(1, 0x800, 0, "")
	w.setStatus(4)
	check(0, trayDisabled, 0x800, trayShieldText(w.language, 4))
	id, _, _ := user32.NewProc("GetMenuItemID").Call(menu, 2)
	flags, _, _ := user32.NewProc("GetMenuState").Call(menu, trayQuitItem, 0)
	if id != trayQuitItem || flags&trayDisabled != 0 {
		t.Fatal("Exit must remain available after a status change")
	}
}

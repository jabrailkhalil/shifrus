package main

import (
	"slices"
	"testing"
)

func TestTrayRegistrationRecovery(t *testing.T) {
	// Never contact Explorer or create an icon during package tests.
	for _, tc := range []struct {
		name                  string
		previous, shell, icon uintptr
		success               int
		actions               []uintptr
	}{
		{"no shell", 10, 0, 20, 0, nil},
		{"no icon", 10, 10, 0, 0, nil},
		{"start", 0, 10, 20, 1, []uintptr{trayAdd}},
		{"still there", 10, 10, 20, 1, []uintptr{trayModify}},
		{"restarted", 10, 11, 20, 1, []uintptr{trayAdd}},
		{"lost registration", 10, 10, 20, 2, []uintptr{trayModify, trayAdd}},
		{"duplicate id", 0, 10, 20, 2, []uintptr{trayAdd, trayModify}},
		{"unavailable", 10, 10, 20, 0, []uintptr{trayModify, trayAdd, trayModify}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := trayWindow{shell: tc.previous, icon: trayIcon{icon: tc.icon, flags: 7, id: 1, message: trayClick}}
			var actions []uintptr
			ok := w.publish(tc.shell, func(action uintptr, data *trayIcon) bool {
				actions = append(actions, action)
				if data.id != 1 || data.message != trayClick || data.icon != tc.icon {
					t.Fatal("notification identity changed")
				}
				if action == trayAdd && data.flags != 7 {
					t.Fatal("no icon, tooltip or callback on retry")
				}
				return len(actions) == tc.success
			})
			if ok != (tc.success > 0) || !slices.Equal(actions, tc.actions) || w.icon.flags != 7 {
				t.Fatalf("available=%v calls=%v flags=%v", ok, actions, w.icon.flags)
			}
		})
	}
}

func TestTrayExitText(t *testing.T) {
	if trayExitText(0x419) != "Выйти" || trayExitText(0x409) != "Exit" || trayExitText(0) != "Exit" {
		t.Fatal("unexpected menu label")
	}
}

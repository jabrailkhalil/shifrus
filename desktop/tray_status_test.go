package main

import "testing"

func TestTrayStatusShowsOnlyLastLocalSwitch(t *testing.T) {
	for _, test := range []struct {
		view basicView
		want int
	}{
		{basicView{}, 0},
		{basicView{Error: "history"}, 3},
		{basicView{Revision: "status", Filter: "available", CanApply: true}, 1},
		{basicView{Revision: "status", Filter: "reversible", Enabled: true}, 2},
		{basicView{Revision: "status", Filter: "empty", Enabled: true, CanApply: true}, 3},
		{basicView{Revision: "status", Filter: "unavailable", Partial: true}, 3},
		{basicView{Revision: "status", Filter: "reversible", AlwaysOn: true}, 4},
	} {
		if got := localShieldStatus(test.view); got != test.want {
			t.Fatalf("%+v => %d want %d", test.view, got, test.want)
		}
	}
}

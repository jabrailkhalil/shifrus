package browser

import "testing"

func TestPanelPrefersInstalledChoiceWithoutReorderingCatalog(t *testing.T) {
	input := []Browser{{ID: "chrome"}, {ID: "brave"}, {ID: "edge"}, {ID: "manual", Custom: true}}
	got := panelHosts(input, "edge")
	if len(got) != 4 || got[0].ID != "edge" || got[1].ID != "chrome" || got[2].ID != "brave" || got[3].ID != "manual" || input[0].ID != "chrome" {
		t.Fatal(got)
	}
	for _, id := range []string{"", "manual", "removed"} {
		if panelHosts(input, id)[0].ID != "chrome" {
			t.Fatal(id)
		}
	}
}

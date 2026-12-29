//go:build darwin && cgo

package browser

import (
	"bytes"
	"image/png"
	"path/filepath"
	"testing"
)

func TestMacRealBrowserIcon(t *testing.T) {
	list := Detect()
	if len(list) == 0 {
		t.Skip("no supported browser installed")
	}
	data := IconPNG(list[0])
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal("expected PNG from installed browser", list[0].ID, err)
	}
	if bounds := decoded.Bounds(); bounds.Dx() != 64 || bounds.Dy() != 64 {
		t.Fatal(bounds)
	}
	if !bytes.Equal(data, IconPNG(list[0])) {
		t.Fatal("unstable icon")
	}
	unknown := list[0]
	unknown.Path = filepath.Join(t.TempDir(), "fake.app", "Contents", "MacOS", "firefox")
	if IconPNG(unknown) != nil {
		t.Fatal("unverified icon was returned")
	}
}

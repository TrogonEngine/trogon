package ui

import (
	"image"
	"testing"
)

func TestDrawIcon(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 40, 40))
	if DrawIcon(dst, "no-such-icon", image.Pt(20, 20), 16, 0xffffff) || DrawIcon(dst, "cube", image.Pt(20, 20), 0, 0xffffff) {
		t.Fatal("drew a missing icon")
	}
	if !DrawIcon(dst, "stop", image.Pt(20, 20), 16, 0x123456) {
		t.Fatal("icon not found")
	}
	if c := dst.RGBAAt(20, 20); c.R != 0x12 || c.G != 0x34 || c.B != 0x56 || dst.RGBAAt(2, 2).A != 0 {
		t.Fatal("colour or position", c)
	}
	// The logo keeps its own colours.
	DrawIcon(dst, "trogon-logo", image.Pt(20, 20), 32, 0x123456)
	if c := dst.RGBAAt(17, 29); c.R < 200 {
		t.Fatal("logo breast", c)
	}
}

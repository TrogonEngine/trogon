package ui

import (
	"image/color"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func TestFieldSwatch(t *testing.T) {
	fields := &ui.FieldPanel{}
	for _, alpha := range []byte{0, 128, 255} {
		fields.Rows = append(fields.Rows, ui.FieldLine{Label: "Tint (sRGB)", Value: "#FF0000", HasSwatch: true, Swatch: [4]byte{255, 0, 0, alpha}})
	}
	p := ui.Editor{Width: 1280, Height: 800, Fields: fields}
	img := EditorOverlay(p)
	rect := fields.Bounds(p.Width, p.Height)
	x, y := rect.Max.X-67, rect.Min.Y+ui.FieldTop+(ui.EditorRow-16)/2+1
	red := color.RGBA{255, 0, 0, 255}
	for i := range fields.Rows {
		if got := img.RGBAAt(x, y+i*ui.EditorRow); got != red {
			t.Fatalf("solid half row %d = %v", i, got)
		}
	}
	x += 24
	if img.RGBAAt(x, y) != (color.RGBA{96, 96, 96, 255}) || img.RGBAAt(x+4, y) != (color.RGBA{192, 192, 192, 255}) {
		t.Fatal("transparent checkerboard")
	}
	if c := img.RGBAAt(x, y+ui.EditorRow); c.R < 175 || c.R > 177 || c.G < 47 || c.G > 49 || c.B != c.G || c.A != 255 {
		t.Fatal("translucent", c)
	}
	if img.RGBAAt(x, y+2*ui.EditorRow) != red {
		t.Fatal("opaque")
	}
}

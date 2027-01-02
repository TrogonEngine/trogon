package textfx

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/internal/glyphs"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// textOf returns the letters of s, which may have lines.
func textOf(t testing.TB, s string, points, scale float32) *Text {
	t.Helper()
	return textAs(t, s, points, scale, Normal)
}

// textAs returns a text with the masks that a kind of antialiasing needs.
func textAs(t testing.TB, s string, points, scale float32, smooth Antialias) *Text {
	t.Helper()
	fine := scale
	if smooth == High {
		fine *= 2
	}
	all, size, err := glyphs.Of(glyphs.Bold(), s, float64(points*fine))
	if err != nil {
		t.Fatal(err)
	}
	text := &Text{Scale: scale, Color: widget.ColorWhite, Antialias: smooth, Size: geometry.Sz(size.Width/fine, size.Height/fine)}
	for _, g := range all {
		text.Letters = append(text.Letters, Letter{Mask: g.Mask, Baseline: g.Baseline, Line: g.Line})
	}
	return text
}

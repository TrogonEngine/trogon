package primitives_test

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// quietCanvas keeps nothing it is given, so a benchmark counts the widget's
// own work.
type quietCanvas struct{ uitest.MockCanvas }

func (*quietCanvas) DrawText(string, geometry.Rect, float32, widget.Color, bool, widget.TextAlign) {}
func (*quietCanvas) DrawImage(image.Image, geometry.Point)                                         {}

// BenchmarkWrappedText lays out and draws a wrapped paragraph that does not
// change, as a screen does every frame.
func BenchmarkWrappedText(b *testing.B) {
	ctx, canvas := widget.NewContext(), &quietCanvas{}
	tw := primitives.Text(paragraph).FontSize(16)
	c := geometry.Loose(geometry.Sz(150, 1000))
	b.ReportAllocs()
	for b.Loop() {
		tw.Layout(ctx, c)
		tw.Draw(ctx, canvas)
	}
}

// BenchmarkWrappedTextShaper is BenchmarkWrappedText through a host's shaper
// that keeps its paragraphs.
func BenchmarkWrappedTextShaper(b *testing.B) {
	ctx, canvas := widget.NewContext(), &quietCanvas{}
	tw := primitives.Text(paragraph).FontSize(16).Shaper(&fakeShaper{})
	c := geometry.Loose(geometry.Sz(150, 1000))
	b.ReportAllocs()
	for b.Loop() {
		tw.Layout(ctx, c)
		tw.Draw(ctx, canvas)
	}
}

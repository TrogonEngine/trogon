package gauge_test

import (
	"image"
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var red = gauge.Colors(widget.RGBA(1, 0, 0, 1), widget.RGBA(0, 0, 1, 1))

// filled returns the share of the colored pixels that show the value.
func filled(img *image.RGBA) (share float64, colored int) {
	value := 0
	for i := 0; i < len(img.Pix); i += 4 {
		r, b := img.Pix[i], img.Pix[i+2]
		if img.Pix[i+3] > 200 && (r > 200 && b < 60 || b > 200 && r < 60) {
			colored++
			if r > b {
				value++
			}
		}
	}
	return float64(value) / float64(max(1, colored)), colored
}

func draw(w widget.Widget, size int) *image.RGBA {
	r := offscreen.NewRenderer(size, size, offscreen.WithBackground(widget.ColorTransparent))
	r.Render(primitives.Stack(w))
	return r.Image()
}

// Every shape shows as much as the value says.
func TestShares(t *testing.T) {
	for _, shape := range []gauge.Shape{gauge.Bar, gauge.Circle, gauge.Arc, gauge.Column} {
		for _, segments := range []int{1, 5} {
			for _, v := range []float64{0, .3, .5, .8, 1} {
				w := gauge.New(gauge.Value(v), gauge.ShapeOpt(shape), gauge.Segments(segments), gauge.Length(160), gauge.Diameter(160), gauge.Thickness(20), red)
				share, colored := filled(draw(w, 200))
				if math.Abs(share-v) > .04 || colored < 1000 {
					t.Errorf("%v in %d parts shows %.3f of %d pixels, want %v", shape, segments, share, colored, v)
				}
			}
		}
	}
}

func TestValueIsLimited(t *testing.T) {
	for v, want := range map[float64]float64{-1: 0, 2: 1, math.Inf(1): 1, math.Inf(-1): 0, .25: .25} {
		if got := gauge.New(gauge.Value(v)).Value(); got != want {
			t.Errorf("%v is %v", v, got)
		}
	}
	if got := gauge.New(gauge.Value(math.NaN())).Value(); got != 0 {
		t.Errorf("no number is %v", got)
	}
}

// An open window follows the signals, and rests when the value is the same.
func TestFollows(t *testing.T) {
	value, shape := state.NewSignal(.5), state.NewSignal(gauge.Bar)
	w := gauge.New(gauge.ValueSignal(value), gauge.ShapeSignal(shape), red, gauge.Label("Health"))
	win := offscreen.NewWindow(primitives.Stack(w))
	defer win.Close()
	win.Resize(300, 300, 1)
	win.Draw()
	if w.Size() != geometry.Sz(220, 12) {
		t.Errorf("the bar is %v", w.Size())
	}
	value.Set(.5)
	if _, changed := win.Draw(); changed {
		t.Error("the same value draws again")
	}
	value.Set(1)
	img, changed := win.Draw()
	if share, _ := filled(img); !changed || share < .97 {
		t.Errorf("after a change it shows %v", share)
	}
	shape.Set(gauge.Arc)
	win.Draw()
	if w.Size() != geometry.Sz(72, 72) || w.Shape().String() != "arc" {
		t.Errorf("the %v is %v", w.Shape(), w.Size())
	}
	if w.AccessibilityValue() != "100%" || w.AccessibilityLabel() != "Health" {
		t.Error("it is not described")
	}
}

// painter draws circles itself, and leaves the rest.
type painter struct{ got gauge.PaintState }

func (p *painter) PaintGauge(canvas widget.Canvas, s gauge.PaintState) {
	p.got = s
	if s.Shape == gauge.Circle {
		canvas.DrawRect(s.Bounds, widget.RGBA(0, 1, 0, 1))
		return
	}
	gauge.DefaultPainter{}.PaintGauge(canvas, s)
}

func TestPainter(t *testing.T) {
	p, value := &painter{}, state.NewSignal(.5)
	shape := state.NewSignal(gauge.Bar)
	w := gauge.New(gauge.PainterOpt(p), gauge.ValueSignal(value), gauge.ShapeSignal(shape), red, gauge.Low(.2, widget.RGBA(1, 1, 0, 1)))
	win := offscreen.NewWindow(primitives.Stack(w))
	defer win.Close()
	win.Resize(300, 300, 1)
	img, _ := win.Draw()
	if share, _ := filled(img); math.Abs(share-.5) > .04 || p.got.Low {
		t.Errorf("the bar shows %v of %+v", share, p.got)
	}
	value.Set(.1)
	shape.Set(gauge.Circle)
	img, _ = win.Draw()
	if img.RGBAAt(1, 1).G != 255 || p.got.Value != .1 || !p.got.Low || p.got.Color != widget.RGBA(1, 1, 0, 1) {
		t.Errorf("the circle is %v of %+v", img.RGBAAt(1, 1), p.got)
	}
}

// Parts that have no room are one.
func TestTooManySegments(t *testing.T) {
	for _, shape := range []gauge.Shape{gauge.Bar, gauge.Circle, gauge.Arc, gauge.Column} {
		w := gauge.New(gauge.Value(1), gauge.ShapeOpt(shape), gauge.Segments(100), gauge.Length(40), gauge.Diameter(40), red)
		if share, colored := filled(draw(w, 60)); share < .95 || colored < 100 {
			t.Errorf("%v shows %v of %d", shape, share, colored)
		}
	}
}

// A low value has its own color, and a column fills from the bottom.
func TestLowAndColumn(t *testing.T) {
	value, color := state.NewSignal(.5), state.NewSignal(widget.RGBA(0, 1, 0, 1))
	w := gauge.New(gauge.ValueSignal(value), gauge.ShapeOpt(gauge.Column), gauge.Length(100), gauge.Thickness(10), red,
		gauge.ColorSignal(color), gauge.Low(.25, widget.RGBA(1, 1, 0, 1)))
	win := offscreen.NewWindow(primitives.Stack(w))
	defer win.Close()
	win.Resize(120, 120, 1)
	img, _ := win.Draw()
	if w.Size() != geometry.Sz(10, 100) || img.RGBAAt(5, 80).G < 250 || img.RGBAAt(5, 20).B < 250 {
		t.Errorf("%v with %v below %v", w.Size(), img.RGBAAt(5, 80), img.RGBAAt(5, 20))
	}
	value.Set(.25)
	if img, _ = win.Draw(); img.RGBAAt(5, 90).R < 250 || img.RGBAAt(5, 90).G < 250 {
		t.Errorf("a low value is %v", img.RGBAAt(5, 90))
	}
	value.Set(.9)
	color.Set(widget.RGBA(0, 1, 1, 1))
	if img, _ = win.Draw(); img.RGBAAt(5, 50).B < 250 || img.RGBAAt(5, 50).G < 250 {
		t.Errorf("the new color is %v", img.RGBAAt(5, 50))
	}
}

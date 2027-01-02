package app

import (
	"fmt"
	"math"
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// pixelWindow is a window of the platform: points are its pixels without the
// scale of the display, rounded.
type pixelWindow struct {
	mockWindowProvider
	pw, ph int
}

func (w *pixelWindow) PhysicalSize() (int, int) { return w.pw, w.ph }

func (w *pixelWindow) resize(pw, ph int) {
	w.pw, w.ph = pw, ph
	w.width, w.height = int(math.Round(float64(pw)/w.scale)), int(math.Round(float64(ph)/w.scale))
}

func forAllScales(t *testing.T, do func(t *testing.T, zoom, display float64)) {
	for _, zoom := range []float64{1, 1.25, 1.5, 2} {
		for _, display := range []float64{1, 1.5, 2} {
			t.Run(fmt.Sprintf("zoom %v display %v", zoom, display), func(t *testing.T) { do(t, zoom, display) })
		}
	}
}

// The layout fills the window to its last pixel, at any size and after any
// number of resizes, and goes over it by less than a unit.
func TestZoomCoversWindow(t *testing.T) {
	forAllScales(t, func(t *testing.T, zoom, display float64) {
		wp := &pixelWindow{mockWindowProvider: mockWindowProvider{scale: display}}
		wp.resize(1200, 900)
		a := New(WithWindowProvider(wp), WithScale(float32(zoom)))
		root := primitives.Box()
		a.SetRoot(root)
		first := geometry.Size{}
		for pw := 1200; pw < 1230; pw++ {
			wp.resize(pw, pw-300)
			a.Frame()
			scale := float64(a.Window().Context().Scale())
			if scale != zoom*display {
				t.Fatalf("a unit has %v pixels, want %v", scale, zoom*display)
			}
			size := a.Window().WindowSize()
			if pw == 1200 {
				first = size
			}
			if size != root.Bounds().Size() || size != a.Window().Context().WindowSize() {
				t.Fatalf("the window has %v units, the root %v and the context %v", size, root.Bounds().Size(), a.Window().Context().WindowSize())
			}
			for _, side := range [][2]float64{{float64(size.Width), float64(pw)}, {float64(size.Height), float64(pw - 300)}} {
				if over := side[0]*scale - side[1]; over < -.07 || over >= scale || side[0] != math.Trunc(side[0]) {
					t.Fatalf("%v units are %v pixels, for %v of the window", side[0], side[0]*scale, side[1])
				}
			}
		}
		wp.resize(1200, 900)
		a.Frame()
		if a.Window().WindowSize() != first {
			t.Errorf("back at the first size, the window has %v units, not %v", a.Window().WindowSize(), first)
		}
	})
}

// What the pointer does to a point of the window arrives at the widget that is
// drawn there, also at its edges.
func TestZoomHitsWhatItShows(t *testing.T) {
	forAllScales(t, func(t *testing.T, zoom, display float64) {
		wp := &pixelWindow{mockWindowProvider: mockWindowProvider{scale: display}}
		wp.resize(1200, 900)
		es, clicks := &mockEventSource{}, 0
		a := New(WithWindowProvider(wp), WithEventSource(es), WithScale(float32(zoom)))
		b := button.New(button.Text("Go"), button.OnClick(func() { clicks++ }))
		a.SetRoot(primitives.VBox(b).Padding(40))
		a.Frame()
		a.Window().DrawTo(&mockCanvas{}) // gestures ask for the place on the screen
		bounds := b.Bounds()             // the column is at the origin
		// Points of the platform are pixels without the display's scale.
		left, top := float64(bounds.Min.X)*zoom, float64(bounds.Min.Y)*zoom
		right, bottom := float64(bounds.Max.X)*zoom, float64(bounds.Max.Y)*zoom
		for _, p := range []struct {
			x, y float64
			hit  bool
		}{
			{left + .25, top + .25, true}, {right - .25, bottom - .25, true}, {(left + right) / 2, (top + bottom) / 2, true},
			{left - .25, top + 1, false}, {right + .25, top + 1, false}, {left + 1, top - .25, false}, {left + 1, bottom + .25, false},
		} {
			before := clicks
			es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerMove, X: p.x, Y: p.y})
			es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerDown, X: p.x, Y: p.y, Button: gpucontext.ButtonLeft, Buttons: gpucontext.ButtonsLeft})
			es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerUp, X: p.x, Y: p.y, Button: gpucontext.ButtonLeft})
			if hit := clicks > before; hit != p.hit {
				t.Errorf("a click at %v, %v hits: %v; the button is from %v, %v to %v, %v", p.x, p.y, hit, left, top, right, bottom)
			}
		}
	})
}

// eventLog keeps what arrives.
type eventLog struct {
	mockWidget
	events []event.Event
}

func (l *eventLog) Event(_ widget.Context, e event.Event) bool {
	l.events = append(l.events, e)
	return true
}

func TestZoomInput(t *testing.T) {
	forAllScales(t, func(t *testing.T, zoom, display float64) {
		z := float32(zoom)
		wp := &pixelWindow{mockWindowProvider: mockWindowProvider{scale: display}}
		wp.resize(1200, 900)
		es := &mockScrollEventSource{}
		a := New(WithWindowProvider(wp), WithEventSource(es), WithScale(z))
		log := &eventLog{}
		a.SetRoot(log)
		a.Frame()

		at := geometry.Pt(60, 30) // in units
		x, y := 60*zoom, 30*zoom
		positions := func(what string, n int) {
			t.Helper()
			if len(log.events) != n {
				t.Fatalf("%s: %d events, want %d", what, len(log.events), n)
			}
			for _, e := range log.events {
				var got geometry.Point
				switch e := e.(type) {
				case *event.MouseEvent:
					got = e.Position
				case *event.WheelEvent:
					got = e.Position
				}
				if got != at {
					t.Errorf("%s: %T is at %v, want %v", what, e, got, at)
				}
			}
			log.events = nil
		}
		for _, kind := range []gpucontext.PointerType{gpucontext.PointerTypeMouse, gpucontext.PointerTypeTouch, gpucontext.PointerTypePen} {
			es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerDown, PointerType: kind, X: x, Y: y, Button: gpucontext.ButtonLeft, Buttons: gpucontext.ButtonsLeft})
			es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerMove, PointerType: kind, X: x, Y: y, Buttons: gpucontext.ButtonsLeft})
			es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerUp, PointerType: kind, X: x, Y: y, Button: gpucontext.ButtonLeft})
			positions(kind.String(), 3)
		}
		es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerEnter, X: x, Y: y})
		es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerLeave, X: x, Y: y})
		positions("enter and leave", 2)

		// A touchpad moves the content with the fingers, a wheel by lines of it.
		es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerEnter, X: x, Y: y})
		log.events = nil
		for mode, want := range map[gpucontext.ScrollDeltaMode]float32{gpucontext.ScrollDeltaPixel: 12 / z, gpucontext.ScrollDeltaLine: 12} {
			for _, p := range [][2]float64{{x, y}, {0, 0}, {-5, 1e5}} { // the last two fall back to the pointer
				es.onScrollEvent(gpucontext.ScrollEvent{X: p[0], Y: p[1], DeltaY: 12, DeltaMode: mode})
				if d := log.events[0].(*event.WheelEvent).Delta; d != geometry.Pt(0, want) {
					t.Errorf("12 in mode %v scroll by %v, want %v", mode, d, want)
				}
				positions("wheel", 1)
			}
		}
		// The last point of the window is in it, and the next one is not.
		es.onPointer(gpucontext.PointerEvent{Type: gpucontext.PointerLeave})
		log.events = nil
		es.onScrollEvent(gpucontext.ScrollEvent{X: float64(wp.width) - .5, Y: 1, DeltaY: 1})
		if len(log.events) != 1 {
			t.Error("the right edge does not scroll")
		}
		es.onScrollEvent(gpucontext.ScrollEvent{X: float64(wp.width) + .5, Y: 1, DeltaY: 1})
		if len(log.events) != 1 {
			t.Error("it scrolls outside of the window")
		}
	})
}

// The pointer rests while the scale changes: the wheel still turns under it.
func TestZoomWheelAfterChange(t *testing.T) {
	es := &mockEventSource{}
	a := New(WithWindowProvider(&mockWindowProvider{width: 800, height: 600, scale: 1}), WithEventSource(es))
	log := &eventLog{}
	a.SetRoot(log)
	es.onMouseMove(300, 150)
	a.SetScale(1.5)
	es.onScroll(0, 1)
	if e, ok := log.events[len(log.events)-1].(*event.WheelEvent); !ok || e.Position != geometry.Pt(200, 100) || e.Delta.Y != 1 {
		t.Errorf("the wheel sends %+v", log.events)
	}
}

func TestZoomPointerLengths(t *testing.T) {
	w := New(WithScale(2)).Window()
	in := gpucontext.PointerEvent{X: 10, Y: 20, DeltaX: 4, DeltaY: 6, Width: 8, Height: 12, PointerType: gpucontext.PointerTypeTouch, Pressure: .3}
	want := in
	want.X, want.Y, want.DeltaX, want.DeltaY, want.Width, want.Height = 5, 10, 2, 3, 4, 6
	if got := w.unitPointer(in); got != want {
		t.Errorf("a touch is %+v, want %+v", got, want)
	}
	in.PointerType = gpucontext.PointerTypeMouse
	if got := w.unitPointer(in); got.Width != 8 || got.Height != 12 {
		t.Errorf("the contact of a mouse is %v × %v", got.Width, got.Height)
	}
}

// The candidate window of the input method is where the caret is drawn, also
// after the scale has changed.
func TestZoomCaret(t *testing.T) {
	es, pp := &imeEventSource{}, &imePlatform{}
	a := New(WithEventSource(es), WithPlatformProvider(pp), WithScale(1.5))
	tf := textfield.New()
	a.SetRoot(primitives.VBox(tf).Padding(20))
	a.Frame()
	a.Window().Context().RequestFocus(tf)
	a.Window().DrawTo(&mockCanvas{})
	for _, zoom := range []float64{1.5, 2} {
		a.SetScale(float32(zoom))
		a.Frame()
		in, _ := tf.IMEInput()
		if !in.HasCursorArea || in.CursorArea.X <= 0 {
			t.Fatalf("the caret is at %+v", in.CursorArea)
		}
		want := fmt.Sprintf("area %g,%g", in.CursorArea.X*zoom, in.CursorArea.Y*zoom)
		if calls := pp.take(); len(calls) == 0 || calls[len(calls)-1] != want {
			t.Errorf("at %v the platform hears %q, want %q at the end", zoom, calls, want)
		}
	}
}

func TestSystemTextSize(t *testing.T) {
	wp := &mockWindowProvider{width: 900, height: 600, scale: 2}
	pp := &mockPlatformProvider{fontScale: 1.5}
	a := New(WithWindowProvider(wp), WithPlatformProvider(pp), WithScale(1.25))
	a.SetRoot(primitives.Box())
	check := func(a *App, zoom, scale float32) {
		t.Helper()
		a.Frame()
		want := geometry.Sz(float32(math.Ceil(900/float64(zoom)-.01)), float32(math.Ceil(600/float64(zoom)-.01)))
		if w := a.Window(); a.Zoom() != zoom || a.Scale() != scale || w.Context().Scale() != 2*zoom || w.WindowSize() != want {
			t.Errorf("zoom %v, scale %v, %v pixels, %v units; want %v, %v, %v and %v",
				a.Zoom(), a.Scale(), w.Context().Scale(), w.WindowSize(), zoom, scale, 2*zoom, want)
		}
	}
	check(a, 1.875, 1.25)
	pp.fontScale = 2 // the person changes it
	check(a, 2.5, 1.25)
	pp.fontScale = 0 // a system that does not know
	check(a, 1.25, 1.25)

	pp.fontScale = 2
	ignores := New(WithWindowProvider(wp), WithPlatformProvider(pp), WithSystemTextSize(false), WithScale(1.5))
	ignores.SetRoot(primitives.Box())
	check(ignores, 1.5, 1.5)
}

func TestSetScale(t *testing.T) {
	wp := &mockWindowProvider{width: 900, height: 600, scale: 1}
	a := New(WithWindowProvider(wp))
	child := primitives.NewRepaintBoundary(primitives.Box())
	root := primitives.VBox(child)
	a.SetRoot(root)
	a.Frame()
	a.Window().ClearAfterPaint()
	child.ClearBoundaryDirty()
	redraws := wp.redrawCount.Load()
	a.SetScale(1) // as it is
	if wp.redrawCount.Load() != redraws || a.Window().NeedsRedraw() {
		t.Error("the same scale draws again")
	}
	a.SetScale(1.5)
	if wp.redrawCount.Load() == redraws || !a.Window().NeedsRedraw() || !a.Window().NeedsLayout() || !child.IsBoundaryDirty() {
		t.Error("a new scale does not lay out and draw everything again")
	}
	if got := a.Window().WindowSize(); got != geometry.Sz(600, 400) {
		t.Errorf("900 × 600 points at 1.5 are %v units", got)
	}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for in, want := range map[float32]float32{.1: .5, 9: 4, 2: 2, 0: 1, -2: 1, inf: 1} {
		a.SetScale(in)
		if a.Scale() != want || a.Zoom() != want {
			t.Errorf("SetScale(%v) sets %v", in, a.Scale())
		}
	}
	a.SetScale(nan)
	if a.Scale() != 1 || New(WithScale(nan)).Scale() != 1 || New().Scale() != 1 || New(WithScale(100)).Scale() != 4 {
		t.Error("no number is not 1, or a large one is not kept in range")
	}
}

// A window without a provider is told its size, in points as well.
func TestZoomHeadless(t *testing.T) {
	es := &mockEventSource{}
	a := New(WithEventSource(es), WithScale(2))
	a.SetRoot(primitives.Box())
	if got := a.Window().WindowSize(); got != geometry.Sz(400, 300) {
		t.Errorf("the default window has %v units", got)
	}
	es.onResize(1000, 501)
	a.Frame()
	if got := a.Window().WindowSize(); got != geometry.Sz(500, 251) {
		t.Errorf("1000 × 501 points are %v units", got)
	}
	a.SetScale(1)
	if got := a.Window().WindowSize(); got != geometry.Sz(1000, 501) {
		t.Errorf("at 1 they are %v units", got)
	}
}

// A provider that does not have its window yet knows no pixels.
func TestZoomIgnoresPixelsOfAnotherMoment(t *testing.T) {
	wp := &pixelWindow{mockWindowProvider: mockWindowProvider{width: 800, height: 600, scale: 2}, pw: 800, ph: 600}
	if got := New(WithWindowProvider(wp)).Window().WindowSize(); got != geometry.Sz(800, 600) {
		t.Errorf("the window has %v units", got)
	}
}

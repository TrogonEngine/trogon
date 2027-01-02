package app

import (
	"math"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/units"
)

// The interface is laid out in units. A unit is as many pixels as the scale
// of the display times the zoom:
//
//	pixels of a unit = display scale × zoom
//	zoom             = the program's scale × the system's text size
//
// The platform speaks of points instead, which know nothing of the zoom. All
// that crosses between the two is converted here: sizes, positions of the
// pointer and the wheel, and the place of the caret.

const (
	minScale, maxScale = .5, 4 // of the program, and of the zoom as a whole
	minText, maxText   = .5, 3 // of the system
)

// WithScale sets how large the interface is at first. See [App.SetScale].
func WithScale(scale float32) Option {
	return func(c *appConfig) {
		c.scale = scale
	}
}

// WithSystemTextSize sets whether the interface grows and shrinks with the
// text size that the person has chosen in the system's settings. It does by
// default, if the App has a platform provider to ask for it.
func WithSystemTextSize(follow bool) Option {
	return func(c *appConfig) {
		c.ignoreTextSize = !follow
	}
}

// Scale returns the scale that the program has set. It is 1 at first.
func (a *App) Scale() float32 {
	return a.window.scale
}

// SetScale makes the whole interface larger or smaller, such as from an
// options menu: texts, controls and the space between them. 1 is the normal
// size, 1.5 is half as large again. It comes on top of the scale of the
// display and of the text size of the system. The layout then has a smaller or
// larger window to fill, like a page in a browser that is zoomed.
//
// The scale is kept between 0.5 and 4. One that is not a positive number is 1.
// Call it from the goroutine of the user interface. The next frame shows it.
func (a *App) SetScale(scale float32) {
	w := a.window
	if scale = limit(scale, minScale, maxScale); scale == w.scale {
		return
	}
	w.scale = scale
	w.updateScale()
	w.updateWindowSize()
	w.requestRedraw()
}

// Zoom returns the [App.Scale] times the text size of the system: how many
// points of the platform's window a unit of the layout has.
//
// Programs need it only where they take positions from the platform and not
// from the App: divide them by the zoom before they go to [App.HandleEvent] or
// are compared with the bounds of a widget.
func (a *App) Zoom() float32 {
	return a.window.zoomFactor()
}

// limit returns f between low and high, and 1 for what is not a positive number.
func limit(f, low, high float32) float32 { //nolint:unparam // the limits belong together
	if !(f > 0) || math.IsInf(float64(f), 0) {
		return 1
	}
	return min(max(f, low), high)
}

// zoomFactor returns the zoom, also of a Window that nothing has set up.
func (w *Window) zoomFactor() float32 {
	if w.zoom == 0 {
		return 1
	}
	return w.zoom
}

// readZoom asks the system for its text size, which may change at any time.
func (w *Window) readZoom() float32 {
	zoom := limit(w.scale, minScale, maxScale)
	if w.pp != nil && !w.ignoreTextSize {
		zoom *= limit(w.pp.FontScale(), minText, maxText)
	}
	return limit(zoom, minScale, maxScale)
}

// displayScale returns the pixels of a point.
func (w *Window) displayScale() float64 {
	if w.wp != nil {
		if scale := w.wp.ScaleFactor(); scale > 0 {
			return scale
		}
	}
	return defaultScale
}

// updateScale brings the scale up to date with the display, the system and
// the program. What was recorded at another scale is recorded again.
func (w *Window) updateScale() {
	w.zoom = w.readZoom()
	scale := w.displayScale() * float64(w.zoom)
	if float32(scale) == w.ctx.Scale() {
		return
	}
	w.HandleScaleChange(scale)
}

// updateWindowSize brings the size in units up to date with the window.
func (w *Window) updateWindowSize() {
	var size geometry.Size
	switch {
	case w.wp != nil:
		size = w.unitsOfWindow()
	case w.points != [2]int{}:
		size = w.unitsOf(w.points[0], w.points[1])
	case w.windowSize.Width == 0 && w.windowSize.Height == 0:
		w.points = [2]int{defaultWidth, defaultHeight}
		size = w.unitsOf(defaultWidth, defaultHeight)
	default:
		return
	}
	if size != w.windowSize {
		w.windowSize = size
		w.needsLayout = true
	}
}

// unitsOfWindow returns the size of the provider's window in units. Units are
// whole, and the last one is cut where they do not fit: nothing of the window
// stays uncovered.
func (w *Window) unitsOfWindow() geometry.Size {
	width, height := w.wp.Size()
	display := w.displayScale()
	pixels := [2]float64{float64(width) * display, float64(height) * display}
	// Points are whole as well. A provider that knows the pixels knows better,
	// unless it speaks of another moment, or of a window that is yet to open.
	if p, ok := w.wp.(interface{ PhysicalSize() (int, int) }); ok {
		pw, ph := p.PhysicalSize()
		if exact := [2]float64{float64(pw), float64(ph)}; math.Abs(exact[0]-pixels[0]) <= display && math.Abs(exact[1]-pixels[1]) <= display {
			pixels = exact
		}
	}
	scale := display * float64(w.zoomFactor())
	return geometry.Sz(float32(units.Cover(pixels[0], scale)), float32(units.Cover(pixels[1], scale)))
}

// unitsOf returns a size in points as units.
func (w *Window) unitsOf(width, height int) geometry.Size {
	display := w.displayScale()
	scale := display * float64(w.zoomFactor())
	return geometry.Sz(float32(units.Cover(float64(width)*display, scale)), float32(units.Cover(float64(height)*display, scale)))
}

// unitPoint returns a position of the platform in units.
func (w *Window) unitPoint(x, y float64) geometry.Point {
	zoom := float64(w.zoomFactor())
	return geometry.Pt(float32(x/zoom), float32(y/zoom))
}

// unitPointer returns a pointer event with everything that is a length in units.
func (w *Window) unitPointer(ev gpucontext.PointerEvent) gpucontext.PointerEvent {
	zoom := w.zoomFactor()
	ev.X /= float64(zoom)
	ev.Y /= float64(zoom)
	ev.DeltaX /= float64(zoom)
	ev.DeltaY /= float64(zoom)
	if ev.PointerType != gpucontext.PointerTypeMouse { // a mouse has no contact to measure
		ev.Width /= zoom
		ev.Height /= zoom
	}
	return ev
}

// unitScroll returns how far a scroll event goes in units. Lines and pages are
// as many as before: they grow with the interface.
func (w *Window) unitScroll(ev gpucontext.ScrollEvent) geometry.Point {
	if ev.DeltaMode == gpucontext.ScrollDeltaPixel {
		return w.unitPoint(ev.DeltaX, ev.DeltaY)
	}
	return geometry.Pt(float32(ev.DeltaX), float32(ev.DeltaY))
}

// pointArea returns a place in the layout as the platform's points.
func (w *Window) pointArea(a gpucontext.IMECursorArea) gpucontext.IMECursorArea {
	zoom := float64(w.zoomFactor())
	return gpucontext.IMECursorArea{X: a.X * zoom, Y: a.Y * zoom, Width: a.Width * zoom, Height: a.Height * zoom}
}

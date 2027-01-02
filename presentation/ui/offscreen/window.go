package offscreen

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"sync/atomic"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Window is a window that draws into an image, for programs that show
// widgets inside something of their own, such as a game or an editor. It
// works like any other window: give it input with its HandleEvent, in the
// widgets' points, and call [Window.Draw] for every frame.
//
// SetScale makes the widgets larger in the same picture, as in any window, so
// that a program can show how its interface looks at another scale. Positions
// for HandleEvent are then divided by Zoom. The text size of the system has no
// say unless [app.WithSystemTextSize] turns it on: the scale given to
// [Window.Resize] mostly comes from a window that has it already.
//
// All methods but RequestRedraw belong to one goroutine.
type Window struct {
	*app.App

	// Background is behind the widgets. The default is transparent.
	Background widget.Color

	// Direct draws repaint boundaries, such as the root widget, straight
	// into the picture, instead of recording their widgets in a scene and
	// painting that as a window on a GPU does. A frame that changes costs
	// about a third then, but text is not kerned: it is spaced by the hinted
	// advances of its letters, as by a [Renderer].
	Direct bool

	width, height int // in points
	scale         float64
	dirty         atomic.Bool
	img           *image.RGBA
	dc            *gg.Context     // draws at the size of img
	frames        *render.Frames  // what img shows, or nil
	damage        image.Rectangle // of img, by the last Draw
}

// NewWindow makes a window of 800 × 600 points.
func NewWindow(root widget.Widget, options ...app.Option) *Window {
	w := &Window{width: 800, height: 600, scale: 1}
	w.App = app.New(append([]app.Option{app.WithWindowProvider(w), app.WithSystemTextSize(false)}, options...)...)
	w.SetRoot(root)
	w.dirty.Store(true)
	return w
}

// Resize sets the size in points, and how many pixels a point has.
func (w *Window) Resize(width, height int, scale float64) {
	width, height = max(1, width), max(1, height)
	if scale <= 0 {
		scale = 1
	}
	if width != w.width || height != w.height || scale != w.scale {
		w.release()
		w.width, w.height, w.scale = width, height, scale
		w.dirty.Store(true)
	}
}

// Size returns the size in points.
func (w *Window) Size() (width, height int) { return w.width, w.height }

// ScaleFactor returns the pixels of a point.
func (w *Window) ScaleFactor() float64 { return w.scale }

// RequestRedraw makes the next [Window.Draw] draw a frame. Widgets do it
// when they change. It may be called from any goroutine.
func (w *Window) RequestRedraw() { w.dirty.Store(true) }

// Changed reports whether [Window.Draw] has something to draw.
func (w *Window) Changed() bool { return w.img == nil || w.dirty.Load() }

// Draw returns the picture of the window, and whether it has changed since
// the last call. The next call that changes it draws into the same image;
// [Window.Damage] tells where.
func (w *Window) Draw() (img *image.RGBA, changed bool) {
	w.damage = image.Rectangle{}
	if !w.Changed() {
		return w.img, false
	}
	w.dirty.Store(false)
	w.Frame()
	w.Window().ClearAnimationFrame() // what is animated asks for the next one
	size := image.Pt(int(math.Round(float64(w.width)*w.scale)), int(math.Round(float64(w.height)*w.scale)))
	fresh := w.img == nil || w.img.Rect.Max != size
	if fresh {
		w.img = image.NewRGBA(image.Rectangle{Max: size})
	}
	units, scale := w.Window().WindowSize(), w.scale*float64(w.Zoom())
	width, height := int(units.Width), int(units.Height)
	w.prepare(width, height, size, scale)
	canvas := render.NewCanvas(w.dc, width, height)
	var parts []image.Rectangle
	whole := true
	if w.dc.GPURenderContext() != nil || w.Direct || fresh {
		w.frames = nil
	}
	if w.dc.GPURenderContext() == nil && !w.Direct {
		if w.frames == nil {
			w.frames = render.NewFrames()
		}
		canvas.BeginFrame(w.frames, w.Background)
		w.Window().DrawTo(canvas)
		parts, whole = canvas.EndFrame()
	} else {
		canvas.SetDrawBoundariesDirectly(w.Direct && w.dc.GPURenderContext() == nil)
		canvas.Clear(w.Background)
		w.Window().DrawTo(canvas)
	}
	_ = w.dc.FlushGPU() // without a GPU there is nothing to wait for
	src := w.dc.ResizeTarget().ImageView()
	switch {
	case !whole:
		for _, at := range parts {
			at = at.Intersect(w.img.Rect)
			w.damage = w.damage.Union(copyChanged(w.img.SubImage(at).(*image.RGBA), src.SubImage(at).(*image.RGBA)))
		}
	case fresh || !w.img.Rect.In(src.Rect):
		draw.Draw(w.img, w.img.Rect, src, image.Point{}, draw.Src)
		w.damage = w.img.Rect
	default:
		w.damage = copyChanged(w.img, src)
	}
	return w.img, true
}

// prepare makes the context for units of width by height that cover size
// pixels, or keeps the one it has if that fits.
func (w *Window) prepare(width, height int, size image.Point, scale float64) {
	// A context drops the last pixel if the units end inside of it.
	if int(float64(width)*scale) < size.X {
		width++
	}
	if int(float64(height)*scale) < size.Y {
		height++
	}
	if w.dc != nil && (w.dc.Width() != width || w.dc.Height() != height || w.dc.DeviceScale() != scale) {
		w.release()
	}
	if w.dc == nil {
		w.dc = gg.NewContext(width, height, gg.WithDeviceScale(scale))
	}
}

// Damage returns the part of the picture that the last [Window.Draw]
// changed, to copy or upload only that. It is empty if that Draw did not
// draw, or drew the same picture again.
func (w *Window) Damage() image.Rectangle { return w.damage }

// copyChanged copies the pixels of src that differ into dst, which src
// covers, and returns the rectangle around them. A frame mostly changes a
// little, and comparing costs less than copying everything again.
func copyChanged(dst, src *image.RGBA) (changed image.Rectangle) {
	width := dst.Rect.Dx() * 4
	for y := range dst.Rect.Dy() {
		d := dst.Pix[y*dst.Stride:][:width]
		s := src.Pix[y*src.Stride:][:width]
		if bytes.Equal(d, s) {
			continue
		}
		first, last := firstDifference(d, s), lastDifference(d, s)
		copy(d[first:last], s[first:last])
		changed = changed.Union(image.Rect(first/4, y, (last+3)/4, y+1).Add(dst.Rect.Min))
	}
	return changed
}

// differenceChunk is how many bytes are compared at once to find where two
// rows begin and end to differ.
const differenceChunk = 64

// firstDifference returns the index of the first byte that differs in two
// rows of the same length, which do differ.
func firstDifference(a, b []byte) int {
	i := 0
	for i+differenceChunk <= len(a) && bytes.Equal(a[i:i+differenceChunk], b[i:i+differenceChunk]) {
		i += differenceChunk
	}
	for a[i] == b[i] {
		i++
	}
	return i
}

// lastDifference returns the index after the last byte that differs.
func lastDifference(a, b []byte) int {
	i := len(a)
	for i-differenceChunk >= 0 && bytes.Equal(a[i-differenceChunk:i], b[i-differenceChunk:i]) {
		i -= differenceChunk
	}
	for a[i-1] == b[i-1] {
		i--
	}
	return i
}

// Close ends the window's animations and timers.
func (w *Window) Close() {
	w.Window().Close()
	w.release()
}

func (w *Window) release() {
	if w.dc != nil {
		_ = w.dc.Close()
		w.dc, w.frames = nil, nil
	}
}

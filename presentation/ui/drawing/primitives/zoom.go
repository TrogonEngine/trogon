package primitives

import (
	"image"
	"math"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Zoom is how a [ZoomWidget] shows its child.
type Zoom struct {
	Scale   float32 // 1 is the child's own size
	Opacity float32 // from 0 to 1
}

// valid replaces what makes no sense.
func (z Zoom) valid() Zoom {
	if !(z.Scale > 0) || math.IsInf(float64(z.Scale), 0) {
		z.Scale = 1
	}
	if !(z.Opacity >= 0) {
		z.Opacity = 1
	}
	z.Opacity = min(z.Opacity, 1)
	return z
}

// ZoomWidget makes its child larger, smaller or fainter, with everything in
// it. The layout has the size that shows. Text and lines stay sharp, as the
// child is painted at that size. It becomes a picture first, so use it for
// small things such as the parts of a HUD, and not for whole windows.
type ZoomWidget struct {
	wrapper
	zoom   Zoom
	signal state.ReadonlySignal[Zoom]
}

// Zoomed puts a widget into a [ZoomWidget]. The child must not be nil.
//
//	primitives.Zoomed(minimap).Set(primitives.Zoom{Scale: 1.5, Opacity: 0.8})
func Zoomed(child widget.Widget) *ZoomWidget {
	w := &ZoomWidget{zoom: Zoom{1, 1}}
	w.wrap(w, child)
	return w
}

// Set changes how the child shows.
func (w *ZoomWidget) Set(z Zoom) *ZoomWidget {
	z = z.valid()
	relayout(w, &w.zoom.Scale, z.Scale)
	repaint(w, &w.zoom.Opacity, z.Opacity)
	return w
}

// Signal makes [ZoomWidget.Set] follow a signal.
func (w *ZoomWidget) Signal(zoom state.ReadonlySignal[Zoom]) *ZoomWidget {
	w.signal = zoom
	return w.Set(zoom.Get())
}

// Zoom returns how the child shows.
func (w *ZoomWidget) Zoom() Zoom { return w.zoom }

// Mount follows the signal.
func (w *ZoomWidget) Mount(ctx widget.Context) {
	if w.signal != nil {
		followSignal(w, ctx, w.signal, func(z Zoom) { w.Set(z) })
	}
}

// Unmount ends that, through the widget's bindings.
func (w *ZoomWidget) Unmount() {}

// Layout gives the child the space as large as it seems to it.
func (w *ZoomWidget) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	k := w.zoom.Scale
	size := widget.LayoutChild(w.child, ctx, geometry.Constraints{
		MinWidth: c.MinWidth / k, MaxWidth: c.MaxWidth / k, MinHeight: c.MinHeight / k, MaxHeight: c.MaxHeight / k,
	})
	setBounds(w.child, geometry.FromPointSize(geometry.Point{}, size))
	size = c.Constrain(geometry.Sz(size.Width*k, size.Height*k))
	w.SetBounds(geometry.FromPointSize(w.Position(), size))
	return size
}

// zoomMargin is the space around the child for what it paints outside, such
// as a shadow.
const zoomMargin = 32

// Draw draws the child.
func (w *ZoomWidget) Draw(ctx widget.Context, canvas widget.Canvas) {
	out, ok := canvas.(widget.ScaledImageDrawer)
	if w.zoom == (Zoom{1, 1}) || !ok {
		w.wrapper.Draw(ctx, canvas)
		return
	}
	size := geometry.Size{}
	if b, ok := w.child.(interface{ Bounds() geometry.Rect }); ok {
		size = b.Bounds().Size()
	}
	if !w.IsVisible() || size.IsEmpty() || w.zoom.Opacity == 0 {
		return
	}
	over := widget.PaintOverflow(w.child)
	margin := geometry.Pt(zoomMargin+over.Left, zoomMargin+over.Top)
	width := int(math.Ceil(float64(size.Width + 2*zoomMargin + over.Horizontal())))
	height := int(math.Ceil(float64(size.Height + 2*zoomMargin + over.Vertical())))
	scale := out.DeviceScale() * w.zoom.Scale

	dc := gg.NewContext(width, height, gg.WithDeviceScale(float64(scale)))
	defer func() { _ = dc.Close() }()
	inner := render.NewCanvas(dc, width, height)
	inner.Clear(widget.ColorTransparent)
	inner.SetScreenOriginBase(canvas.TransformOffset().Add(canvas.ScreenOriginBase()).Add(w.Bounds().Min).Sub(margin))
	defer widget.UseTextFonts(ctx, inner)()
	inner.PushTransform(margin)
	widget.StampScreenOrigin(w.child, inner)
	widget.DrawChild(w.child, ctx, inner)
	inner.PopTransform()
	_ = dc.FlushGPU() // without a GPU there is nothing to wait for

	picture := render.ToRGBA(dc.Image())
	fade(picture, w.zoom.Opacity)
	out.DrawScaledImage(picture, w.Bounds().Min.Sub(margin.Scale(w.zoom.Scale)), out.DeviceScale())
}

// fade makes a picture fainter. Its alpha is premultiplied.
func fade(img *image.RGBA, opacity float32) {
	if opacity >= 1 {
		return
	}
	k := uint32(opacity*256 + .5)
	for i, v := range img.Pix {
		img.Pix[i] = uint8(uint32(v) * k >> 8) //nolint:gosec // k is at most 256
	}
}

// Event passes the event to the child, with positions as the child has them.
func (w *ZoomWidget) Event(ctx widget.Context, ev event.Event) bool {
	if !w.IsVisible() || !w.IsEnabled() {
		return false
	}
	local := func(at geometry.Point) geometry.Point { return at.Sub(w.Bounds().Min).Scale(1 / w.zoom.Scale) }
	switch e := ev.(type) {
	case *event.MouseEvent:
		own := *e
		own.Position = local(e.Position)
		return w.hit(own.Position) && w.child.Event(ctx, &own)
	case *event.WheelEvent:
		own := *e
		own.Position = local(e.Position)
		return w.hit(own.Position) && w.child.Event(ctx, &own)
	}
	return w.child.Event(ctx, ev)
}

var _ widget.Lifecycle = (*ZoomWidget)(nil)

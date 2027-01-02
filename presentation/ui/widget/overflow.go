package widget

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// PaintOverflower is an optional interface for widgets that paint outside
// their bounds, such as a text with a glow. What they paint there is neither
// cut off, unless a container clips on purpose, nor left behind when it
// changes.
type PaintOverflower interface {
	// PaintOverflow returns how far the widget paints beyond each edge of its
	// bounds, now or the last time that it was drawn.
	PaintOverflow() geometry.Insets
}

// PaintOverflow returns how far w, and what is in it, may paint outside the
// bounds of w, in whole points. Nothing leaves a container that shows a part
// of its content, such as a scroll view.
func PaintOverflow(w Widget) geometry.Insets {
	var all geometry.Insets
	addPaintOverflow(w, &all)
	up := func(v float32) float32 { return float32(math.Ceil(float64(v))) }
	return geometry.Insets{Top: up(all.Top), Right: up(all.Right), Bottom: up(all.Bottom), Left: up(all.Left)}
}

func addPaintOverflow(w Widget, all *geometry.Insets) {
	if v, ok := w.(interface{ IsVisible() bool }); w == nil || ok && !v.IsVisible() {
		return
	}
	if p, ok := w.(PaintOverflower); ok {
		*all = all.Max(p.PaintOverflow())
	}
	if v, ok := w.(interface{ IsViewportClip() bool }); ok && v.IsViewportClip() {
		return
	}
	// Where a child stands does not matter: this takes it for one that touches
	// every edge.
	for _, child := range w.Children() {
		addPaintOverflow(child, all)
	}
}

// SceneOverflow returns how far the recorded scene of a repaint boundary
// reaches beyond each edge of its bounds, in whole points. The scene starts at
// the top left corner of that larger place.
func (w *WidgetBase) SceneOverflow() geometry.Insets {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.sceneOverflow
}

// PaintOverflowAt is like [PaintOverflow], rounded up further to points that
// are whole pixels of a display with that scale. A picture that begins this far
// outside of a widget is on the same pixels whatever the overflow is.
func PaintOverflowAt(w Widget, scale float32) geometry.Insets {
	o := PaintOverflow(w)
	if o.IsZero() {
		return o
	}
	step := pixelStep(scale)
	up := func(v float32) float32 { return float32(math.Ceil(float64(v/step))) * step }
	return geometry.Insets{Top: up(o.Top), Right: up(o.Right), Bottom: up(o.Bottom), Left: up(o.Left)}
}

// pixelStep returns the lowest number of points that is a whole number of
// pixels, or closest to one. 20 are enough for scales in steps of 5 %.
func pixelStep(scale float32) float32 {
	step, off := 1, 1.0
	for n := 1; n <= 20 && off > .001; n++ {
		pixels := float64(n) * float64(scale)
		if d := math.Abs(pixels - math.Round(pixels)); d < off {
			step, off = n, d
		}
	}
	return float32(step)
}

// UpdateSceneOverflow sets [WidgetBase.SceneOverflow] of a boundary to what it
// paints outside its bounds now, on a display with that scale, and returns it.
// Whoever records the scene calls it before. The outermost widget has none: it
// fills the window.
func UpdateSceneOverflow(boundary Widget, scale float32) geometry.Insets {
	b, ok := boundary.(interface {
		Parent() Widget
		setSceneOverflow(geometry.Insets)
	})
	if !ok {
		return geometry.Insets{}
	}
	var o geometry.Insets
	if b.Parent() != nil {
		o = PaintOverflowAt(boundary, scale)
	}
	b.setSceneOverflow(o)
	return o
}

func (w *WidgetBase) setSceneOverflow(o geometry.Insets) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sceneOverflow = o
}

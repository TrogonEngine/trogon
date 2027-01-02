package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Glass makes a pane of glass of the box. A window cannot show what is behind
// it, so the box has its [BoxWidget.Background] instead, until a program that
// has the picture behind the window says [ComposeGlass] and draws the [Panes]
// itself. nil ends it.
func (b *BoxWidget) Glass(m *glass.Material) *BoxWidget {
	b.glass = m
	b.SetNeedsRedraw(true)
	return b
}

type composeGlassKey struct{}

// ComposeGlass says that the program draws the glass of a window. Use
// app.WithComposedGlass for one that has an app.
func ComposeGlass(ctx *widget.ContextImpl) { ctx.SetValue(composeGlassKey{}, true) }

func composesGlass(ctx widget.Context) bool {
	p, ok := ctx.(widget.ValueProvider)
	return ok && p.Value(composeGlassKey{}) != nil
}

// Panes returns the glass in a tree of widgets, where it was last drawn, from
// the back to the front. Lengths are in pixels, of which a point has scale.
// Draw them before the picture of the widgets, for example with [glass.Draw].
func Panes(root widget.Widget, scale float32) []glass.Pane {
	f := paneFinder{scale: scale}
	f.find(root, paneView{zoom: 1, opacity: 1})
	return f.panes
}

type paneFinder struct {
	scale float32
	panes []glass.Pane
}

// paneView is how a widget shows what is in it. Inside a [ZoomWidget] places
// are those before the zoom.
type paneView struct {
	zoom, opacity float32
	from, to      geometry.Point
	clip          geometry.Rect // in pixels, or empty
	clipped       bool
}

func (f *paneFinder) rect(v paneView, r geometry.Rect) geometry.Rect {
	k := v.zoom
	at := v.to.Add(r.Min.Sub(v.from).Scale(k)).Scale(f.scale)
	return geometry.NewRect(at.X, at.Y, r.Width()*k*f.scale, r.Height()*k*f.scale)
}

func (f *paneFinder) find(w widget.Widget, v paneView) {
	if s, ok := w.(interface{ IsVisible() bool }); w == nil || ok && !s.IsVisible() {
		return
	}
	var bounds geometry.Rect
	if s, ok := w.(interface{ ScreenBounds() geometry.Rect }); ok {
		bounds = s.ScreenBounds()
	}
	if b, ok := w.(interface{ glassPane() *BoxWidget }); ok {
		if box := b.glassPane(); box.glass != nil && !bounds.IsEmpty() {
			c := box.style.Background
			f.panes = append(f.panes, glass.Pane{
				Material: *box.glass, Bounds: f.rect(v, bounds), Radius: box.style.Radius * v.zoom * f.scale, Clip: v.clip,
				Scale: f.scale * v.zoom, Opacity: v.opacity,
				Plate: glass.RGBA(c.R, c.G, c.B, c.A),
			})
		}
	}
	if z, ok := w.(*ZoomWidget); ok {
		v.to = v.to.Add(bounds.Min.Sub(v.from).Scale(v.zoom))
		v.from = bounds.Min
		v.zoom *= z.zoom.Scale
		v.opacity *= z.zoom.Opacity
	}
	if s, ok := w.(interface{ IsViewportClip() bool }); ok && s.IsViewportClip() {
		clip := f.rect(v, bounds)
		if v.clipped {
			clip = clip.Intersection(v.clip)
		}
		if clip.IsEmpty() {
			return
		}
		v.clip, v.clipped = clip, true
	}
	for _, child := range w.Children() {
		f.find(child, v)
	}
}

func (b *BoxWidget) glassPane() *BoxWidget { return b }

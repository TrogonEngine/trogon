package app

import (
	"image"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/compositor"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// glowing paints a red square of 20 points and a margin around it.
type glowing struct {
	widget.WidgetBase
	glow, painted float32
	draws         int
}

func newGlowing(glow float32) *glowing {
	g := &glowing{glow: glow}
	g.SetVisible(true)
	g.SetEnabled(true)
	return g
}

func (g *glowing) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	size := c.Constrain(geometry.Sz(20, 20))
	g.SetBounds(geometry.FromPointSize(g.Position(), size))
	return size
}

func (g *glowing) Draw(_ widget.Context, canvas widget.Canvas) {
	g.draws++
	g.painted = g.glow
	canvas.DrawRect(g.Bounds().Expand(g.glow), widget.ColorRed)
}

func (g *glowing) PaintOverflow() geometry.Insets {
	return geometry.UniformInsets(max(g.glow, g.painted))
}
func (g *glowing) Event(widget.Context, event.Event) bool { return false }
func (g *glowing) Children() []widget.Widget              { return nil }

func red(dc *gg.Context) image.Rectangle {
	var r image.Rectangle
	img := dc.Image()
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if cr, cg, _, _ := img.At(x, y).RGBA(); cr > 0xc000 && cg < 0x4000 {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

func place(x, y float32, w widget.Widget) *primitives.BoxWidget {
	return primitives.Stack(primitives.Sized(w, primitives.Fixed(20), primitives.Fixed(20)).Offset(x, y))
}

// When only what changed is painted again, what a widget painted outside its
// bounds is cleaned up too.
func TestOverflow_DirtyRegions(t *testing.T) {
	g := newGlowing(15)
	a := New(WithRenderMode(RenderModeFrameworkManaged))
	w := a.Window()
	w.SetRoot(place(40, 40, g))
	w.HandleResize(100, 100)
	w.Frame()
	dc := gg.NewContext(100, 100)
	defer dc.Close()
	canvas := render.NewCanvas(dc, 100, 100)
	for i, glow := range []float32{15, 5, 12, 0} {
		g.glow = glow
		g.SetNeedsRedraw(true)
		w.DrawTo(canvas)
		s := int(glow)
		if got, want := red(dc), image.Rect(40-s, 40-s, 60+s, 60+s); got != want {
			t.Errorf("frame %d: red is %v, want %v", i, got, want)
		}
	}
}

// The layer of a boundary has room for what its content paints outside, and
// children of the boundary stay where they are.
func TestOverflow_Layers(t *testing.T) {
	g := newGlowing(14.2)
	inner := place(0, 0, g)
	inner.SetRepaintBoundary(true)
	root := place(40, 30, inner)
	root.SetRepaintBoundary(true)
	ctx := widget.NewContext()
	widget.LayoutChild(root, ctx, geometry.Tight(geometry.Sz(100, 100)))

	compose := func() (*compositor.PictureLayerImpl, image.Rectangle) {
		PaintBoundaryLayersWithContext(root, nil, ctx)
		tree := BuildLayerTree(root)
		dc := gg.NewContext(100, 100)
		defer dc.Close()
		render.NewCanvas(dc, 100, 100).ReplayScene(compositor.New().Compose(tree))
		layer := collectLayerIndex(tree)[inner.BoundaryCacheKey()].pic
		return layer, red(dc)
	}
	layer, got := compose()
	if want := image.Rect(26, 16, 74, 64); got != want {
		t.Errorf("red is %v, want %v", got, want)
	}
	if w, h := layer.Size(); w != 50 || h != 50 || layer.ScreenOrigin() != geometry.Pt(25, 15) {
		t.Errorf("the layer has %d × %d points at %v, want 50 × 50 at 25, 15", w, h, layer.ScreenOrigin())
	}
	if g.ScreenOrigin() != geometry.Pt(40, 30) {
		t.Errorf("the widget takes itself to be at %v, want 40, 30", g.ScreenOrigin())
	}
	g.glow, g.painted = 0, 0
	g.SetNeedsRedraw(true)
	layer, got = compose()
	if w, _ := layer.Size(); w != 20 || got != image.Rect(40, 30, 60, 50) {
		t.Errorf("without a glow the layer is %d wide and red is %v", w, got)
	}
}

// Only the glow of a boundary is in view: it is recorded all the same.
func TestOverflow_VisibleByItsGlow(t *testing.T) {
	g := newGlowing(10)
	g.SetRepaintBoundary(true)
	g.SetBounds(geometry.NewRect(0, 0, 20, 20))
	g.SetScreenOrigin(geometry.Pt(0, 105))
	g.SetCompositorClip(geometry.NewRect(0, 0, 100, 100))
	PaintBoundaryLayersWithContext(g, nil, widget.NewContext())
	if g.draws != 1 {
		t.Error("the glow is in view, but was not painted")
	}
	g.InvalidateScene()
	g.SetScreenOrigin(geometry.Pt(0, 111))
	PaintBoundaryLayersWithContext(g, nil, widget.NewContext())
	if g.draws != 1 {
		t.Error("it was painted out of view")
	}
}

// A boundary that moves takes everything in it along without drawing it again,
// and the clip around it holds for the boundaries in it too.
func TestNestedBoundaries_Move(t *testing.T) {
	g := newGlowing(0)
	plain := newGlowing(0) // in the scene of the row
	g.SetRepaintBoundary(true)
	row := primitives.VBox(g, plain)
	row.SetRepaintBoundary(true)
	y := state.NewSignal[float32](0)
	root := primitives.VBox(primitives.Sized(scrollview.New(
		primitives.VBox(primitives.Sized(primitives.Box(), primitives.Fixed(20), primitives.Fixed(50)), row, primitives.Sized(primitives.Box(), primitives.Fixed(20), primitives.Fixed(400))),
		scrollview.ScrollYSignal(y)), primitives.Fixed(100), primitives.Fixed(80)))
	root.SetRepaintBoundary(true)
	ctx := widget.NewContext()
	widget.LayoutChild(root, ctx, geometry.Tight(geometry.Sz(100, 100)))
	view := geometry.NewRect(0, 0, 100, 80)
	for _, s := range []float32{0, 30, 60, 10} {
		y.Set(s)
		root.InvalidateScene()
		PaintBoundaryLayersWithContext(root, nil, ctx)
		at := geometry.Pt(0, 50-s)
		if g.ScreenOrigin() != at || plain.ScreenOrigin() != at.Add(geometry.Pt(0, 20)) {
			t.Errorf("scrolled by %v: the widgets are at %v and %v", s, g.ScreenOrigin(), plain.ScreenOrigin())
		}
		if clip := g.CompositorClip(); !view.ContainsRect(clip) || clip.IsEmpty() {
			t.Errorf("scrolled by %v: the clip is %v", s, clip)
		}
	}
	if plain.draws != 1 {
		t.Errorf("the row was drawn %d times", plain.draws)
	}
}

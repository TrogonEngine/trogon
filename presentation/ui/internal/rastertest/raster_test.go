//go:build !nogpu

package rastertest

import (
	"fmt"
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/rastercache"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// window is a window whose scale a test changes.
type window struct {
	w, h  int
	scale float64
}

func (m *window) Size() (int, int)     { return m.w, m.h }
func (m *window) ScaleFactor() float64 { return m.scale }
func (m *window) RequestRedraw()       {}

// ui is an App drawn by a Renderer on the software device.
type ui struct {
	app *app.App
	wp  *window
	r   *desktop.Renderer
	tg  *target
	tk  *ticker
}

// newUI draws root under a ticker that changes in every frame, so that the
// layer that holds root is drawn again in each.
func newUI(t *testing.T, w, h int, scale float64, root widget.Widget) *ui {
	t.Helper()
	u := &ui{wp: &window{w: w, h: h, scale: scale}, tk: newTicker()}
	u.app = app.New(app.WithWindowProvider(u.wp))
	u.app.SetRoot(primitives.VBox(u.tk, primitives.Expanded(root)).CrossAlign(primitives.CrossAxisStretch))
	r, err := desktop.NewRenderer(provider{}, u.app)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	u.r = r
	t.Cleanup(func() { u.r.Close() })
	u.resize(t)
	return u
}

// resize makes a target for the window's size and scale.
func (u *ui) resize(t *testing.T) {
	pw := uint32(math.Ceil(float64(u.wp.w) * u.wp.scale))
	ph := uint32(math.Ceil(float64(u.wp.h) * u.wp.scale))
	u.tg = newTarget(t, pw, ph)
}

// frame ticks and draws a frame, and returns its pixels.
func (u *ui) frame(t *testing.T) []byte {
	t.Helper()
	return u.frames(t, 1)
}

// frames draws n frames and returns the pixels of the last.
func (u *ui) frames(t *testing.T, n int) []byte {
	t.Helper()
	for range n {
		u.tk.tick()
		u.tg.draw(t, u.r)
	}
	return u.tg.pixels(t)
}

func (u *ui) cache() *rastercache.Cache { return rastercache.Of(u.app.Window().Context()) }

// never keeps a boundary from being promoted: it replays its scene.
var never = primitives.WithRasterCacheConfig(primitives.RasterCacheConfig{PromotionThreshold: math.MaxInt})

// compare fails the test if two frames differ by more than tolerance in a
// channel, and reports how many bytes differ.
func compare(t *testing.T, label string, got, want []byte, tolerance int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d bytes, want %d", label, len(got), len(want))
	}
	diff, worst, at := 0, 0, -1
	for i := range got {
		d := int(got[i]) - int(want[i])
		if d < 0 {
			d = -d
		}
		if d > 0 {
			diff++
		}
		if d > worst {
			worst, at = d, i
		}
	}
	if worst > tolerance {
		t.Errorf("%s: %d bytes differ, at most by %d (byte %d: %d, want %d); tolerance %d",
			label, diff, worst, at, got[at], want[at], tolerance)
	} else if diff > 0 {
		t.Logf("%s: %d bytes differ by at most %d", label, diff, worst)
	}
}

// Two cycles of the three shapes and five alpha positions, above the
// default 20-tag threshold. The small panel wraps after eight cells,
// so translucent shapes overlap. The benchmark uses the large grid.
const testShapes = 30

const panelWidth, panelHeight = 40, 44

// Small targets keep the cost of race-instrumented pixel shading bounded.
// Use the normal complexity and frame thresholds, and let these targets
// promote at their own size. TestPromotionLifecycle exercises all defaults.
func smallTarget() primitives.Option {
	cfg := primitives.DefaultRasterCacheConfig()
	cfg.MinArea = 32 * 20
	return primitives.WithRasterCacheConfig(cfg)
}

// panelUI is a panel of shapes in a boundary that stands at a broken number
// of units, on a background.
func panelUI(opts ...primitives.Option) (widget.Widget, *panel, *primitives.RepaintBoundary) {
	p := newPanel(testShapes)
	rb := primitives.NewRepaintBoundary(p, opts...)
	return primitives.Box(rb).PaddingXY(3.5, 2.25).Background(widget.RGBA8(30, 160, 90, 255)), p, rb
}

// edge is how far a promoted boundary may differ from one that replays its
// scene, in a channel, at scale: at the edges of shapes, which the texture
// holds with their coverage in 8 bits and blends onto what is under them
// once more, and by a little more where edges meet at a broken scale.
// Elsewhere the pixels are identical: the texture lands on whole pixels.
func edge(scale float64) int {
	if scale != math.Trunc(scale) {
		return 2
	}
	return 1
}

// A promoted boundary draws the same pixels as one that replays its scene,
// at whole and at broken scales, but for the edges of shapes.
func TestPromotedMatchesReplay(t *testing.T) {
	for _, tc := range []struct {
		scale       float64
		translucent bool
		tolerance   int
	}{
		{1, false, edge(1)},
		{2, false, edge(2)},
		{1.25, false, edge(1.25)},
		{1.5, false, edge(1.5)},
		// Half transparent shapes overlap in the texture, which holds them
		// in 8 bits before they blend with what is under them.
		{1, true, 2},
	} {
		build := func(option primitives.Option) (widget.Widget, *primitives.RepaintBoundary) {
			root, p, rb := panelUI(option)
			p.translucent = tc.translucent
			return root, rb
		}
		label := fmt.Sprintf("scale %v translucent %v", tc.scale, tc.translucent)
		root, rb := build(smallTarget())
		promoted := newUI(t, panelWidth, panelHeight, tc.scale, root)
		got := promoted.frames(t, 6)
		if !rb.IsStable() || promoted.cache().Len() != 1 {
			t.Fatalf("%s: stable=%v textures=%d, want a promoted boundary", label, rb.IsStable(), promoted.cache().Len())
		}
		root, _ = build(never)
		replayed := newUI(t, panelWidth, panelHeight, tc.scale, root)
		want := replayed.frames(t, 6)
		if replayed.cache().Len() != 0 {
			t.Fatalf("%s: the replayed boundary has a texture", label)
		}
		compare(t, label, got, want, tc.tolerance)
	}
}

// A boundary is promoted after its threshold, demoted when what it draws
// changes, which then shows, and promoted again once it is stable.
func TestPromotionLifecycle(t *testing.T) {
	root, p, rb := panelUI()
	u := newUI(t, 80, 84, 1, root)
	u.frames(t, 2)
	if rb.IsStable() || u.cache().Len() != 0 {
		t.Fatalf("after 2 frames: stable=%v textures=%d, want neither", rb.IsStable(), u.cache().Len())
	}
	u.frames(t, 3)
	if !rb.IsStable() || u.cache().Len() != 1 {
		t.Fatalf("after 5 frames: stable=%v textures=%d, want a promoted boundary", rb.IsStable(), u.cache().Len())
	}
	draws := p.draws
	u.frames(t, 3)
	if p.draws != draws {
		t.Errorf("the panel drew %d more times while promoted", p.draws-draws)
	}

	p.recolor()
	got := u.frame(t)
	if rb.IsStable() || u.cache().Len() != 0 {
		t.Fatalf("after a change: stable=%v textures=%d, want the boundary demoted", rb.IsStable(), u.cache().Len())
	}
	root2, p2, _ := panelUI(never)
	ref := newUI(t, 80, 84, 1, root2)
	p2.recolor()
	compare(t, "after a change", got, ref.frames(t, 6), edge(1))

	got = u.frames(t, 5)
	if !rb.IsStable() || u.cache().Len() != 1 {
		t.Fatalf("stable again: stable=%v textures=%d, want a promoted boundary", rb.IsStable(), u.cache().Len())
	}
	compare(t, "promoted again", got, ref.frames(t, 1), edge(1))
	if s := rb.RasterCacheStats(); s.TotalPromotions != 2 || s.TotalDemotions != 1 {
		t.Errorf("promotions %d, demotions %d; want 2 and 1", s.TotalPromotions, s.TotalDemotions)
	}

	// Removed from the tree, it gives its texture back.
	u.app.SetRoot(primitives.Box())
	u.frames(t, 2)
	if u.cache().Len() != 0 {
		t.Errorf("after removal: %d textures, want 0", u.cache().Len())
	}
}

// Within a budget for one texture, the second boundary replays its scene,
// and the first is taken away once it is no longer drawn.
func TestEvictionUnderBudget(t *testing.T) {
	a, b := newPanel(testShapes), newPanel(testShapes)
	ra, rb := primitives.NewRepaintBoundary(a, smallTarget()), primitives.NewRepaintBoundary(b, smallTarget())
	hidden := primitives.Box(rb)
	root := primitives.VBox(
		primitives.Expanded(primitives.Box(ra).Background(widget.RGBA8(30, 160, 90, 255))),
		primitives.Expanded(hidden),
	).CrossAlign(primitives.CrossAxisStretch)
	u := newUI(t, 40, 56, 1, root)
	u.frames(t, 1)
	u.cache().SetBudget(40 * 20 * 4) // one boundary
	got := u.frames(t, 6)
	if u.cache().Len() != 1 || u.cache().Bytes() > u.cache().Budget() {
		t.Fatalf("textures %d, %d bytes of %d; want one within the budget", u.cache().Len(), u.cache().Bytes(), u.cache().Budget())
	}
	if !ra.IsStable() || !rb.IsStable() {
		t.Fatalf("stable: %v %v, want both", ra.IsStable(), rb.IsStable())
	}

	ref := primitives.VBox(
		primitives.Expanded(primitives.Box(primitives.NewRepaintBoundary(newPanel(testShapes), never)).Background(widget.RGBA8(30, 160, 90, 255))),
		primitives.Expanded(primitives.Box(primitives.NewRepaintBoundary(newPanel(testShapes), never))),
	).CrossAlign(primitives.CrossAxisStretch)
	want := newUI(t, 40, 56, 1, ref).frames(t, 6)
	compare(t, "one of two promoted", got, want, edge(1))

	// Hide the promoted one: the other takes its place in the budget.
	ra.SetVisible(false)
	u.app.Window().Context().Invalidate()
	u.frames(t, 6)
	if ra.RasterCacheStats().TotalDemotions != 1 {
		t.Errorf("the hidden boundary was demoted %d times, want 1", ra.RasterCacheStats().TotalDemotions)
	}
	if u.cache().Len() != 1 || u.cache().Bytes() > u.cache().Budget() {
		t.Errorf("textures %d, %d bytes of %d; want the other one within the budget", u.cache().Len(), u.cache().Bytes(), u.cache().Budget())
	}
}

// A new scale drops every texture; the boundary is promoted again at the
// new scale and matches a boundary that replays there.
func TestScaleChange(t *testing.T) {
	root, _, rb := panelUI(smallTarget())
	u := newUI(t, panelWidth, panelHeight, 1, root)
	u.frames(t, 6)
	if u.cache().Len() != 1 {
		t.Fatalf("textures %d, %d bytes", u.cache().Len(), u.cache().Bytes())
	}
	u.wp.scale = 2
	u.resize(t)
	u.frame(t)
	if rb.IsStable() {
		t.Error("still stable after the scale changed")
	}
	got := u.frames(t, 6)
	if !rb.IsStable() || u.cache().Len() != 1 {
		t.Fatalf("at scale 2: stable=%v textures=%d", rb.IsStable(), u.cache().Len())
	}
	b := rb.Bounds()
	w, h := int(math.Ceil(float64(b.Width()))), int(math.Ceil(float64(b.Height())))
	if want := rastercache.Pixels(w, 2) * rastercache.Pixels(h, 2) * 4; u.cache().Bytes() != want {
		t.Errorf("at scale 2: %d bytes of textures, want %d", u.cache().Bytes(), want)
	}
	root, _, _ = panelUI(never)
	compare(t, "scale 2", got, newUI(t, panelWidth, panelHeight, 2, root).frames(t, 6), edge(2))
}

// When the device is lost, the host closes the Renderer and draws the App
// with a new one: the textures of the old device are gone, the scenes that
// drew them are recorded again, and the boundary is promoted anew.
func TestDeviceLoss(t *testing.T) {
	root, _, rb := panelUI(smallTarget())
	u := newUI(t, panelWidth, panelHeight, 1, root)
	u.frames(t, 6)
	old := u.cache()
	if old.Len() != 1 {
		t.Fatalf("textures %d, want 1", old.Len())
	}
	u.r.Close()
	if old.Len() != 0 || old.Bytes() != 0 || rb.IsStable() {
		t.Fatalf("after Close: textures %d, %d bytes, stable=%v; want none", old.Len(), old.Bytes(), rb.IsStable())
	}
	r, err := desktop.NewRenderer(provider{}, u.app)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	u.r = r
	first := u.frame(t)
	got := u.frames(t, 5)
	if u.cache() == old || u.cache().Len() != 1 || !rb.IsStable() {
		t.Fatalf("new renderer: textures %d, stable=%v", u.cache().Len(), rb.IsStable())
	}
	root, _, _ = panelUI(never)
	want := newUI(t, panelWidth, panelHeight, 1, root).frames(t, 6)
	compare(t, "first frame after the loss", first, want, 0)
	compare(t, "promoted again", got, want, edge(1))
}

// cover draws a boundary, clipped, and a bar over part of it.
type cover struct {
	widget.WidgetBase
	child widget.Widget
	clip  geometry.Rect // in the cover's units; empty for none
}

func (c *cover) Layout(ctx widget.Context, cs geometry.Constraints) geometry.Size {
	s := cs.Biggest()
	c.SetBounds(geometry.FromPointSize(c.Position(), s))
	widget.LayoutChild(c.child, ctx, geometry.Tight(geometry.Sz(s.Width-8, s.Height-8)))
	c.child.(interface{ SetBounds(geometry.Rect) }).SetBounds(geometry.NewRect(4, 4, s.Width-8, s.Height-8))
	return s
}

func (c *cover) Event(widget.Context, event.Event) bool { return false }
func (c *cover) Children() []widget.Widget              { return []widget.Widget{c.child} }

func (c *cover) Draw(ctx widget.Context, canvas widget.Canvas) {
	b := c.Bounds()
	canvas.PushTransform(b.Min)
	if !c.clip.IsEmpty() {
		canvas.PushClip(c.clip)
	}
	widget.DrawChild(c.child, ctx, canvas)
	// A bar of shapes over the boundary, and text, which a group of the GPU
	// draws after textures, before it would not matter.
	canvas.DrawRect(geometry.NewRect(10, 10, 40, 6), widget.RGBA8(250, 250, 20, 255))
	canvas.DrawCircle(geometry.Pt(60, 20), 6, widget.RGBA8(250, 20, 250, 200))
	if !c.clip.IsEmpty() {
		canvas.PopClip()
	}
	canvas.PopTransform()
}

func coverUI(clip geometry.Rect, opts ...primitives.Option) widget.Widget {
	c := &cover{child: primitives.NewRepaintBoundary(newPanel(testShapes), opts...), clip: clip}
	c.SetVisible(true)
	c.SetEnabled(true)
	return c
}

// What its container draws over a promoted boundary stays over it, and a
// clip around it applies to its texture as to its scene.
func TestOrderAndClip(t *testing.T) {
	for _, tc := range []struct {
		name string
		clip geometry.Rect
	}{
		{"unclipped", geometry.Rect{}},
		{"clipped", geometry.NewRect(7, 5, 50, 30)},
		{"clipped to the boundary", geometry.NewRect(4, 4, 88, 52)},
	} {
		u := newUI(t, 96, 76, 1, coverUI(tc.clip))
		got := u.frames(t, 6)
		if u.cache().Len() != 1 {
			t.Fatalf("%s: %d textures, want 1", tc.name, u.cache().Len())
		}
		want := newUI(t, 96, 76, 1, coverUI(tc.clip, never)).frames(t, 6)
		compare(t, tc.name, got, want, edge(1))
	}
}

// A boundary in a layer of its own, which is drawn again in every frame,
// draws its texture into that layer like its scene.
func TestInLayer(t *testing.T) {
	build := func(opts ...primitives.Option) (widget.Widget, *ticker) {
		tk := newTicker()
		inner := primitives.VBox(tk, primitives.Expanded(primitives.NewRepaintBoundary(newPanel(testShapes), opts...))).
			CrossAlign(primitives.CrossAxisStretch).Padding(2)
		inner.SetRepaintBoundary(true)
		return primitives.Box(inner).Background(widget.RGBA8(30, 160, 90, 255)), tk
	}
	frames := func(u *ui, tk *ticker) []byte {
		var px []byte
		for range 6 {
			tk.tick()
			px = u.frame(t)
		}
		return px
	}
	root, tk := build(smallTarget())
	u := newUI(t, 40, 60, 1, root)
	got := frames(u, tk)
	if u.cache().Len() != 1 {
		t.Fatalf("%d textures, want 1", u.cache().Len())
	}
	root, tk = build(never)
	compare(t, "in a layer of its own", got, frames(newUI(t, 40, 60, 1, root), tk), edge(1))
}

// Zoomed, with a scale and opacity of its own, a boundary is drawn on a
// canvas that is not a scene for the GPU: it replays its scene, stable or not.
func TestZoomedReplays(t *testing.T) {
	build := func(opts ...primitives.Option) widget.Widget {
		return primitives.Zoomed(primitives.Box(primitives.NewRepaintBoundary(newPanel(testShapes), opts...)).
			Width(100).Height(60)).Set(primitives.Zoom{Scale: 0.75, Opacity: 0.6})
	}
	u := newUI(t, 128, 96, 1, build())
	got := u.frames(t, 6)
	if u.cache().Len() != 0 {
		t.Fatalf("%d textures, want none", u.cache().Len())
	}
	compare(t, "zoomed", got, newUI(t, 128, 96, 1, build(never)).frames(t, 6), 0)
}

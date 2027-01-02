package gpuview

import (
	"fmt"
	"testing"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// sizingContext records texture allocations and releases.
type sizingContext struct {
	*widget.ContextImpl
	created  []string
	released int
	fail     bool
}

func newSizingContext(scale float32) *sizingContext {
	ctx := &sizingContext{ContextImpl: widget.NewContext()}
	ctx.SetScale(scale)
	return ctx
}

func (c *sizingContext) CreateGPUTexture(width, height int) (any, func()) {
	c.created = append(c.created, fmt.Sprintf("%dx%d", width, height))
	release := func() { c.released++ }
	if c.fail {
		// A provider without a device returns a nil view, as gg does.
		return gpucontext.TextureView{}, release
	}
	var dummy int
	return gpucontext.NewTextureView(unsafe.Pointer(&dummy)), release
}

// layout lays the view out at exactly w×h, the way a parent sets bounds.
func layout(v *Widget, ctx widget.Context, w, h float32) {
	size := v.Layout(ctx, geometry.Tight(geometry.Sz(w, h)))
	v.SetBounds(geometry.FromPointSize(geometry.Pt(12, 34), size))
}

func TestTexture_FollowsLayoutSize(t *testing.T) {
	var events []string
	v := New(
		Size(320, 240),
		OnResize(func(w, h int) { events = append(events, fmt.Sprintf("resize %dx%d", w, h)) }),
		OnRender(func(gpucontext.TextureView) { events = append(events, "render") }),
	)
	ctx := newSizingContext(1)

	layout(v, ctx, 500, 200)
	v.Draw(ctx, nil)

	if w, h := v.ViewportSize(); w != 500 || h != 200 {
		t.Errorf("ViewportSize = %dx%d, want 500x200 (laid out, not preferred)", w, h)
	}
	if w, h := v.TextureSize(); w != 500 || h != 200 {
		t.Errorf("TextureSize = %dx%d, want 500x200", w, h)
	}
	if got := fmt.Sprint(ctx.created); got != "[500x200]" {
		t.Errorf("allocations = %s, want [500x200]", got)
	}
	if got := fmt.Sprint(events); got != "[resize 500x200 render]" {
		t.Errorf("events = %s, want resize before render", got)
	}
}

func TestTexture_ScaleFactor(t *testing.T) {
	v := New()
	ctx := newSizingContext(1.5)

	layout(v, ctx, 101, 50)
	v.Draw(ctx, nil)

	// 101 × 1.5 = 151.5 rounds to 152, like the boundary textures.
	if w, h := v.TextureSize(); w != 152 || h != 75 {
		t.Errorf("TextureSize = %dx%d, want 152x75", w, h)
	}
	if w, h := v.ViewportSize(); w != 101 || h != 50 {
		t.Errorf("ViewportSize = %dx%d, want 101x50 (logical)", w, h)
	}
}

func TestTexture_ResizesOnLayoutAndScaleChange(t *testing.T) {
	var resizes []string
	renders := 0
	v := New(
		OnResize(func(w, h int) { resizes = append(resizes, fmt.Sprintf("%dx%d", w, h)) }),
		OnRender(func(gpucontext.TextureView) { renders++ }),
	)
	ctx := newSizingContext(1)

	layout(v, ctx, 300, 200)
	v.Draw(ctx, nil)

	// Same size: the texture and its contents are kept. The frame clears
	// the redraw flag after drawing.
	v.SetNeedsRedraw(false)
	layout(v, ctx, 300, 200)
	if v.NeedsRedraw() {
		t.Error("an unchanged layout should not invalidate the view")
	}
	v.Draw(ctx, nil)
	if renders != 1 || len(ctx.created) != 1 {
		t.Fatalf("unchanged size: renders = %d, allocations = %v; want 1, one", renders, ctx.created)
	}

	// New layout size: invalidates, reallocates, re-renders.
	layout(v, ctx, 400, 100)
	if !v.NeedsRedraw() {
		t.Error("a new layout size should invalidate the view")
	}
	v.Draw(ctx, nil)

	// New scale factor (HandleScaleChange invalidates every boundary).
	ctx.SetScale(2)
	v.Draw(ctx, nil)

	if got := fmt.Sprint(resizes); got != "[300x200 400x100 800x200]" {
		t.Errorf("resizes = %s, want [300x200 400x100 800x200]", got)
	}
	if renders != 3 {
		t.Errorf("renders = %d, want 3", renders)
	}
	if ctx.released != 2 {
		t.Errorf("released = %d, want 2 (each replaced texture)", ctx.released)
	}
}

func TestTexture_LaidOutToZero(t *testing.T) {
	renders := 0
	v := New(OnRender(func(gpucontext.TextureView) { renders++ }))
	ctx := newSizingContext(1)

	layout(v, ctx, 200, 100)
	v.Draw(ctx, nil)

	layout(v, ctx, 0, 100)
	v.Draw(ctx, nil)

	if w, h := v.ViewportSize(); w != 0 || h != 100 {
		t.Errorf("ViewportSize = %dx%d, want 0x100 (not the preferred size)", w, h)
	}
	if !v.Texture().IsNil() {
		t.Error("a zero-sized view should hold no texture")
	}
	if ctx.released != 1 || renders != 1 {
		t.Errorf("released = %d, renders = %d; want 1, 1", ctx.released, renders)
	}
}

func TestTexture_RetriesFailedAllocation(t *testing.T) {
	renders := 0
	v := New(OnRender(func(gpucontext.TextureView) { renders++ }))
	ctx := newSizingContext(1)
	ctx.fail = true

	layout(v, ctx, 64, 64)
	v.Draw(ctx, nil)
	if !v.Texture().IsNil() || renders != 0 {
		t.Fatalf("failed allocation: texture nil = %v, renders = %d", v.Texture().IsNil(), renders)
	}
	if ctx.released != 1 {
		t.Errorf("released = %d, want 1 (failed allocation released)", ctx.released)
	}

	ctx.fail = false
	v.Draw(ctx, nil)
	if v.Texture().IsNil() || renders != 1 {
		t.Errorf("retry: texture nil = %v, renders = %d; want a texture and 1 render", v.Texture().IsNil(), renders)
	}
}

func TestContextScale(t *testing.T) {
	if got := contextScale(nil); got != 1 {
		t.Errorf("contextScale(nil) = %v, want 1", got)
	}
	if got := contextScale(newSizingContext(0)); got != 1 {
		t.Errorf("contextScale(0) = %v, want 1", got)
	}
	if got := contextScale(newSizingContext(1.25)); got != 1.25 {
		t.Errorf("contextScale(1.25) = %v, want 1.25", got)
	}
}

func TestDraw_NilContext(t *testing.T) {
	v := New()
	v.Draw(nil, nil)
	if !v.Texture().IsNil() {
		t.Error("no context: no texture")
	}
}

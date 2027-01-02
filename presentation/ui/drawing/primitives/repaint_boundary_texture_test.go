package primitives_test

import (
	"testing"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/rastercache"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// fakeTextures hands out textures that are not on a device.
type fakeTextures struct{ live int }

func (f *fakeTextures) CreateOffscreenTexture(int, int) (gpucontext.TextureView, func()) {
	f.live++
	return gpucontext.NewTextureView(unsafe.Pointer(new(byte))), func() { f.live-- }
}

// boundsFillWidget fills its bounds.
type boundsFillWidget struct{ colorFillWidget }

func (w *boundsFillWidget) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	size := c.Constrain(geometry.Sz(256, 256))
	w.SetBounds(geometry.FromPointSize(geometry.Point{}, size))
	return size
}

func (w *boundsFillWidget) Draw(_ widget.Context, canvas widget.Canvas) {
	canvas.DrawRect(w.Bounds(), widget.ColorRed)
}

// A boundary whose child paints outside it cannot hold that in a texture:
// it replays its scene.
func TestRepaintBoundary_TextureOverflow(t *testing.T) {
	s := newTextureSetup(1)
	s.rb = primitives.NewRepaintBoundary(&colorFillWidget{color: widget.ColorRed}, primitives.WithRasterCacheConfig(primitives.RasterCacheConfig{
		PromotionThreshold: 2, MinComplexity: 1, MinArea: 1,
	}))
	s.rb.Layout(s.ctx, geometry.Tight(geometry.Sz(64, 32)))
	for range 4 {
		s.frame()
	}
	if !s.rb.IsStable() || textures(s.sc) != 0 || s.cache.Len() != 0 {
		t.Errorf("stable=%v, textures in scene %d, in cache %d; want a stable boundary that replays", s.rb.IsStable(), textures(s.sc), s.cache.Len())
	}
}

// textureSetup is a promotable boundary of a fill, drawn into scene canvases
// of a context with a raster cache.
type textureSetup struct {
	ctx   *widget.ContextImpl
	cache *rastercache.Cache
	tex   *fakeTextures
	child *boundsFillWidget
	rb    *primitives.RepaintBoundary
	sc    *scene.Scene
	cv    *render.SceneCanvas
}

func newTextureSetup(scale float32) *textureSetup {
	s := &textureSetup{ctx: widget.NewContext(), tex: &fakeTextures{}, sc: scene.NewScene()}
	s.ctx.SetScale(scale)
	s.cache = rastercache.New(s.tex, 0)
	rastercache.Attach(s.ctx, s.cache)
	s.child = &boundsFillWidget{}
	s.child.SetVisible(true)
	s.child.SetEnabled(true)
	s.rb = primitives.NewRepaintBoundary(s.child, primitives.WithRasterCacheConfig(primitives.RasterCacheConfig{
		PromotionThreshold: 2, MinComplexity: 1, MinArea: 1,
	}))
	s.rb.Layout(s.ctx, geometry.Tight(geometry.Sz(64, 32)))
	s.cv = render.NewSceneCanvas(s.sc, 200, 200)
	s.cv.SetDeviceScale(scale)
	return s
}

// frame draws the boundary into a fresh scene, as its layer does each frame.
func (s *textureSetup) frame() {
	s.cache.BeginFrame()
	s.sc.Reset()
	s.cv.PushTransform(geometry.Pt(10, 20))
	s.rb.Draw(s.ctx, s.cv)
	s.cv.PopTransform()
}

// textures counts the images on a texture in the scene.
func textures(sc *scene.Scene) int {
	n := 0
	for _, img := range sc.Images() {
		if !img.Texture.IsNil() {
			n++
		}
	}
	return n
}

func TestRepaintBoundary_TexturePromotion(t *testing.T) {
	s := newTextureSetup(1.5)
	for range 3 {
		s.frame()
	}
	if !s.rb.IsStable() {
		t.Fatal("not stable after 3 frames")
	}
	if textures(s.sc) != 1 || s.cache.Len() != 1 {
		t.Fatalf("textures in scene %d, in cache %d; want 1 and 1", textures(s.sc), s.cache.Len())
	}
	img := s.sc.Images()[0]
	if img.Width != 96 || img.Height != 48 {
		t.Errorf("texture %d × %d, want 96 × 48 pixels", img.Width, img.Height)
	}

	// Dirtied, the boundary replays its scene and gives the texture back.
	s.rb.MarkBoundaryDirty()
	s.frame()
	if s.rb.IsStable() || textures(s.sc) != 0 || s.cache.Len() != 0 {
		t.Fatalf("after a change: stable=%v, textures in scene %d, in cache %d", s.rb.IsStable(), textures(s.sc), s.cache.Len())
	}
	for range 3 {
		s.frame()
	}
	if textures(s.sc) != 1 {
		t.Fatal("not promoted again")
	}

	// Taken away by the cache, the boundary is demoted and asks for a frame.
	s.cache.Drop()
	if s.rb.IsStable() || s.tex.live != 0 {
		t.Errorf("after Drop: stable=%v, live textures %d", s.rb.IsStable(), s.tex.live)
	}
	s.frame()
	if textures(s.sc) != 0 {
		t.Error("a dropped texture was drawn")
	}

	// Removed from the tree, it releases its texture.
	for range 3 {
		s.frame()
	}
	s.rb.Unmount()
	if s.cache.Len() != 0 {
		t.Errorf("after Unmount: %d textures", s.cache.Len())
	}
}

// Where a texture would not land on whole pixels, the boundary replays its
// scene: in a transform or layer of the scene, or at another scale.
func TestRepaintBoundary_TextureFallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		draw func(s *textureSetup)
	}{
		{"scaled", func(s *textureSetup) {
			s.sc.PushTransform(scene.ScaleAffine(1.1, 1.1))
			s.rb.Draw(s.ctx, s.cv)
			s.sc.PopTransform()
		}},
		{"other scale", func(s *textureSetup) {
			s.cv.SetDeviceScale(2)
			s.rb.Draw(s.ctx, s.cv)
		}},
		{"no cache", func(s *textureSetup) {
			rastercache.Attach(s.ctx, nil)
			s.rb.Draw(s.ctx, s.cv)
		}},
	} {
		s := newTextureSetup(1)
		for range 3 {
			s.frame()
		}
		if textures(s.sc) != 1 {
			t.Fatalf("%s: not promoted", tc.name)
		}
		s.sc.Reset()
		s.cache.BeginFrame()
		tc.draw(s)
		if textures(s.sc) != 0 || s.sc.Encoding().IsEmpty() {
			t.Errorf("%s: textures %d, empty %v; want the scene replayed", tc.name, textures(s.sc), s.sc.Encoding().IsEmpty())
		}
	}
}

// A promoted boundary draws its texture without allocating.
func TestRepaintBoundary_TextureAllocatesNothing(t *testing.T) {
	s := newTextureSetup(1.25)
	for range 4 {
		s.frame()
	}
	if textures(s.sc) != 1 {
		t.Fatal("not promoted")
	}
	if n := testing.AllocsPerRun(100, s.frame); n != 0 {
		t.Errorf("%v allocations per frame, want 0", n)
	}
}

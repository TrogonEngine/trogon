package rastercache

import (
	"testing"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/canvas/scene"
)

// alloc hands out textures that are not on a device, and counts them.
type alloc struct {
	live     map[unsafe.Pointer]bool
	created  int
	released int
}

func newAlloc() *alloc { return &alloc{live: map[unsafe.Pointer]bool{}} }

func (a *alloc) CreateOffscreenTexture(int, int) (gpucontext.TextureView, func()) {
	p := unsafe.Pointer(new(byte))
	a.live[p] = true
	a.created++
	return gpucontext.NewTextureView(p), func() {
		if !a.live[p] {
			panic("texture released twice")
		}
		delete(a.live, p)
		a.released++
	}
}

// owner counts how often its texture was taken away.
type owner struct{ evicted int }

func (o *owner) RasterEvicted() { o.evicted++ }

func TestPixels(t *testing.T) {
	for _, tc := range []struct {
		n     int
		scale float32
		want  int
	}{
		{100, 1, 100}, {100, 2, 200}, {101, 1.25, 127}, {100, 1.1, 110}, {3, 1.5, 5},
	} {
		if got := Pixels(tc.n, tc.scale); got != tc.want {
			t.Errorf("Pixels(%d, %v) = %d, want %d", tc.n, tc.scale, got, tc.want)
		}
	}
}

// A texture is kept for the same version of a scene, and replaced for a new
// one, which reuses the old texture no sooner than the next frame.
func TestTextureLifecycle(t *testing.T) {
	a := newAlloc()
	c := New(a, 0)
	sc := scene.NewScene()
	o := &owner{}

	c.BeginFrame()
	img := c.Texture(1, o, sc, 1, 10, 5, 2)
	if img == nil || img.Width != 20 || img.Height != 10 || img.Texture.IsNil() {
		t.Fatalf("Texture = %+v, want 20 × 10 pixels on a texture", img)
	}
	if c.Len() != 1 || c.Bytes() != 20*10*4 || len(c.pending) != 1 {
		t.Fatalf("len %d, bytes %d, pending %d", c.Len(), c.Bytes(), len(c.pending))
	}
	c.BeginFrame()
	if again := c.Texture(1, o, sc, 1, 10, 5, 2); again != img {
		t.Fatal("the same scene got another texture")
	}
	if len(c.pending) != 1 {
		t.Errorf("pending %d, want the first only", len(c.pending))
	}

	// The owner records its scene again.
	c.Release(1)
	if c.Len() != 0 || c.Bytes() != 20*10*4 {
		t.Fatalf("after Release: len %d, bytes %d; the texture is retired, not released", c.Len(), c.Bytes())
	}
	if next := c.Texture(2, &owner{}, scene.NewScene(), 1, 10, 5, 2); next == nil || next == img {
		t.Fatalf("in the same frame a retired texture was reused: %v", next)
	}
	if a.created != 2 {
		t.Errorf("created %d textures, want 2", a.created)
	}
	c.BeginFrame()
	if next := c.Texture(1, o, sc, 2, 10, 5, 2); next != img {
		t.Errorf("in the next frame the free texture was not reused")
	}
	if a.created != 2 || a.released != 0 {
		t.Errorf("created %d, released %d; want 2 and 0", a.created, a.released)
	}
	if o.evicted != 0 {
		t.Errorf("owner told %d times, want 0", o.evicted)
	}

	// Another scale or size is another texture.
	c.BeginFrame()
	if img2 := c.Texture(1, o, sc, 2, 10, 5, 1); img2 == nil || img2.Width != 10 {
		t.Fatalf("at scale 1: %+v", img2)
	}
}

// Too large for a texture or for the budget, a scene gets none.
func TestTooLarge(t *testing.T) {
	c := New(newAlloc(), 1000)
	c.BeginFrame()
	sc := scene.NewScene()
	for _, tc := range []struct{ w, h int }{{MaxSide + 1, 1}, {1, MaxSide + 1}, {16, 16}, {0, 4}} {
		if img := c.Texture(1, &owner{}, sc, 1, tc.w, tc.h, 1); img != nil {
			t.Errorf("%d × %d got a texture", tc.w, tc.h)
		}
	}
	if c.Texture(1, &owner{}, nil, 1, 4, 4, 1) != nil {
		t.Error("no scene got a texture")
	}
}

// Over budget, the textures not drawn in this frame go, least recently drawn
// first, and the room they leave is there from the next frame.
func TestEvictsLeastRecentlyDrawn(t *testing.T) {
	a := newAlloc()
	const size = 10 * 10 * 4
	c := New(a, 2*size)
	owners := []*owner{{}, {}, {}}
	scenes := []*scene.Scene{scene.NewScene(), scene.NewScene(), scene.NewScene()}

	c.BeginFrame()
	c.Texture(0, owners[0], scenes[0], 1, 10, 10, 1)
	c.BeginFrame()
	c.Texture(1, owners[1], scenes[1], 1, 10, 10, 1)
	c.BeginFrame()
	c.Texture(1, owners[1], scenes[1], 1, 10, 10, 1) // 1 was drawn last
	if img := c.Texture(2, owners[2], scenes[2], 1, 10, 10, 1); img != nil {
		t.Fatal("over budget, a third texture was made in the same frame")
	}
	if owners[0].evicted != 1 || owners[1].evicted != 0 {
		t.Fatalf("evicted %d and %d, want the least recently drawn", owners[0].evicted, owners[1].evicted)
	}
	if c.Len() != 1 || c.Bytes() != 2*size {
		t.Fatalf("len %d, bytes %d", c.Len(), c.Bytes())
	}
	c.BeginFrame()
	if img := c.Texture(2, owners[2], scenes[2], 1, 10, 10, 1); img == nil {
		t.Fatal("no texture in the next frame")
	}
	c.Texture(1, owners[1], scenes[1], 1, 10, 10, 1)
	if c.Bytes() > c.Budget() || a.created != 2 {
		t.Errorf("bytes %d of %d, created %d; want the evicted texture reused", c.Bytes(), c.Budget(), a.created)
	}

	// Textures drawn in this frame stay, so a scene that does not fit replays.
	if img := c.Texture(0, owners[0], scenes[0], 1, 10, 10, 1); img != nil {
		t.Error("a texture was taken from a scene drawn in this frame")
	}
	if owners[1].evicted != 0 || owners[2].evicted != 0 {
		t.Error("a texture drawn in this frame was evicted")
	}

	// A smaller budget releases free textures from the next frame.
	c.SetBudget(size)
	c.Release(1)
	c.BeginFrame()
	c.BeginFrame()
	if c.Bytes() > size || a.released != 1 {
		t.Errorf("bytes %d, released %d; want one texture left", c.Bytes(), a.released)
	}
}

// Drop releases all textures and tells every owner.
func TestDrop(t *testing.T) {
	a := newAlloc()
	c := New(a, 0)
	owners := []*owner{{}, {}}
	c.BeginFrame()
	c.Texture(1, owners[0], scene.NewScene(), 1, 8, 8, 1)
	c.Texture(2, owners[1], scene.NewScene(), 1, 8, 8, 1)
	c.Release(2)
	c.Drop()
	if c.Len() != 0 || c.Bytes() != 0 || len(a.live) != 0 || len(c.pending) != 0 {
		t.Fatalf("after Drop: len %d, bytes %d, live %d, pending %d", c.Len(), c.Bytes(), len(a.live), len(c.pending))
	}
	if owners[0].evicted != 1 || owners[1].evicted != 0 {
		t.Errorf("told %d and %d, want the owner that still had its texture", owners[0].evicted, owners[1].evicted)
	}
}

// Drawing a texture that the cache holds allocates nothing.
func TestSteadyTextureAllocatesNothing(t *testing.T) {
	c := New(newAlloc(), 0)
	sc := scene.NewScene()
	o := &owner{}
	c.BeginFrame()
	c.Texture(1, o, sc, 1, 64, 64, 1)
	if n := testing.AllocsPerRun(100, func() {
		c.BeginFrame()
		if c.Texture(1, o, sc, 1, 64, 64, 1) == nil {
			t.Fatal("no texture")
		}
	}); n != 0 {
		t.Errorf("%v allocations per frame, want 0", n)
	}
}

// values is a context with values.
type values map[any]any

func (v values) Value(key any) any       { return v[key] }
func (v values) SetValue(key, value any) { v[key] = value }

func TestAttach(t *testing.T) {
	ctx := values{}
	if Of(ctx) != nil {
		t.Fatal("a cache before Attach")
	}
	c := New(newAlloc(), 0)
	Attach(ctx, c)
	if Of(ctx) != c {
		t.Fatal("Of does not return the attached cache")
	}
	if n := testing.AllocsPerRun(10, func() { _ = Of(ctx) }); n != 0 {
		t.Errorf("Of allocates %v times", n)
	}
	Attach(ctx, nil)
	if Of(ctx) != nil {
		t.Fatal("a cache after detaching")
	}
}

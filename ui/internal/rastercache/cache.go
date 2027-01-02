// Package rastercache keeps the pictures of stable repaint boundaries in GPU
// textures. A frame then draws one texture for such a boundary instead of
// replaying every command of its scene (Flutter's RasterCache).
//
// The cache is GPU-only: a renderer without gg's accelerator has no textures,
// and its boundaries replay their scenes.
//
// A scene that draws a texture must not be rendered after the texture is
// released. The cache therefore tells the owner of a texture when it takes
// the texture away, so that the scenes around it are recorded again, and it
// reuses or releases a texture no sooner than the next frame: until then a
// scene recorded before may still draw it.
//
// A Cache is not safe for concurrent use. The render loop uses it, and the
// widgets that it draws.
package rastercache

import (
	"fmt"
	"math"

	"github.com/gogpu/gpucontext"
	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"
)

// DefaultBudget is the GPU memory that a Cache holds at most by default.
const DefaultBudget = 64 << 20

// MaxSide is the largest width or height of a texture, in pixels. Every
// WebGPU device has textures that large.
const MaxSide = 4096

// Allocator allocates offscreen GPU textures, as [gg.Context] does.
type Allocator interface {
	CreateOffscreenTexture(width, height int) (gpucontext.TextureView, func())
}

// Owner holds a texture of the cache.
type Owner interface {
	// RasterEvicted tells the owner that the cache took its texture away:
	// the scenes that draw it must be recorded again.
	RasterEvicted()
}

// texture is a GPU texture of the cache, as a scene draws it.
type texture struct {
	image   *scene.Image
	release func()
}

func (t *texture) bytes() int { return t.image.Width * t.image.Height * 4 }

// entry is the texture of one owner.
type entry struct {
	owner   Owner
	tex     *texture // nil once released
	scene   *scene.Scene
	version uint64
	scale   float32
	used    uint64 // the frame that last drew it
	pending bool   // the texture is still to be rendered
}

// Cache keeps textures of the pictures of repaint boundaries, within a
// budget of GPU memory. See the package documentation.
type Cache struct {
	alloc   Allocator
	budget  int
	bytes   int // of all textures: in entries, retired and free
	frame   uint64
	entries map[uint64]*entry
	pending []*entry
	retired []*texture // released this frame, free from the next
	free    []*texture // released before, oldest first
}

// contextKey is the key of a Cache among the values of a widget context.
type contextKey struct{}

// Of returns the cache that [Attach] gave a context, or nil.
func Of(ctx interface{ Value(key any) any }) *Cache {
	c, _ := ctx.Value(contextKey{}).(*Cache)
	return c
}

// Attach makes c the cache of the widgets that ctx draws; nil detaches it.
func Attach(ctx interface{ SetValue(key, value any) }, c *Cache) {
	ctx.SetValue(contextKey{}, c)
}

// New returns a cache that allocates textures with alloc and holds at most
// budget bytes of them; [DefaultBudget] if budget is not positive.
func New(alloc Allocator, budget int) *Cache {
	if budget <= 0 {
		budget = DefaultBudget
	}
	return &Cache{alloc: alloc, budget: budget, entries: make(map[uint64]*entry)}
}

// Pixels returns how many pixels a texture has for n units at scale: those
// that the units touch, so that nothing at the edge is cut off.
func Pixels(n int, scale float32) int {
	return int(math.Ceil(float64(n)*float64(scale) - 1e-3))
}

// BeginFrame starts a frame. Textures released in the last frame are free to
// use again: no scene that draws them will be rendered any more.
func (c *Cache) BeginFrame() {
	c.frame++
	c.free = append(c.free, c.retired...)
	clear(c.retired)
	c.retired = c.retired[:0]
	for c.bytes > c.budget && len(c.free) > 0 {
		c.releaseOldestFree()
	}
}

// Texture returns the picture of sc, version version of the scene of the
// owner with key, as an image of a texture of w × h units at scale. The
// texture is rendered by [Cache.Render] before anything that the frame
// draws. It returns nil if the picture does not get a texture, because it
// is too large or the budget is used up. Then the owner replays its scene.
func (c *Cache) Texture(key uint64, owner Owner, sc *scene.Scene, version uint64, w, h int, scale float32) *scene.Image {
	pw, ph := Pixels(w, scale), Pixels(h, scale)
	if sc == nil || pw <= 0 || ph <= 0 || pw > MaxSide || ph > MaxSide || pw*ph*4 > c.budget {
		return nil
	}
	e := c.entries[key]
	if e != nil {
		e.used = c.frame
		if e.tex != nil && e.scene == sc && e.version == version && e.scale == scale &&
			e.tex.image.Width == pw && e.tex.image.Height == ph {
			return e.tex.image
		}
		c.retire(e)
	}
	tex := c.take(pw, ph)
	if tex == nil {
		if e != nil {
			delete(c.entries, key)
		}
		return nil
	}
	if e == nil {
		e = &entry{}
		c.entries[key] = e
	}
	*e = entry{owner: owner, tex: tex, scene: sc, version: version, scale: scale, used: c.frame, pending: true}
	c.pending = append(c.pending, e)
	return tex.image
}

// Release gives up the texture of the owner with key, if it has one: it has
// recorded its scene again or is no longer in the tree.
func (c *Cache) Release(key uint64) {
	if e := c.entries[key]; e != nil {
		c.retire(e)
		delete(c.entries, key)
	}
}

// Render renders the textures asked for in this frame with cc, whose device
// scale they are for. A texture that fails is taken from its owner; Render
// returns the first error.
func (c *Cache) Render(cc *gg.Context) error {
	var first error
	for i, e := range c.pending {
		c.pending[i] = nil
		if e.tex == nil || !e.pending {
			continue // released since
		}
		e.pending = false
		if err := render(cc, e); err != nil {
			if first == nil {
				first = err
			}
			c.evict(e)
		}
	}
	c.pending = c.pending[:0]
	return first
}

// render renders the scene of e into its texture.
func render(cc *gg.Context, e *entry) error {
	if s := float32(cc.DeviceScale()); s != e.scale {
		return fmt.Errorf("rastercache: texture for scale %v rendered at %v", e.scale, s)
	}
	if err := scene.NewGPUSceneRenderer(cc).RenderScene(e.scene); err != nil {
		return err
	}
	img := e.tex.image
	return cc.FlushGPUWithView(img.Texture, uint32(img.Width), uint32(img.Height)) //nolint:gosec // at most MaxSide
}

// Drop releases every texture at once and tells their owners: the device
// was lost, is closed or has another scale. Every scene that draws one of
// them must be recorded again before it is rendered.
func (c *Cache) Drop() {
	owners := make([]Owner, 0, len(c.entries))
	for key, e := range c.entries {
		if e.tex != nil {
			c.free = append(c.free, e.tex)
			e.tex = nil
		}
		owners = append(owners, e.owner)
		delete(c.entries, key)
	}
	c.free = append(c.free, c.retired...)
	clear(c.retired)
	c.retired = c.retired[:0]
	for len(c.free) > 0 {
		c.releaseOldestFree()
	}
	clear(c.pending)
	c.pending = c.pending[:0]
	for _, o := range owners {
		o.RasterEvicted()
	}
}

// Len returns how many owners have a texture.
func (c *Cache) Len() int { return len(c.entries) }

// Bytes returns the GPU memory of all textures that the cache holds,
// including those that it holds for reuse.
func (c *Cache) Bytes() int { return c.bytes }

// Budget returns the most GPU memory that the cache holds.
func (c *Cache) Budget() int { return c.budget }

// SetBudget changes the most GPU memory that the cache holds; [DefaultBudget]
// if budget is not positive. A smaller budget applies from the next frame.
func (c *Cache) SetBudget(budget int) {
	if budget <= 0 {
		budget = DefaultBudget
	}
	c.budget = budget
}

// take returns a texture of pw × ph pixels: a free one, or a new one if the
// budget allows. If it does not, it takes textures that were not drawn in
// this frame from their owners, least recently drawn first, which makes room
// from the next frame on.
func (c *Cache) take(pw, ph int) *texture {
	for i, t := range c.free {
		if t.image.Width == pw && t.image.Height == ph {
			copy(c.free[i:], c.free[i+1:])
			c.free[len(c.free)-1] = nil
			c.free = c.free[:len(c.free)-1]
			return t
		}
	}
	need := pw * ph * 4
	for c.bytes+need > c.budget && len(c.free) > 0 {
		c.releaseOldestFree()
	}
	if over := c.bytes + need - c.budget; over > 0 {
		c.evictLeastRecent(over)
		return nil
	}
	view, release := c.alloc.CreateOffscreenTexture(pw, ph)
	if view.IsNil() {
		if release != nil {
			release()
		}
		return nil
	}
	c.bytes += need
	return &texture{image: scene.NewTextureImage(view, pw, ph), release: release}
}

// evictLeastRecent takes textures of at least n bytes from their owners,
// least recently drawn first, of those not drawn in this frame.
func (c *Cache) evictLeastRecent(n int) {
	for n > 0 {
		var oldest *entry
		var key uint64
		for k, e := range c.entries {
			if e.used < c.frame && e.tex != nil && (oldest == nil || e.used < oldest.used) {
				oldest, key = e, k
			}
		}
		if oldest == nil {
			return
		}
		n -= oldest.tex.bytes()
		delete(c.entries, key)
		c.evict(oldest)
	}
}

// evict takes the texture of e from its owner.
func (c *Cache) evict(e *entry) {
	for k, v := range c.entries {
		if v == e {
			delete(c.entries, k)
			break
		}
	}
	c.retire(e)
	e.owner.RasterEvicted()
}

// retire releases the texture of e from the next frame on.
func (c *Cache) retire(e *entry) {
	if e.tex != nil {
		c.retired = append(c.retired, e.tex)
		e.tex = nil
	}
	e.pending = false
}

func (c *Cache) releaseOldestFree() {
	t := c.free[0]
	copy(c.free, c.free[1:])
	c.free[len(c.free)-1] = nil
	c.free = c.free[:len(c.free)-1]
	c.bytes -= t.bytes()
	if t.release != nil {
		t.release()
	}
}

package shape

import (
	"container/list"
	"image"
	"image/color"
	"sync"
	"weak"
)

// lru is a least recently used cache bounded by the total cost of its
// entries. It is not safe for concurrent use; its owner locks it.
type lru[K comparable, V any] struct {
	max, cost int
	order     list.List // front: most recent
	items     map[K]*list.Element
}

type lruEntry[K comparable, V any] struct {
	key  K
	val  V
	cost int
}

func (c *lru[K, V]) get(k K) (v V, ok bool) {
	e, ok := c.items[k]
	if !ok {
		return v, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*lruEntry[K, V]).val, true
}

// put adds or replaces k. An entry costing more than the whole budget is
// not kept.
func (c *lru[K, V]) put(k K, v V, cost int) {
	if cost > c.max {
		return
	}
	if c.items == nil {
		c.items = map[K]*list.Element{}
	}
	if e, ok := c.items[k]; ok {
		c.cost -= e.Value.(*lruEntry[K, V]).cost
		c.order.Remove(e)
	}
	c.items[k] = c.order.PushFront(&lruEntry[K, V]{k, v, cost})
	c.cost += cost
	for c.cost > c.max {
		e := c.order.Back()
		old := e.Value.(*lruEntry[K, V])
		c.order.Remove(e)
		delete(c.items, old.key)
		c.cost -= old.cost
	}
}

func (c *lru[K, V]) clear() {
	c.order.Init()
	clear(c.items)
	c.cost = 0
}

// renderKey names one rasterization of a line. The rasterizer is not
// translation invariant (it rounds absolute coordinates to float32), so a
// glyph drawn elsewhere and moved can differ in its last bit: only the same
// line at the same position, size and colour reuses pixels.
type renderKey struct {
	line weak.Pointer[Line]
	w, h int
	x, y float64
	c    [4]uint32
}

// renderCacheBytes bounds the pixels kept for [Line.Render] and
// [Line.RenderInto] across the process.
const renderCacheBytes = 16 << 20

type renderCache struct {
	sync.Mutex
	lru[renderKey, []byte]
}

var renders = renderCache{lru: lru[renderKey, []byte]{max: renderCacheBytes}}

func colorKey(c color.Color) [4]uint32 {
	r, g, b, a := c.RGBA()
	return [4]uint32{r, g, b, a}
}

// copyPix copies tightly packed w × h RGBA pixels into dst.
func copyPix(dst *image.RGBA, pix []byte) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	for y := range h {
		i := dst.PixOffset(dst.Rect.Min.X, dst.Rect.Min.Y+y)
		copy(dst.Pix[i:i+4*w], pix[4*w*y:4*w*(y+1)])
	}
}

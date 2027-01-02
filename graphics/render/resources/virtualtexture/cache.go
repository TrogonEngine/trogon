// Package virtualtexture pages square sRGB images through a bounded physical
// atlas. The application supplies visibility in level-zero texels. The GPU
// resolves UVs through a page table, including fallback to coarser mips.
package virtualtexture

import (
	"cmp"
	"container/list"
	"errors"
	"fmt"
	"image"
	"math/bits"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Page identifies a tile at a mip. Each level halves both page counts.
type Page struct{ X, Y, Mip int }

// Source fills a square sRGB tile, including its one-texel border. Bounds
// are [-1,Tile+1) on both axes. Sample neighbours in the same mip for the
// border and clamp outer edges. Do not retain dst.
type Source func(p Page, dst *image.NRGBA) error

type Config struct {
	Tile  int // texels per page without the border
	Pages int // level-zero pages along each axis, a power of two
	Side  int // physical pages along each atlas axis, including the pinned root
	Read  Source
}

type slot struct {
	page  Page
	index int
}

type Cache struct {
	anisotropic             bool
	fadeFrames              uint8
	fading                  map[Page]uint8
	repeat                  bool
	flat                    bool // the packed detail has no normal map
	cfg                     Config
	root, selected          int
	scratch                 *image.NRGBA
	detailScratch           *image.NRGBA
	detail                  gfx.TextureData
	slotRevision            []uint64
	atlas, table            gfx.TextureData
	requests                []Page
	wanted                  map[Page]struct{}
	changes                 [64]image.Rectangle // recent page table edits for independent GPU bindings
	live                    map[Page]*list.Element
	failed                  map[Page]uint64 // the read that failed last, by the count of reads
	reads                   uint64
	lru                     list.List // most recently touched first, excludes the root
	revision, atlasRevision uint64
}

// New reads the coarsest mip synchronously so that no lookup ever misses.
// Use one goroutine per cache, including calls to its GPU binding.
func New(cfg Config) (*Cache, error) {
	if cfg.Tile < 1 || cfg.Tile > 2048 || cfg.Pages < 1 || cfg.Pages > 4096 || cfg.Pages&(cfg.Pages-1) != 0 ||
		cfg.Side < 2 || cfg.Side > 256 || cfg.Side*(cfg.Tile+2) > 8192 || cfg.Read == nil {
		return nil, fmt.Errorf("virtualtexture: invalid tile, page grid, atlas size or source")
	}
	c := &Cache{cfg: cfg, root: bits.Len(uint(cfg.Pages)) - 1, live: make(map[Page]*list.Element)}
	c.scratch = image.NewNRGBA(image.Rect(-1, -1, cfg.Tile+1, cfg.Tile+1))
	root := Page{Mip: c.root}
	if err := cfg.Read(root, c.scratch); err != nil {
		return nil, fmt.Errorf("virtualtexture: root: %w", err)
	}
	c.atlas = texture("virtual.atlas", cfg.Side*(cfg.Tile+2), gfx.FormatRGBA8UnormSRGB)
	c.table = texture("virtual.pages", cfg.Pages, gfx.FormatRGBA8Unorm)
	// Stack coarser page grids side by side in a half-height band.
	// Region uploads and the editable table still use just one mip.
	c.table.Height += uint32(cfg.Pages / 2)
	c.table.Mips[0] = make([]byte, 4*cfg.Pages*int(c.table.Height))
	c.slotRevision = make([]uint64, cfg.Side*cfg.Side)
	c.store(0)
	c.paint(root, slot{root, 0})
	return c, nil
}

func texture(label string, n int, f gfx.TextureFormat) gfx.TextureData {
	return gfx.TextureData{Label: label, Width: uint32(n), Height: uint32(n), Format: f, Mips: [][]byte{make([]byte, n*n*4)}}
}

// SetFiltering selects four-tap anisotropy for future bindings. A nonzero
// fade blends a newly loaded tile with its resident ancestor over that
// many successful updates, including updates with zero transfer budget.
func (c *Cache) SetFiltering(anisotropic bool, fadeFrames uint8) {
	c.anisotropic = anisotropic
	c.fadeFrames = fadeFrames
	if fadeFrames > 0 && c.fading == nil {
		c.fading = make(map[Page]uint8)
	}
}
func (c *Cache) advance() {
	for p, age := range c.fading {
		if int(age)+1 >= int(c.fadeFrames) {
			delete(c.fading, p)
		} else {
			c.fading[p] = age + 1
		}
		if p.Mip >= c.selected {
			c.paint(p, *c.live[p].Value.(*slot))
		}
	}
}
func (c *Cache) store(index int) {
	c.atlasRevision++
	c.slotRevision[index] = c.atlasRevision
	stride := c.scratch.Stride
	dst := (index/c.cfg.Side*int(c.atlas.Width) + index%c.cfg.Side) * stride
	for src := 0; src < len(c.scratch.Pix); src += stride {
		copy(c.atlas.Mips[0][dst:dst+stride], c.scratch.Pix[src:src+stride])
		if c.detailScratch != nil {
			copy(c.detail.Mips[0][dst:dst+stride], c.detailScratch.Pix[src:src+stride])
		}
		dst += int(c.atlas.Width) * 4
	}
}

// Paint a page's footprint in the level-zero table. When replacing a
// page with an ancestor, finer descendants still own their own cells.
func (c *Cache) paint(area Page, next slot) {
	for level := 0; level <= area.Mip; level++ {
		c.paintLevel(area, next, level)
	}
}

func (c *Cache) paintLevel(area Page, next slot, level int) {
	n := 1 << (area.Mip - level)
	r := image.Rect(area.X*n, area.Y*n, (area.X+1)*n, (area.Y+1)*n)
	if level > 0 {
		r = r.Add(image.Pt(c.cfg.Pages-2*(c.cfg.Pages>>level), c.cfg.Pages))
	}
	entry := [4]byte{byte(next.index % c.cfg.Side), byte(next.index / c.cfg.Side), byte(next.page.Mip), 255}
	if age, ok := c.fading[next.page]; ok && c.fadeFrames != 0 {
		entry[3] = byte(1 + 254*int(age)/int(c.fadeFrames))
	}
	changed := false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := c.table.Mips[0][4*(y*c.cfg.Pages+r.Min.X):]
		for x := range n {
			cell := row[4*x : 4*x+4]
			if next.page.Mip > area.Mip && int(cell[2]) != area.Mip || next.page.Mip == area.Mip && cell[3] != 0 && int(cell[2]) < area.Mip {
				continue
			}
			copy(cell, entry[:])
			changed = true
		}
	}
	if changed {
		c.changes[c.revision%uint64(len(c.changes))] = r
		c.revision++
	}
}

func (c *Cache) hide(p Page) {
	for mip := max(c.selected, p.Mip+1); mip < c.root; mip++ {
		parent := Page{p.X >> (mip - p.Mip), p.Y >> (mip - p.Mip), mip}
		if e := c.live[parent]; e != nil {
			c.paint(p, *e.Value.(*slot))
			return
		}
	}
	c.paint(p, slot{Page{Mip: c.root}, 0})
}

// A mip transition changes which cached pages can win a lookup, even
// with a zero read budget. Only touch pages crossing the cutoff.
func (c *Cache) selectMip(mip int) {
	old := c.selected
	c.selected = mip
	if mip > old {
		for p := range c.live {
			if p.Mip >= old && p.Mip < mip {
				c.hide(p)
			}
		}
	}
	for level := old - 1; level >= mip; level-- {
		for p, e := range c.live {
			if p.Mip == level {
				c.paint(p, *e.Value.(*slot))
			}
		}
	}
}

// Stats describes one Update. Pending excludes pages at finer levels than
// the chosen mip. Resident includes the pinned root.
type Stats struct{ Mip, Loaded, Evicted, Pending, Resident, Fading int }

// Update loads at most budget tiles for the visible rectangle.
func (c *Cache) Update(visible image.Rectangle, mip, budget int) (Stats, error) {
	return c.UpdateRegions([]image.Rectangle{visible}, mip, budget)
}

// UpdateRegions covers a union of nonempty level-zero texel rectangles
// with one shared read budget. Overlap counts once. The request coarsens
// until all visible tiles fit. Tiles whose read fails stay pending behind
// their coarser stand-in and are read again after the others. A failed read
// counts against the budget and evicts nothing. The errors return together.
func (c *Cache) UpdateRegions(visible []image.Rectangle, mip, budget int) (Stats, error) {
	return c.updateRegions(visible, mip, budget, false)
}

// UpdatePyramid uses remaining atlas capacity for progressively coarser
// ancestors of visible pages. Fine requests retain priority and the pinned
// root fills any gaps. The read budget covers every level together.
func (c *Cache) UpdatePyramid(visible []image.Rectangle, mip, budget int) (Stats, error) {
	return c.updateRegions(visible, mip, budget, true)
}

func (c *Cache) updateRegions(visible []image.Rectangle, mip, budget int, pyramid bool) (s Stats, err error) {
	n := c.cfg.Pages * c.cfg.Tile
	if len(visible) == 0 || mip < 0 || mip > c.root || budget < 0 {
		return s, fmt.Errorf("virtualtexture: invalid visibility, mip or budget")
	}
	for _, r := range visible {
		if r.Empty() || !r.In(image.Rect(0, 0, n, n)) {
			return s, fmt.Errorf("virtualtexture: invalid visible bounds")
		}
	}
	capacity := c.cfg.Side*c.cfg.Side - 1
	for mip < c.root && !c.collect(visible, mip, capacity) {
		mip++
	}
	return c.publish(mip, budget, pyramid)
}

func (c *Cache) publish(mip, budget int, pyramid bool) (s Stats, err error) {
	capacity := c.cfg.Side*c.cfg.Side - 1
	c.advance()
	c.selectMip(mip)
	s.Mip = mip
	defer func() { s.Resident = 1 + len(c.live); s.Fading = len(c.fading) }()
	if mip == c.root {
		return s, nil
	}
	if pyramid && len(c.requests) < capacity {
		if c.wanted == nil {
			c.wanted = make(map[Page]struct{})
		}
		clear(c.wanted)
		for _, p := range c.requests {
			c.wanted[p] = struct{}{}
		}
		for i := 0; i < len(c.requests) && len(c.requests) < capacity; i++ {
			p := c.requests[i]
			if p.Mip+1 >= c.root {
				continue
			}
			parent := Page{X: p.X / 2, Y: p.Y / 2, Mip: p.Mip + 1}
			if _, found := c.wanted[parent]; found {
				continue
			}
			c.wanted[parent] = struct{}{}
			c.requests = append(c.requests, parent)
		}
	}
	// Protect all visible pages across all views before selecting victims.
	for _, p := range c.requests {
		if e := c.live[p]; e != nil {
			c.lru.MoveToFront(e)
		} else {
			s.Pending++
		}
	}
	if len(c.failed) > capacity {
		clear(c.failed) // most of them are out of view
	}
	if len(c.failed) > 0 {
		slices.SortStableFunc(c.requests, func(a, b Page) int { return cmp.Compare(c.failed[a], c.failed[b]) })
	}
	var failures []error
	for _, p := range c.requests {
		if s.Loaded+len(failures) == budget || s.Pending == 0 {
			break
		}
		if c.live[p] != nil {
			continue
		}
		c.reads++
		if err := c.cfg.Read(p, c.scratch); err != nil {
			if c.failed == nil {
				c.failed = make(map[Page]uint64)
			}
			c.failed[p] = c.reads
			failures = append(failures, fmt.Errorf("virtualtexture: page %+v: %w", p, err))
			continue
		}
		delete(c.failed, p)
		// Read succeeded. Reuse the victim's node and its physical slot
		// together, keeping the LRU allocation-free once the atlas is full.
		var e *list.Element
		if len(c.live) == capacity {
			e = c.lru.Back()
			victim := e.Value.(*slot)
			delete(c.live, victim.page)
			delete(c.fading, victim.page)
			if victim.page.Mip >= mip {
				c.hide(victim.page)
			}
			c.lru.MoveToFront(e)
			s.Evicted++
		} else {
			e = c.lru.PushFront(&slot{index: len(c.live) + 1})
		}
		page := e.Value.(*slot)
		page.page = p
		c.store(page.index)
		c.live[p] = e
		if c.fadeFrames != 0 {
			c.fading[p] = 0
		}
		c.paint(p, *page)
		s.Loaded++
		s.Pending--
	}
	return s, errors.Join(failures...)
}

// Bound temporary storage by the atlas capacity, even for a full view
// of a 4096 by 4096 page grid.
func (c *Cache) collect(visible []image.Rectangle, mip, capacity int) bool {
	c.requests = c.requests[:0]
	multi := len(visible) > 1
	if multi {
		if c.wanted == nil {
			c.wanted = make(map[Page]struct{})
		}
		clear(c.wanted)
	}
	size := c.cfg.Tile << mip
	for _, r := range visible {
		x0, y0 := r.Min.X/size, r.Min.Y/size
		x1, y1 := (r.Max.X-1)/size+1, (r.Max.Y-1)/size+1
		if (x1-x0)*(y1-y0) > capacity {
			return false
		}
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				p := Page{x, y, mip}
				if multi {
					if _, seen := c.wanted[p]; seen {
						continue
					}
					if len(c.requests) == capacity {
						return false
					}
					c.wanted[p] = struct{}{}
				}
				c.requests = append(c.requests, p)
			}
		}
	}
	if multi {
		// Placement and view iteration order must not change upload priority.
		slices.SortFunc(c.requests, func(a, b Page) int {
			if a.Y != b.Y {
				return a.Y - b.Y
			}
			return a.X - b.X
		})
	}
	return true
}

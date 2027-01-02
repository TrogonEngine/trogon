package virtualtexture

import (
	"fmt"
	"image"
	"slices"
)

// UpdateFeedback merges visible mip footprints with optional predicted
// level-zero rectangles. Coarsen only the finest requests to fit the atlas.
func (c *Cache) UpdateFeedback(footprints []Page, regions []image.Rectangle, budget int) (Stats, error) {
	n := c.cfg.Tile * c.cfg.Pages
	for _, r := range regions {
		if r.Empty() || !r.In(image.Rect(0, 0, n, n)) {
			return Stats{}, fmt.Errorf("virtualtexture: invalid forecast")
		}
	}
	if budget < 0 {
		return Stats{}, fmt.Errorf("virtualtexture: invalid transfer budget")
	}
	mip := c.mergeRequests(footprints, regions)
	if mip < 0 {
		return Stats{}, fmt.Errorf("virtualtexture: invalid footprint")
	}
	return c.publish(mip, budget, true)
}

func (c *Cache) mergeRequests(footprints []Page, regions []image.Rectangle) int {
	capacity := c.cfg.Side*c.cfg.Side - 1
	for _, p := range footprints {
		if p.Mip < 0 || p.Mip > c.root || p.X < 0 || p.Y < 0 || max(p.X, p.Y) >= c.cfg.Pages>>p.Mip {
			return -1
		}
	}
	for mip := 0; mip < c.root; mip++ {
		if !c.collect(regions, mip, capacity) {
			continue
		}
		if len(footprints) == 0 {
			return mip
		}
		if c.wanted == nil {
			c.wanted = make(map[Page]struct{})
		}
		clear(c.wanted)
		for _, p := range c.requests {
			c.wanted[p] = struct{}{}
		}
		for _, p := range footprints {
			if p.Mip == c.root {
				continue
			}
			if p.Mip < mip {
				p = Page{p.X >> (mip - p.Mip), p.Y >> (mip - p.Mip), mip}
			}
			if _, ok := c.wanted[p]; ok {
				continue
			}
			c.wanted[p] = struct{}{}
			c.requests = append(c.requests, p)
			if len(c.requests) > capacity {
				break
			}
		}
		if len(c.requests) <= capacity {
			slices.SortFunc(c.requests, func(a, b Page) int {
				if a.Mip != b.Mip {
					return a.Mip - b.Mip
				}
				if a.Y != b.Y {
					return a.Y - b.Y
				}
				return a.X - b.X
			})
			return mip
		}
	}
	return c.root
}

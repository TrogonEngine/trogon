package virtualtexture

import "image"

// TileBytes counts both atlas payloads, including the filter border.
func (c *Cache) TileBytes() int {
	bytes := 4 * (c.cfg.Tile + 2) * (c.cfg.Tile + 2)
	if c.detailScratch != nil {
		bytes *= 2
	}
	return bytes
}

// TileDemand estimates the source texels improved by the next upload and
// counts missing tiles at the finest level that fits. It changes no
// residency, LRU state or transition ages.
func (c *Cache) TileDemand(regions []image.Rectangle) (float64, int) {
	return c.FeedbackDemand(nil, regions)
}

// FeedbackDemand includes independently selected mip levels for each fragment.
func (c *Cache) FeedbackDemand(footprints []Page, regions []image.Rectangle) (float64, int) {
	mip := c.mergeRequests(footprints, regions)
	if mip < 0 || mip >= c.root {
		return 0, 0
	}
	missing := 0
	value := 0.0
	for _, page := range c.requests {
		if c.live[page] != nil {
			continue
		}
		missing++
		ancestor := page
		for ancestor.Mip < c.root {
			ancestor = Page{ancestor.X / 2, ancestor.Y / 2, ancestor.Mip + 1}
			if c.live[ancestor] != nil {
				break
			}
		}
		ratio := 1 << uint(2*(ancestor.Mip-page.Mip))
		value = max(value, float64(c.cfg.Tile*c.cfg.Tile)*(1-1/float64(ratio)))
	}
	return value, missing
}

package virtualtexture

import (
	"errors"
	"image"
	"image/color"
	"math"
)

// Projection stores the highest writer at each texel in a square XZ region.
// Write and sample on the cache's owner goroutine. Rebuild the cache after
// changing the projection so previously resident pages cannot go stale.
type Projection struct {
	x, z, size float32
	pixels     *image.NRGBA
	heights    []float32
}

func NewProjection(x, z, size float32, resolution int) (*Projection, error) {
	if resolution < 1 || resolution > 4096 || !(size > 0) || !finite(x+z+size) {
		return nil, errors.New("invalid projection region or resolution")
	}
	p := &Projection{x, z, size, image.NewNRGBA(image.Rect(0, 0, resolution, resolution)), make([]float32, resolution*resolution)}
	p.Clear()
	return p, nil
}

func finite(x float32) bool { return x >= -math.MaxFloat32 && x <= math.MaxFloat32 }

func (p *Projection) Clear() {
	clear(p.pixels.Pix)
	for i := range p.heights {
		p.heights[i] = -math.MaxFloat32
	}
}

// Rasterize visits covered pixel centres with barycentric weights. Both
// winding orders are accepted, including shared edges on both triangles.
func Rasterize(bounds image.Rectangle, v [3][2]float32, visit func(x, y int, w [3]float32)) {
	a, b, c := v[0], v[1], v[2]
	det := (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
	if det == 0 || !finite(det) {
		return
	}
	x0 := int(max(float32(bounds.Min.X), min(a[0], b[0], c[0])))
	y0 := int(max(float32(bounds.Min.Y), min(a[1], b[1], c[1])))
	x1 := int(min(float32(bounds.Max.X), max(a[0], b[0], c[0])+1))
	y1 := int(min(float32(bounds.Max.Y), max(a[1], b[1], c[1])+1))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			dx, dy := float32(x)+.5-a[0], float32(y)+.5-a[1]
			u, v := (dx*(c[1]-a[1])-dy*(c[0]-a[0]))/det, (dy*(b[0]-a[0])-dx*(b[1]-a[1]))/det
			if u >= 0 && v >= 0 && u+v <= 1 {
				visit(x, y, [3]float32{1 - u - v, u, v})
			}
		}
	}
}

// Write shades a world-space triangle. Shade receives the barycentric
// weights, allowing a writer to interpolate UVs and sample its live mask.
func (p *Projection) Write(vertices [3][3]float32, shade func([3]float32) color.NRGBA) {
	n := p.pixels.Rect.Dx()
	var screen [3][2]float32
	for i, v := range vertices {
		screen[i] = [2]float32{(v[0] - p.x) / p.size * float32(n), (v[2] - p.z) / p.size * float32(n)}
	}
	Rasterize(p.pixels.Rect, screen, func(x, y int, w [3]float32) {
		h := vertices[0][1]*w[0] + vertices[1][1]*w[1] + vertices[2][1]*w[2]
		i := y*n + x
		if h >= p.heights[i] && finite(h) {
			if c := shade(w); c.A > 0 {
				p.pixels.SetNRGBA(x, y, c)
				p.heights[i] = h
			}
		}
	})
}

// Sample returns surface colour, world Y and coverage, for instance at the
// foot of a prop. Empty space and locations outside the region are misses.
func (p *Projection) Sample(x, z float32) (color.NRGBA, float32, bool) {
	n := p.pixels.Rect.Dx()
	u, v := (x-p.x)/p.size, (z-p.z)/p.size
	if !(u >= 0 && u < 1 && v >= 0 && v < 1) {
		return color.NRGBA{}, 0, false
	}
	i, j := int(u*float32(n)), int(v*float32(n))
	c := p.pixels.NRGBAAt(i, j)
	if c.A == 0 {
		return c, 0, false
	}
	return c, p.heights[j*n+i], true
}

// Read implements Source for a cache whose Tile*Pages equals resolution.
// Filter premultiplied samples to preserve colour at cutout edges.
func (p *Projection) Read(page Page, dst *image.NRGBA) error {
	n, tile := p.pixels.Rect.Dx(), dst.Rect.Dx()-2
	if tile < 1 || page.Mip < 0 || page.Mip > 12 || n%tile != 0 || n/tile < 1<<page.Mip || n%(tile<<page.Mip) != 0 {
		return errors.New("page does not fit projection")
	}
	step := 1 << page.Mip
	for y := -1; y <= tile; y++ {
		for x := -1; x <= tile; x++ {
			sx, sy := min(n-step, max(0, (page.X*tile+x)*step)), min(n-step, max(0, (page.Y*tile+y)*step))
			var r, g, b, a uint64
			for j := sy; j < sy+step; j++ {
				for i := sx; i < sx+step; i++ {
					c := p.pixels.NRGBAAt(i, j)
					w := uint64(c.A)
					r += uint64(c.R) * w
					g += uint64(c.G) * w
					b += uint64(c.B) * w
					a += w
				}
			}
			den := max(1, a)
			dst.SetNRGBA(x, y, color.NRGBA{uint8(r / den), uint8(g / den), uint8(b / den), uint8(a / uint64(step*step))})
		}
	}
	return nil
}

package textfx

import (
	"image"
	"math"
)

// facet is the surface at a place in the letters.
type facet struct{ dist, slopeX, slopeY float32 }

// places are where a pixel looks at the surface: no two of them are on the same
// line, so that an edge in any direction gets smooth.
var places = [4][2]float32{{-0.125, -0.375}, {0.375, -0.125}, {-0.375, 0.125}, {0.125, 0.375}}

// facets looks at the surface at each of the places in a pixel. At a fold they
// are on different sides.
func (f *field) facets(x, y int, out *[4]facet) {
	i := y*f.w + x
	own := facet{f.dist[i], f.slopeX[i], f.slopeY[i]}
	if f.hard {
		*out = [4]facet{own, own, own, own}
		return
	}
	around := [4]int{i - 1, i + 1, i - f.w, i + f.w}
	fold := false
	if x > 0 && y > 0 && x < f.w-1 && y < f.h-1 {
		for _, j := range around {
			fold = fold || own.slopeX*f.slopeX[j]+own.slopeY*f.slopeY[j] < 0.95
		}
	}
	for k, at := range places {
		out[k] = own
		if !fold {
			out[k].dist += at[0]*own.slopeX + at[1]*own.slopeY
			continue
		}
		px, py := float32(x)+at[0], float32(y)+at[1]
		best, side := f.edges[f.edge[i]].distance(px, py), i
		for _, j := range around {
			if d := f.edges[f.edge[j]].distance(px, py); d < best {
				best, side = d, j
			}
		}
		out[k] = facet{float32(math.Sqrt(float64(best))), f.slopeX[side], f.slopeY[side]}
		if own.dist < 0 {
			out[k].dist = -out[k].dist
		}
	}
}

// relief is the shape of a bevel: how steep it is at a distance from the edge.
type relief struct {
	depth, round float32
	side         float32 // -1 for a sunken bevel
	edge         float32 // pixels from its inner end to the flat top
}

// at returns how steep the bevel is, and how much of the place is on it.
func (r *relief) at(dist float32) (steep, part float32) {
	left := 1 - min(max(dist/r.depth, 0), 1)
	arc := left / float32(math.Sqrt(float64(1-left*left+0.04)))
	part = min(max((r.depth-dist)/r.edge+0.5, 0), 1)
	return lerp(1, arc, r.round) * r.side, part
}

// rough is a pixel that mirrors several places at once, as those of a fold do.
type rough struct {
	x  int32
	at [4]float32
}

func (p *plan) bevel(r *Renderer, e Bevel) step {
	f, n := p.field, p.field.w*p.field.h
	key := layerKey{
		kind: bevelLayer, a: [2]float32{e.Depth * p.scale, e.Round}, b: [2]float32{e.Light, e.Elevation},
		c: [2]float32{e.Shine, e.Soft * p.scale},
	}
	mirror := len(e.Mirror.Colors) > 0
	planes := 2
	if mirror {
		planes = 3
		key.d[1] = 1
	}
	if e.Sunken {
		key.d[0] = 1
	}
	data, folds := r.foldedLayer(key, planes*n, func(data []float32) [][]rough { return p.carve(r, e, data, mirror) })
	bright, dark := premultiply(e.Highlight), premultiply(e.Shade)
	s := p.shader(Paint{Colors: e.Mirror.Colors, Stops: e.Mirror.Stops, Speed: e.Mirror.Speed, Kind: Contour}, false)
	return func(c *canvas, y int) {
		up, down := data[y*f.w:(y+1)*f.w], data[n+y*f.w:n+(y+1)*f.w]
		if mirror {
			p.mirror(c, y, &s, data[2*n+y*f.w:2*n+(y+1)*f.w], folds[y])
		}
		for _, sp := range f.spans[y] {
			for x := sp.from; x < sp.to; x++ {
				if v := down[x]; v > 0 {
					c.face[x].over(&dark, v)
				}
				if v := up[x]; v > 0 {
					c.face[x].light(&bright, v)
				}
			}
		}
	}
}

// mirror paints what row y shows of the world around it.
func (p *plan) mirror(c *canvas, y int, s *shader, at []float32, folds []rough) {
	for _, sp := range p.field.spans[y] {
		for x := sp.from; x < sp.to; x++ {
			if len(folds) > 0 && int(folds[0].x) < x {
				folds = folds[1:]
			}
			if s.solid || len(folds) == 0 || int(folds[0].x) != x {
				c.face[x].over(s.color4(at[x]), 1)
				continue
			}
			var mix pixel
			for _, v := range folds[0].at {
				mix.add(s.at(v), 0.25)
			}
			c.face[x].over(&mix, 1)
		}
	}
}

// carve works out the light on a bevel and what it mirrors, for every pixel.
func (p *plan) carve(r *Renderer, e Bevel, data []float32, mirror bool) [][]rough { //nolint:gocognit // a loop over pixels, where calls cost too much
	f, n := p.field, p.field.w*p.field.h
	shape := relief{depth: e.Depth * p.scale, round: e.Round, side: 1, edge: 0.5}
	if e.Sunken {
		shape.side = -1
	}
	if f.hard {
		shape.edge = 1e-3
	}
	light, world := newLamp(e), p.newWorld(e)
	var softX, softY []float32
	sigma := e.Soft * p.scale / 2
	soft := sigma >= 0.2
	f.addSlopes(r, soft)
	if soft {
		softX, softY = r.floats(n), r.floats(n)
		defer r.free(softX)
		defer r.free(softY)
		f.soften(r, &shape, sigma, softX, softY)
	}
	folds := make([][]rough, f.h)
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		var at [4]facet
		for y := from; y < to; y++ {
			for _, sp := range f.spans[y] {
				for x := sp.from; x < sp.to; x++ {
					i := y*f.w + x
					if softX == nil {
						f.facets(x, y, &at)
					}
					var up, down float32
					var seen [4]float32
					for k, a := range at {
						var gx, gy float32
						part := float32(1)
						if softX != nil {
							px, py := float32(x)+places[k][0], float32(y)+places[k][1]
							gx, gy = f.sample(softX, px, py), f.sample(softY, px, py)
						} else {
							gx, part = shape.at(a.dist)
							gx, gy = gx*a.slopeX, gx*a.slopeY
						}
						if part > 0 {
							u, d := light.on(gx, gy)
							up, down = up+u*part, down+d*part
						}
						if mirror {
							if part < 0.5 {
								gx, gy = 0, 0
							}
							seen[k] = world.seen(gx, gy, x, y)
						}
					}
					data[i], data[n+i] = up/4, down/4
					if !mirror {
						continue
					}
					data[2*n+i] = (seen[0] + seen[1] + seen[2] + seen[3]) / 4
					if max(seen[0], seen[1], seen[2], seen[3])-min(seen[0], seen[1], seen[2], seen[3]) > 0.03 {
						folds[y] = append(folds[y], rough{int32(x), seen}) //nolint:gosec // a field is far smaller
					}
				}
			}
		}
	})
	return folds
}

// soften writes the slopes of the bevel with a blur, which rounds its folds.
func (f *field) soften(r *Renderer, shape *relief, sigma float32, softX, softY []float32) {
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		for i := from * f.w; i < to*f.w; i++ {
			steep, part := shape.at(f.dist[i])
			softX[i], softY[i] = steep*part*f.slopeX[i], steep*part*f.slopeY[i]
		}
	})
	tmp := r.floats(len(softX))
	defer r.free(tmp)
	const above = 8 // the filter takes nothing below zero
	for _, plane := range [2][]float32{softX, softY} {
		for i := range plane {
			plane[i] += above
		}
		blurWith(parallel, plane, tmp, f.w, f.h, sigma)
		for i := range plane {
			plane[i] -= above
		}
	}
}

// world is what polished letters mirror.
type world struct {
	upX, upY float32
	lines    []line // of each letter
	field    *field
}

// line is where a line of text stands.
type line struct{ middle, half float32 }

func (p *plan) newWorld(e Bevel) world {
	// The sky is above, and a little towards the light.
	x, y := direction(e.Light)
	x, y = x*0.35, y*0.35-1
	n := float32(math.Sqrt(float64(x*x + y*y)))
	w := world{upX: x / n, upY: y / n, field: p.field}
	lines := map[int]image.Rectangle{}
	for _, g := range p.letters.glyphs {
		lines[g.line] = lines[g.line].Union(g.ink)
	}
	for _, g := range p.letters.glyphs {
		ink := lines[g.line]
		w.lines = append(w.lines, line{float32(ink.Min.Y+ink.Max.Y) / 2, float32(max(ink.Dy(), 1)) / 2})
	}
	return w
}

// seen returns what a place mirrors that rises by gx, gy for a pixel.
func (w *world) seen(gx, gy float32, x, y int) float32 {
	// The front is a little round from top to bottom, so that it also shows
	// more than one color.
	const bulge = 0.3
	f := w.field
	l := &w.lines[f.near[y*f.w+x]]
	down := min(max((float32(f.rect.Min.Y+y)+0.5-l.middle)/l.half, -1.5), 1.5) * bulge
	nx, ny := -gx-w.upX*down, -gy-w.upY*down
	k := 2 / (nx*nx + ny*ny + 1)
	up := (nx*w.upX + ny*w.upY) * k
	return min(max(0.5-0.5*up, 0), 1)
}

// lamp is the light on a bevel.
type lamp struct {
	x, y, z float32 // to the light
	half    [3]float32
	shine   float32
	power   float64
	flat    float32 // the bright spot on a flat surface
}

func newLamp(e Bevel) lamp {
	x, y := direction(e.Light)
	out, up := direction(e.Elevation)
	l := lamp{x: x * out, y: y * out, z: up, shine: e.Shine}
	// Halfway between the light and the eye, which is above the text.
	n := float32(math.Sqrt(float64(l.x*l.x + l.y*l.y + (l.z+1)*(l.z+1))))
	l.half = [3]float32{l.x / n, l.y / n, (l.z + 1) / n}
	l.power = 6 * math.Pow(16, float64(e.Shine))
	l.flat = float32(math.Pow(float64(l.half[2]), l.power))
	return l
}

// on returns how much light and shadow falls on a place that rises by gx, gy
// for a pixel. A flat surface has none of both.
func (l *lamp) on(gx, gy float32) (bright, dark float32) {
	const ambient = 0.2
	n := 1 / float32(math.Sqrt(float64(gx*gx+gy*gy+1)))
	x, y := -gx*n, -gy*n
	diffuse := max(x*l.x+y*l.y+n*l.z, 0) - l.z
	if diffuse > 0 {
		bright = 0.75 * diffuse / max(1-l.z, 0.15)
	} else {
		dark = (1 - ambient) * -diffuse / max(l.z, 0.15)
	}
	if spot := x*l.half[0] + y*l.half[1] + n*l.half[2]; l.shine > 0 && spot > l.half[2] {
		bright += l.shine * (float32(math.Pow(float64(spot), l.power)) - l.flat) / max(1-l.flat, 0.05)
	}
	return min(bright, 1), min(dark, 1)
}

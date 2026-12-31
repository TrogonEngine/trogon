package scene3d

import (
	"errors"
	"slices"
	"sort"
)

// Variable fonts often overlap strokes, even within a single glyph.
// Split bands at crossings so their left-to-right edge order is stable.
// Unlike polygon extrusion, font outlines use the nonzero winding rule.
func (g *Geometry) glyphBands(edges []edge2, ys []float32, depth float32) error {
	limit := errors.New("scene3d: excessive glyph complexity")
	for i, a := range edges {
		if a.a[1] == a.b[1] {
			continue
		}
		for _, b := range edges[:i] {
			lo := max(min(a.a[1], a.b[1]), min(b.a[1], b.b[1]))
			hi := min(max(a.a[1], a.b[1]), max(b.a[1], b.b[1]))
			if lo >= hi {
				continue
			}
			dx, dy := a.at(lo)-b.at(lo), a.at(hi)-b.at(hi)
			if (dx < 0 && dy > 0) || (dx > 0 && dy < 0) {
				if len(ys) >= 16384 {
					return limit
				}
				ys = append(ys, lo+(hi-lo)*(dx/(dx-dy)))
			}
		}
	}
	slices.Sort(ys)
	ys = slices.Compact(ys)
	type side struct {
		bottom, top float32
		delta       int
	}
	var active []side
	var prev, bottom, top []float32
	for j := 1; j < len(ys); j++ {
		lo, hi := ys[j-1], ys[j]
		active = active[:0]
		for _, e := range edges {
			if min(e.a[1], e.b[1]) > lo || max(e.a[1], e.b[1]) < hi {
				continue
			}
			delta := 1
			if e.b[1] < e.a[1] {
				delta = -1
			}
			active = append(active, side{e.at(lo), e.at(hi), delta})
		}
		if g.VertexCount()+len(active)*16+len(prev)*4 > 2_000_000 {
			return limit
		}
		sort.Slice(active, func(i, j int) bool {
			a, b := active[i], active[j]
			return float64(a.bottom)+float64(a.top) < float64(b.bottom)+float64(b.top)
		})
		bottom, top = bottom[:0], top[:0]
		winding := 0
		var left side
		for i := 0; i < len(active); {
			right := active[i]
			before := winding
			// Coincident edges must change the winding as a group.
			for i < len(active) && active[i].bottom == right.bottom && active[i].top == right.top {
				winding += active[i].delta
				i++
			}
			if before == 0 && winding != 0 {
				left = right
			}
			if before == 0 || winding != 0 {
				continue
			}
			// At a crossing, rounding Y can invert a pair by a few ulps.
			if left.bottom > right.bottom {
				left.bottom = right.bottom
			}
			if left.top > right.top {
				left.top = right.top
			}
			a, b := Vec2{left.bottom, lo}, Vec2{right.bottom, lo}
			c, d := Vec2{right.top, hi}, Vec2{left.top, hi}
			g.capTriangle(a, b, c, depth)
			g.capTriangle(a, c, d, depth)
			g.outlineWall(d, a, depth)
			g.outlineWall(b, c, depth)
			bottom = append(bottom, a[0], b[0])
			top = append(top, d[0], c[0])
		}
		g.glyphSeam(prev, bottom, lo, depth)
		prev, top = top, prev
	}
	g.glyphSeam(prev, nil, ys[len(ys)-1], depth)
	return nil
}

// Two adjacent bands share a horizontal wall only where exactly one
// band is filled. Merge their sorted interval endpoints in linear time.
func (g *Geometry) glyphSeam(below, above []float32, y, depth float32) {
	var last float32
	for i, j := 0, 0; i < len(below) || j < len(above); {
		lower := j == len(above) || i < len(below) && below[i] <= above[j]
		var x float32
		if lower {
			x = below[i]
		} else {
			x = above[j]
		}
		if i%2 != j%2 && x > last {
			a, b := Vec2{last, y}, Vec2{x, y}
			if i%2 != 0 {
				a, b = b, a
			}
			g.outlineWall(a, b, depth)
		}
		if lower {
			i++
		} else {
			j++
		}
		last = x
	}
}

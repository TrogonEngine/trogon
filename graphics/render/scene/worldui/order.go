package worldui

import (
	"cmp"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// sorter orders the panels of a view. It keeps its memory between frames.
type sorter struct {
	outlines []outline
	behind   []int  // for each panel, how many that it covers are still to draw
	covers   []bool // covers[i*n+j]: panel i is in front of panel j
	sorted   []*Panel
}

// outline is a panel in clip space, as x, y, z and w.
type outline struct {
	corners [5]corner // cut at the near plane
	n       int       // 0 for a panel that has no pixels
	// depth gives the plane's z at x, y and w, all of clip space.
	depth  [3]float64
	lo, hi [2]float64 // bounds after the division by w
	turn   float64    // the sense in which the corners go round
}

type corner = [4]float64

// backToFront sorts panels so that each comes after those it covers in v.
// Centres alone do not tell: that of a long wall can be nearer than a sign in
// front of its far end. Where panels cover each other in a ring, the one with
// the farthest centre comes first.
func (s *sorter) backToFront(panels []*Panel, v *gfx.View) {
	z := v.View.Row(2) // the camera looks down -Z
	slices.SortStableFunc(panels, func(a, b *Panel) int {
		return cmp.Compare(z.Dot(a.Center.Vec4(1)), z.Dot(b.Center.Vec4(1)))
	})
	n := len(panels)
	if n < 2 {
		return
	}
	m := v.Proj.Mul4(v.View)
	s.outlines = s.outlines[:0]
	for _, pl := range panels {
		s.outlines = append(s.outlines, pl.outline(&m))
	}
	s.behind = append(s.behind[:0], make([]int, n)...)
	s.covers = append(s.covers[:0], make([]bool, n*n)...)
	for i := range n {
		for j := range i {
			switch d := s.outlines[i].before(&s.outlines[j]); {
			case d > 0:
				s.covers[i*n+j] = true
				s.behind[i]++
			case d < 0:
				s.covers[j*n+i] = true
				s.behind[j]++
			}
		}
	}
	s.sorted = s.sorted[:0]
	for len(s.sorted) < n {
		next := slices.Index(s.behind, 0)
		if next < 0 {
			next = slices.IndexFunc(s.behind, func(left int) bool { return left > 0 })
		}
		s.behind[next] = -1 // drawn
		s.sorted = append(s.sorted, panels[next])
		for i := range n {
			if s.covers[i*n+next] && s.behind[i] > 0 {
				s.behind[i]--
			}
		}
	}
	copy(panels, s.sorted)
	clear(s.sorted)
}

func (pl *Panel) outline(m *mgl32.Mat4) outline {
	var o outline
	clip := func(p mgl32.Vec3, w float32) corner {
		c := m.Mul4x1(p.Vec4(w))
		return corner{float64(c[0]), float64(c[1]), float64(c[2]), float64(c[3])}
	}
	c, r, u := clip(pl.Center, 1), clip(pl.Right, 0), clip(pl.Up, 0)
	// The plane is the points c + a r + b u. Solve for z as a sum of x, y
	// and w, which the three vectors have in common.
	cr, uc, ru := cross(c, r), cross(u, c), cross(r, u)
	det := dot(ru, c)
	if math.Abs(det) < 1e-12 {
		return o // edge-on
	}
	for k := range 3 {
		o.depth[k] = (c[2]*ru[k] + r[2]*uc[k] + u[2]*cr[k]) / det
	}
	var quad [4]corner
	for k, at := range [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		for i := range 4 {
			quad[k][i] = c[i] + at[0]*r[i] + at[1]*u[i]
		}
	}
	o.n = cut(o.corners[:0], quad[:], func(p corner) float64 { return p[3] - p[2] })
	if o.n < 3 {
		o.n = 0
		return o
	}
	o.lo, o.hi = [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range o.corners[:o.n] {
		if p[3] <= 0 {
			o.n = 0
			return o
		}
		for k := range 2 {
			o.lo[k], o.hi[k] = min(o.lo[k], p[k]/p[3]), max(o.hi[k], p[k]/p[3])
		}
	}
	o.turn = math.Copysign(1, det)
	return o
}

// before is above 0 if o is nearer than q where they overlap in the view, below
// 0 if it is farther, and 0 if they do not overlap or lie in one plane.
func (o *outline) before(q *outline) float64 {
	if o.n == 0 || q.n == 0 || o.lo[0] >= q.hi[0] || q.lo[0] >= o.hi[0] || o.lo[1] >= q.hi[1] || q.lo[1] >= o.hi[1] {
		return 0
	}
	// Cut o at the sides of q. Two convex outlines of 5 corners have at most
	// 10 in common.
	var a, b [10]corner
	part := append(a[:0], o.corners[:o.n]...)
	spare := b[:0]
	for i := range q.n {
		side := cross(q.corners[i], q.corners[(i+1)%q.n])
		n := cut(spare, part, func(p corner) float64 { return q.turn * dot(side, p) })
		if n < 3 {
			return 0
		}
		part, spare = spare[:n], part[:0]
	}
	// The corner where the two are farthest apart tells, in reverse Z.
	most := 0.0
	for _, p := range part {
		d := (p[2] - (q.depth[0]*p[0] + q.depth[1]*p[1] + q.depth[2]*p[3])) / p[3]
		// A smaller part of the depth is only rounding.
		if math.Abs(d) > math.Abs(most) && math.Abs(d) > 1e-5*math.Abs(p[2]/p[3]) {
			most = d
		}
	}
	return most
}

// cut appends to dst the part of a convex outline where inside is above 0, and
// returns how many corners it has.
func cut(dst, outline []corner, inside func(corner) float64) int {
	last := outline[len(outline)-1]
	was := inside(last)
	for _, p := range outline {
		is := inside(p)
		if (was > 0) != (is > 0) {
			t := was / (was - is)
			var at corner
			for k := range at {
				at[k] = last[k] + t*(p[k]-last[k])
			}
			dst = append(dst, at)
		}
		if is > 0 {
			dst = append(dst, p)
		}
		last, was = p, is
	}
	return len(dst)
}

// cross and dot take x, y and w.
func cross(a, b corner) [3]float64 {
	return [3]float64{a[1]*b[3] - a[3]*b[1], a[3]*b[0] - a[0]*b[3], a[0]*b[1] - a[1]*b[0]}
}

func dot(a [3]float64, b corner) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[3] }

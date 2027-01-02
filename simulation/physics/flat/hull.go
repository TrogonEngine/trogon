//god3:sim

package flat

import "math"

// hull is a shape rotated but not moved: its points are relative to its
// position, so moving it costs nothing. Points run counterclockwise; edge
// i goes from point i to the next and has the outward normal m[i]. A
// segment is two edges back to back, a point has none.
type hull struct {
	n        int
	r        float64
	v, m     [MaxVertices]vec
	lo, hi   vec // bounds, radius included
	up, down int // the first edge by angle, of the hull and of its mirror image
}

func (h *hull) place(s *Shape, rot rotation) {
	h.n, h.r = int(s.n), float64(s.radius)
	for i := range h.n {
		h.v[i] = rot.apply(wide(s.v[i]))
	}
	h.lo, h.hi = h.v[0], h.v[0]
	for i := range h.n {
		h.lo, h.hi = vmin(h.lo, h.v[i]), vmax(h.hi, h.v[i])
	}
	h.lo, h.hi = sub(h.lo, vec{h.r, h.r}), add(h.hi, vec{h.r, h.r})
	h.up, h.down = 0, 0
	if h.n == 1 {
		return
	}
	for i := range h.n {
		// From the unrotated points, so that a box keeps exact axes.
		e, _ := normalize(sub(wide(s.v[(i+1)%h.n]), wide(s.v[i])))
		h.m[i] = rot.apply(vec{e[1], -e[0]})
	}
	if h.n == 2 {
		h.m[1] = neg(h.m[0])
	}
	for i := range h.n {
		p := (i + h.n - 1) % h.n
		if upper(h.m[i]) && !upper(h.m[p]) {
			h.up = i
		}
		if upper(neg(h.m[i])) && !upper(neg(h.m[p])) {
			h.down = i
		}
	}
}

// upper reports whether a direction's angle is in [0, pi).
func upper(n vec) bool { return n[1] > 0 || (n[1] == 0 && n[0] > 0) }

// reach is the distance from the hull's position to its farthest point.
func (h *hull) reach() float64 {
	r := 0.0
	for i := range h.n {
		r = max(r, length(h.v[i]))
	}
	return r + h.r
}

// poly is the Minkowski difference of two placed hulls: the positions of
// the second, relative to where it is, at which they touch. It turns
// convex against convex into a point against a rounded polygon, which has
// an exact distance and an exact cast.
type poly struct {
	n    int
	r    float64
	v, m [2 * MaxVertices]vec
}

// between sets p for hull b at bp and the moving hull a at ap: p holds the
// displacements of a that make it touch b. Normals point from b to a.
func (p *poly) between(b *hull, bp vec, a *hull, ap vec) {
	off := sub(bp, ap)
	p.r = b.r + a.r
	nb, na := b.n, a.n
	if nb == 1 {
		nb = 0
	}
	if na == 1 {
		na = 0
	}
	// Merge the edges of b and of a's mirror image by angle.
	i, j, k := b.up, a.down, 0
	for ci, cj := 0, 0; ci < nb || cj < na; k++ {
		p.v[k] = add(off, sub(b.v[i], a.v[j]))
		takeB, takeA := ci < nb, cj < na
		if takeB && takeA {
			mb, ma := b.m[i], neg(a.m[j])
			if ub, ua := upper(mb), upper(ma); ub != ua {
				takeB, takeA = ub, ua
			} else {
				c := cross(mb, ma)
				takeB, takeA = c >= 0, c <= 0
			}
		}
		if takeA {
			p.m[k] = neg(a.m[j])
			cj++
			if j++; j == a.n {
				j = 0
			}
		}
		if takeB {
			p.m[k] = b.m[i]
			ci++
			if i++; i == b.n {
				i = 0
			}
		}
	}
	if k == 0 {
		p.v[0], k = add(off, sub(b.v[0], a.v[0])), 1
	}
	p.n = k
}

func (p *poly) next(i int) vec {
	if i++; i == p.n {
		i = 0
	}
	return p.v[i]
}

// separation returns the distance between the two hulls, negative when
// they overlap, and the direction that parts them soonest.
func (p *poly) separation() (float64, vec) {
	corner := func(v, flat vec) (float64, vec) {
		d := length(v)
		if d < 1e-12 {
			return -p.r, flat
		}
		return d - p.r, vec{-v[0] / d, -v[1] / d}
	}
	if p.n == 1 {
		return corner(p.v[0], vec{0, 1})
	}
	best, bi := math.Inf(-1), 0
	for i := range p.n {
		if s := -dot(p.m[i], p.v[i]); s > best {
			best, bi = s, i
		}
	}
	if best <= 0 && p.n > 2 {
		return best - p.r, p.m[bi]
	}
	a, b := p.v[bi], p.next(bi)
	e := sub(b, a)
	switch u := -dot(a, e); {
	case u <= 0:
		return corner(a, p.m[bi])
	case u >= dot(e, e):
		return corner(b, p.m[bi])
	}
	return best - p.r, p.m[bi]
}

// impact is the result of a cast.
type impact struct {
	t      float64
	n      vec
	deep   float64 // when it is slop deeper than that: never before t
	sep    float64 // the separation at the start, without the margin
	hit    bool
	inside bool // the start is closer than the margin, by more than slop
}

// graze is how far behind a surface a cast may start and still enter
// through it: rounding in authored positions, not an overlap.
const graze = 1e-5

// cast moves the second hull along the unit direction d, up to dist, and
// finds where it comes within margin of the first. A pass that would go
// less than slop deeper than that is not a hit, so sliding along a
// surface does not catch on the next one at the same height. A negative
// slop widens the target instead: a ray down a seam hits.
func (p *poly) cast(d vec, dist, margin, slop float64) impact {
	sep, n := p.separation()
	im := impact{sep: sep, n: n}
	if sep-margin < -max(slop, graze) {
		im.inside, im.hit = true, true
		return im
	}
	outer := p.r + margin
	inner := outer - slop
	if inner <= 0 || outer == 0 {
		p.clip(&im, d, outer, inner)
	} else {
		p.round(&im, d, outer, inner)
	}
	im.hit = im.hit && im.t <= dist
	return im
}

// clip is cast for a polygon with sharp corners.
func (p *poly) clip(im *impact, d vec, outer, inner float64) {
	in, out, best := math.Inf(-1), math.Inf(1), -1
	enter := math.Inf(-1)
	for i := range p.n {
		plane := -dot(p.m[i], p.v[i])
		f, den := plane-inner, dot(p.m[i], d)
		switch {
		case math.Abs(den) < 1e-12:
			if f >= 0 {
				return
			}
		case den < 0:
			// The inset filters grazes. The actual surface determines
			// the hit time and normal, even at a nearly parallel edge.
			in = max(in, -f/den)
			if t := (outer - plane) / den; t > enter {
				enter, best = t, i
			}
		default:
			out = min(out, -f/den)
		}
	}
	if best < 0 || in >= out || out <= 0 {
		return
	}
	f := -dot(p.m[best], p.v[best]) - outer
	if f < -2*graze {
		return // already past that face
	}
	im.t, im.n, im.hit = max(0, enter), p.m[best], true
	im.deep = max(im.t, in)
}

// round is cast for a polygon with rounded corners: offset edges and
// circles at the corners.
func (p *poly) round(im *impact, d vec, outer, inner float64) {
	first := math.Inf(1)
	for i := range p.n {
		v := p.v[i]
		if p.n > 1 {
			if den := dot(p.m[i], d); den < 0 {
				f := -dot(p.m[i], v)
				if t := max(0, (f-inner)/-den); f-inner >= -2*graze && t < first {
					e := sub(p.next(i), v)
					if u := dot(sub(scale(d, t), v), e); u >= 0 && u <= dot(e, e) {
						first, im.t, im.n, im.hit = t, clamp((f-outer)/-den, 0, t), p.m[i], true
					}
				}
			}
		}
		h, b := cross(d, v), dot(v, d)
		if math.Abs(h) >= inner || b <= 0 {
			continue
		}
		t := b - math.Sqrt(float64(inner*inner)-float64(h*h))
		if t < -2*graze || max(0, t) >= first {
			continue
		}
		t = max(0, t)
		first, im.hit = t, true
		im.t = clamp(b-math.Sqrt(max(0, float64(outer*outer)-float64(h*h))), 0, t)
		im.n, _ = normalize(sub(scale(d, im.t), v))
		if p.n == 1 {
			continue
		}
		// So near the end of a side that only the corner is met deep enough,
		// it is still the side that is touched first.
		for _, side := range [2]int{i, (i + p.n - 1) % p.n} {
			a := p.v[side]
			e := sub(p.next(side), a)
			u, den := dot(sub(scale(d, im.t), a), e), dot(p.m[side], d)
			if den < 0 && u > 0 && u < dot(e, e) {
				im.t, im.n = clamp((-dot(p.m[side], a)-outer)/-den, 0, t), p.m[side]
				break
			}
		}
	}
	im.deep = first
}

// support returns the hull's farthest point along n, or both ends of the
// edge that faces n, without the radius.
func (h *hull) support(n vec) (vec, vec) {
	bi, best := 0, math.Inf(-1)
	for i := range h.n {
		if d := dot(h.v[i], n); d > best {
			bi, best = i, d
		}
	}
	a := h.v[bi]
	for _, i := range [2]int{(bi + 1) % h.n, (bi + h.n - 1) % h.n} {
		if i != bi && dot(h.v[i], n) > best-graze {
			return a, h.v[i]
		}
	}
	return a, a
}

// contactPoint returns the point of b's surface where a touches it, the
// middle of the shared stretch when two edges meet flat. n points from b
// to a.
func contactPoint(b *hull, bp vec, a *hull, ap vec, n vec) vec {
	b0, b1 := b.support(n)
	a0, a1 := a.support(neg(n))
	b0, b1 = madd(add(bp, b0), n, b.r), madd(add(bp, b1), n, b.r)
	if b0 == b1 {
		return b0
	}
	a0, a1 = madd(add(ap, a0), n, -a.r), madd(add(ap, a1), n, -a.r)
	tan := vec{-n[1], n[0]}
	s0, s1 := dot(tan, sub(a0, b0)), dot(tan, sub(a1, b0))
	e0, e1 := 0.0, dot(tan, sub(b1, b0))
	lo := max(min(s0, s1), min(e0, e1))
	hi := min(max(s0, s1), max(e0, e1))
	return madd(b0, tan, (lo+hi)/2)
}

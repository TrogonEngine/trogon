//god3:sim

package physics

import (
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// Compound shapes: parts, each a box, a rounded segment or a hull at a
// place and rotation of their own, that move as one. A mesh becomes one by
// DecomposeMesh.

const (
	maxParts   = 16  // parts of a compound
	splitShare = 0.1 // of a part's volume that a split must save
	splitTotal = 0.01
	thickShare = 0.01 // a flat group of triangles is this thick, of its size
)

// MaxParts is how many convex parts DecomposeMesh makes at most.
const MaxParts = maxParts

var errNoParts = errors.New("physics: the compound has no parts with volume")

// compound is the parts of a compound shape about their centroid: each is
// a shape of its own, a box, a rounded segment or a hull, with its centre,
// rotation and ends in the compound's frame. It never changes once built.
type compound struct {
	parts        []shape
	lo, hi       vec3    // bounds
	inner, outer float32 // the least part's thickness, the farthest reach
	core         int     // the thickest part
	mass         massProps
}

// partOf returns part i of the compound s, where s is.
func (s *shape) partOf(i int) shape {
	p := s.parts.parts[i]
	p.id, p.layer, p.mask, p.trigger, p.char, p.turn = s.id, s.layer, s.mask, s.trigger, s.char, s.turn
	if p.box || p.cvx != nil {
		p.center, p.rot = add(s.center, rotate(s.rot, p.center)), mulQuat(s.rot, p.rot)
	} else {
		p.a, p.b = add(s.center, rotate(s.rot, p.a)), add(s.center, rotate(s.rot, p.b))
	}
	p.bounds()
	return p
}

// compoundOf builds a compound from parts placed about an origin; its mass
// shift is the parts' centroid from there.
func compoundOf(parts []shape) (*compound, error) {
	type weighed struct {
		vol    float64
		at     v64
		tensor [3][3]float64 // per unit mass, in the compound's axes
	}
	var ws []weighed
	var kept []shape
	for _, p := range parts {
		w := weighed{}
		var local [3][3]float64
		switch {
		case p.cvx != nil:
			w.vol, w.at = float64(p.cvx.mass.volume), wide3(p.center)
			t := &p.cvx.mass.tensor
			local = [3][3]float64{
				{float64(t[0]), float64(t[3]), float64(t[4])},
				{float64(t[3]), float64(t[1]), float64(t[5])},
				{float64(t[4]), float64(t[5]), float64(t[2])},
			}
		case p.box:
			h := wide3(p.half)
			w.vol, w.at = float64(8*h[0]*h[1])*h[2], wide3(p.center)
			hh := v64{float64(h[0] * h[0]), float64(h[1] * h[1]), float64(h[2] * h[2])}
			local = [3][3]float64{{(hh[1] + hh[2]) / 3}, {1: (hh[0] + hh[2]) / 3}, {2: (hh[0] + hh[1]) / 3}}
		default:
			r, l := float64(p.radius), float64(length(sub(p.b, p.a)))
			w.vol = float64(float64(math.Pi*r*r)*l) + float64(4*math.Pi*r*r)*r/3
			w.at = scale64(add64(wide3(p.a), wide3(p.b)), 0.5)
			_, in, _ := massOf(&p, 1, false)
			u, ul := norm64(sub64(wide3(p.b), wide3(p.a)))
			if ul == 0 {
				u = v64{0, 1, 0}
			}
			side, axial := float64(in[0]), float64(in[1])
			for i := range 3 {
				for j := range 3 {
					local[i][j] = float64((axial - side) * float64(u[i]*u[j]))
				}
				local[i][i] += side
			}
		}
		if !(w.vol > 0) || !finite3(narrow3(w.at)) {
			continue
		}
		if p.box || p.cvx != nil {
			w.tensor = turnTensor(local, p.rot)
		} else {
			w.tensor = local
		}
		ws, kept = append(ws, w), append(kept, p)
	}
	if len(kept) == 0 {
		return nil, errNoParts
	}
	var vol float64
	var mid v64
	for _, w := range ws {
		vol += w.vol
		mid = add64(mid, scale64(w.at, w.vol))
	}
	g := scale64(mid, 1/vol)
	var t [3][3]float64
	for _, w := range ws {
		share := w.vol / vol
		r := sub64(w.at, g)
		rr := dot64(r, r)
		for i := range 3 {
			for j := range 3 {
				x := w.tensor[i][j] - float64(r[i]*r[j])
				if i == j {
					x += rr
				}
				t[i][j] += float64(share * x)
			}
		}
	}
	c := &compound{parts: kept}
	c.mass.volume = float32(vol)
	c.mass.setTensor([6]float64{t[0][0], t[1][1], t[2][2], t[0][1], t[0][2], t[1][2]})
	c.mass.shift = narrow3(g)
	shift := narrow3(g)
	c.inner = float32(math.Inf(1))
	for i := range c.parts {
		p := &c.parts[i]
		var inner, outer float32
		switch {
		case p.cvx != nil:
			p.center = sub(p.center, shift)
			inner, outer = p.cvx.inner, length(p.center)+p.cvx.outer
		case p.box:
			p.center = sub(p.center, shift)
			inner, outer = p.smallest(), length(p.center)+length(p.half)
		default:
			p.a, p.b = sub(p.a, shift), sub(p.b, shift)
			inner, outer = p.radius, max(length(p.a), length(p.b))+p.radius
		}
		p.bounds()
		if i == 0 {
			c.lo, c.hi = p.lo, p.hi
		}
		c.lo, c.hi = vmin(c.lo, p.lo), vmax(c.hi, p.hi)
		if inner > c.parts[c.core].thickness() {
			c.core = i
		}
		c.inner, c.outer = min(c.inner, inner), max(c.outer, outer)
	}
	return c, nil
}

// thickness is a part's least half thickness about its centre.
func (s *shape) thickness() float32 {
	switch {
	case s.cvx != nil:
		return s.cvx.inner
	case s.box:
		return s.smallest()
	}
	return s.radius
}

// turnTensor returns R t Rᵀ for the rotation q.
func turnTensor(t [3][3]float64, q quat) [3][3]float64 {
	ax := axes(q)
	var r [3][3]float64
	for i := range 3 {
		for j := range 3 {
			r[i][j] = float64(ax[j][i]) // column j is where q takes axis j
		}
	}
	var out [3][3]float64
	for i := range 3 {
		for j := range 3 {
			var s float64
			for k := range 3 {
				for l := range 3 {
					s += float64(float64(r[i][k]*t[k][l]) * r[j][l])
				}
			}
			out[i][j] = s
		}
	}
	return out
}

// DecomposeMesh returns convex parts that together cover a triangle mesh:
// a hull for each group of triangles that share corners (by position),
// split in two across the middle of an axis while that leaves out much
// empty space, the smallest merged into their nearest while there are more
// than MaxParts. A flat group gets a little thickness. The parts' points are
// where the mesh's are.
//
// It is simple and deterministic, not exact: a hollow, such as the inside
// of a cup, fills in unless splits cut it out, and parts that touch overlap
// a little at the cuts.
func DecomposeMesh(positions []mgl32.Vec3, indices []uint32) ([]Hull, error) {
	parts, err := piecesOf(positions, indices)
	if err != nil {
		return nil, err
	}
	out := make([]Hull, len(parts))
	for i, p := range parts {
		out[i] = p.export()
	}
	return out, nil
}

// piece is a part of a mesh being decomposed: its triangles and their
// hull, and its best split, once known.
type piece struct {
	tris        [][3]v64
	hull        *convex
	tried       bool
	gain        float64
	left, right *piece
}

func (p *piece) volume() float64 { return float64(p.hull.mass.volume) }

// piecesOf decomposes a mesh into hulls.
func piecesOf(positions []mgl32.Vec3, indices []uint32) ([]*convex, error) {
	var tris [][3]v64
	var corners []mgl32.Vec3
	n := uint32(len(positions))
	for t := 0; t+2 < len(indices); t += 3 {
		i, j, k := indices[t], indices[t+1], indices[t+2]
		if i >= n || j >= n || k >= n || !finite3(positions[i]) || !finite3(positions[j]) || !finite3(positions[k]) {
			continue
		}
		tris = append(tris, [3]v64{wide3(positions[i]), wide3(positions[j]), wide3(positions[k])})
		corners = append(corners, positions[i], positions[j], positions[k])
	}
	_, size, err := welded(corners)
	if err != nil {
		return nil, err
	}
	pieces := groups(tris, size)
	var total float64
	kept := pieces[:0]
	for _, p := range pieces {
		if p.hull = solidHull(p.tris, size); p.hull != nil {
			kept = append(kept, p)
			total += p.volume()
		}
	}
	pieces = kept
	if len(pieces) == 0 {
		return nil, errFlat
	}
	for len(pieces) > maxParts {
		pieces = mergeSmallest(pieces, size)
	}
	for len(pieces) < maxParts {
		best := -1
		for i, p := range pieces {
			if !p.tried {
				p.split(size)
			}
			if p.left != nil && p.gain > float64(splitShare*p.volume()) && p.gain > float64(splitTotal*total) &&
				(best < 0 || p.gain > pieces[best].gain) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		p := pieces[best]
		pieces = slices.Insert(slices.Delete(pieces, best, best+1), best, p.left, p.right)
	}
	out := make([]*convex, len(pieces))
	for i, p := range pieces {
		out[i] = p.hull
	}
	return out, nil
}

// groups splits triangles into those that share corners, in the order of
// their first triangles.
func groups(tris [][3]v64, size float64) []*piece {
	cell := weldShare * size
	key := func(p v64) [3]int64 {
		return [3]int64{int64(math.Round(p[0] / cell)), int64(math.Round(p[1] / cell)), int64(math.Round(p[2] / cell))}
	}
	type corner struct {
		k [3]int64
		t int
	}
	cs := make([]corner, 0, 3*len(tris))
	for t := range tris {
		for _, p := range tris[t] {
			cs = append(cs, corner{key(p), t})
		}
	}
	slices.SortFunc(cs, func(a, b corner) int {
		for j := range 3 {
			if a.k[j] != b.k[j] {
				return cmpInt64(a.k[j], b.k[j])
			}
		}
		return a.t - b.t
	})
	up := make([]int, len(tris))
	for i := range up {
		up[i] = i
	}
	root := func(i int) int {
		for up[i] != i {
			up[i] = up[up[i]]
			i = up[i]
		}
		return i
	}
	for i := 1; i < len(cs); i++ {
		if cs[i].k == cs[i-1].k {
			a, b := root(cs[i].t), root(cs[i-1].t)
			up[max(a, b)] = min(a, b)
		}
	}
	var out []*piece
	at := make([]int, len(tris))
	for t := range tris {
		r := root(t)
		if r == t {
			at[t] = len(out)
			out = append(out, &piece{})
		}
		p := out[at[r]]
		p.tris = append(p.tris, tris[t])
	}
	return out
}

// solidHull returns the hull of triangles, a thin slab if they are flat,
// or nil.
func solidHull(tris [][3]v64, size float64) *convex {
	pts := make([]mgl32.Vec3, 0, 3*len(tris))
	for _, t := range tris {
		for _, p := range t {
			pts = append(pts, narrow3(p))
		}
	}
	h, err := convexOf(pts)
	if err == nil {
		return h
	}
	if !errors.Is(err, errFlat) || len(tris) == 0 {
		return nil
	}
	// Flat: thicken along the normal of the largest triangle.
	var n v64
	best := 0.0
	for _, t := range tris {
		x := cross64(sub64(t[1], t[0]), sub64(t[2], t[0]))
		if l := dot64(x, x); l > best {
			n, best = x, l
		}
	}
	n, _ = norm64(n)
	if best == 0 {
		return nil
	}
	_, own, err := welded(pts)
	if err != nil {
		return nil
	}
	off := scale64(n, max(float64(thickShare*own), float64(weldShare*size))/2)
	slab := make([]mgl32.Vec3, 0, 2*len(pts))
	for _, p := range pts {
		w := wide3(p)
		slab = append(slab, narrow3(add64(w, off)), narrow3(sub64(w, off)))
	}
	h, err = convexOf(slab)
	if err != nil {
		return nil
	}
	return h
}

// mergeSmallest merges the piece of least volume into the one nearest to
// it.
func mergeSmallest(pieces []*piece, size float64) []*piece {
	small := 0
	for i, p := range pieces {
		if p.volume() < pieces[small].volume() {
			small = i
		}
	}
	at := wide3(pieces[small].hull.mass.shift)
	near, best := -1, 0.0
	for i, p := range pieces {
		if i == small {
			continue
		}
		d := sub64(wide3(p.hull.mass.shift), at)
		if l := dot64(d, d); near < 0 || l < best {
			near, best = i, l
		}
	}
	m := &piece{tris: append(slices.Clone(pieces[near].tris), pieces[small].tris...)}
	if m.hull = solidHull(m.tris, size); m.hull == nil {
		m.hull = pieces[near].hull
	}
	pieces[near] = m
	return slices.Delete(pieces, small, small+1)
}

// split finds the cut across the middle of an axis that leaves out the
// most empty space.
func (p *piece) split(size float64) {
	p.tried = true
	lo, hi := p.tris[0][0], p.tris[0][0]
	for _, t := range p.tris {
		for _, v := range t {
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], v[a]), max(hi[a], v[a])
			}
		}
	}
	for axis := range 3 {
		if hi[axis]-lo[axis] <= float64(weldShare*size) {
			continue
		}
		cut := (lo[axis] + hi[axis]) / 2
		var l, r [][3]v64
		for _, t := range p.tris {
			l, r = clipTriangle(t, axis, cut, l, r)
		}
		if len(l) == 0 || len(r) == 0 {
			continue
		}
		a, b := &piece{tris: l}, &piece{tris: r}
		if a.hull, b.hull = solidHull(l, size), solidHull(r, size); a.hull == nil || b.hull == nil {
			continue
		}
		if g := p.volume() - a.volume() - b.volume(); p.left == nil || g > p.gain {
			p.gain, p.left, p.right = g, a, b
		}
	}
}

// clipTriangle appends the parts of t below and above the plane x[axis] =
// cut to l and r, as triangles.
func clipTriangle(t [3]v64, axis int, cut float64, l, r [][3]v64) ([][3]v64, [][3]v64) {
	var below, above [4]v64
	nb, na := 0, 0
	for i := range 3 {
		a, b := t[i], t[(i+1)%3]
		da, db := a[axis]-cut, b[axis]-cut
		if da <= 0 {
			below[nb], nb = a, nb+1
		}
		if da >= 0 {
			above[na], na = a, na+1
		}
		if (da < 0 && db > 0) || (da > 0 && db < 0) {
			x := add64(a, scale64(sub64(b, a), da/(da-db)))
			x[axis] = cut
			below[nb], nb = x, nb+1
			above[na], na = x, na+1
		}
	}
	fan := func(dst [][3]v64, poly []v64) [][3]v64 {
		for k := 1; k+1 < len(poly); k++ {
			dst = append(dst, [3]v64{poly[0], poly[k], poly[k+1]})
		}
		return dst
	}
	return fan(l, below[:nb]), fan(r, above[:na])
}

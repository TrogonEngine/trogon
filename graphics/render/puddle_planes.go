package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
)

// visibleArea is how much of the view a level rectangle fills, of 4. It clips
// the rectangle to the view, as one underfoot reaches behind the camera.
func visibleArea(r gfx.PuddleRegion, vp *mgl32.Mat4) float32 {
	// Each of the five planes adds a corner, and rounding may add more.
	var a, b [12]mgl32.Vec4
	for i, side := range [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		a[i] = vp.Mul4x1(mgl32.Vec4{r.Center[0] + r.HalfSize[0]*side[0], r.Center[1], r.Center[2] + r.HalfSize[1]*side[1], 1})
	}
	n := 4
	for _, plane := range [5]mgl32.Vec4{{0, 0, 1, -.001}, {1, 0, 1}, {-1, 0, 1}, {0, 1, 1}, {0, -1, 1}} {
		inside := func(q *mgl32.Vec4) float32 { return q[0]*plane[0] + q[1]*plane[1] + q[3]*plane[2] + plane[3] }
		if n == 4 && min(inside(&a[0]), inside(&a[1]), inside(&a[2]), inside(&a[3])) >= 0 {
			continue // most need no cut
		}
		m := 0
		for i := 0; i < n && m+2 <= len(b); i++ {
			p, q := &a[i], &a[(i+1)%n]
			d, e := inside(p), inside(q)
			if d >= 0 {
				b[m] = *p
				m++
			}
			if (d >= 0) != (e >= 0) {
				b[m] = p.Add(q.Sub(*p).Mul(d / (d - e)))
				m++
			}
		}
		if a, n = b, m; n == 0 {
			return 0
		}
	}
	var area float32
	for i := range n {
		p, q := &a[i], &a[(i+1)%n]
		area += (p[0]*q[1] - q[0]*p[1]) / (p[3] * q[3])
	}
	return .5 * mgl32.Abs(area)
}

// Group nearby regions before ranking so a tiled terrace competes as a
// whole.
func (g *groundField) planes(regions []gfx.PuddleRegion, v *gfx.View, fallback float32) mgl32.Vec4 {
	type plane struct{ area, sum float32 }
	var groups []plane
	indices := make(map[int]int)
	vp := clippedProj(v).Mul4(v.View)
	add := func(r gfx.PuddleRegion) {
		if !finite(r.Center[:]...) || !finite(r.HalfSize[:]...) || min(r.HalfSize[0], r.HalfSize[1]) <= 0 {
			return
		}
		area := visibleArea(r, &vp)
		if !(area > 0) {
			return
		}
		key := int(math.Round(float64(r.Center[1]) * 20))
		k, ok := indices[key]
		if !ok {
			k = len(groups)
			indices[key] = k
			groups = append(groups, plane{})
		}
		groups[k].area += area
		groups[k].sum += area * r.Center[1]
	}
	for _, r := range regions {
		add(r)
	}
	if n := int(g.patch[3]); n > 1 && len(regions) == 0 {
		size := 1 / g.patch[2]
		for k := range n * n {
			b := g.data[k*16:]
			depth := readStreamFloat(b[4:])
			if depth < .001 || depth > .15 {
				continue
			}
			add(gfx.PuddleRegion{Center: mgl32.Vec3{g.patch[0] + float32(k%n)*size, readStreamFloat(b), g.patch[1] + float32(k/n)*size}, HalfSize: mgl32.Vec2{.5 * size, .5 * size}})
		}
	}
	if len(groups) == 0 {
		return mgl32.Vec4{fallback, 0, 0, 1}
	}
	var out mgl32.Vec4
	for i := range min(3, len(groups)) {
		k := 0
		for j := range groups {
			if groups[j].area > groups[k].area {
				k = j
			}
		}
		out[i] = groups[k].sum / groups[k].area
		out[3]++
		groups[k] = plane{}
	}
	return out
}

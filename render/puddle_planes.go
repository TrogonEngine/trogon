package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"math"
)

// Group nearby regions before ranking so a tiled terrace competes as a
// whole. Use clipped projected bounds as an estimate of visible area.
func (g *groundField) planes(regions []gfx.PuddleRegion, v *gfx.View, fallback float32) mgl32.Vec4 {
	type plane struct{ area, sum float32 }
	var groups []plane
	indices := make(map[int]int)
	vp := clippedProj(v).Mul4(v.View)
	add := func(r gfx.PuddleRegion) {
		if !finite(r.Center[:]...) || !finite(r.HalfSize[:]...) || min(r.HalfSize[0], r.HalfSize[1]) <= 0 {
			return
		}
		x0, x1, z0, z1 := float32(1), float32(-1), float32(1), float32(-1)
		for i := range 4 {
			p := r.Center
			p[0] += r.HalfSize[0] * float32(2*(i&1)-1)
			p[2] += r.HalfSize[1] * float32(2*(i>>1)-1)
			q := vp.Mul4x1(p.Vec4(1))
			if q[3] <= .001 {
				continue
			}
			x, z := q[0]/q[3], q[1]/q[3]
			x0, x1 = min(x0, x), max(x1, x)
			z0, z1 = min(z0, z), max(z1, z)
		}
		area := (min(1, x1) - max(-1, x0)) * max(0, min(1, z1)-max(-1, z0))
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

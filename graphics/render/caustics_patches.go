package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The half-open ownership box disambiguates overlapping launch spheres.
// The outermost faces are unbounded so roundoff at a mesh face cannot
// reject a hit. Only the first interface of a path tests ownership.
type causticPatch struct {
	lo, hi mgl32.Vec3
	index  uint32
}

func (b causticPatch) sphere() mgl32.Vec4 {
	return b.lo.Add(b.hi).Mul(.5).Vec4(.5 * b.hi.Sub(b.lo).Len())
}

// Keep a region for every selected object. Subdivide the largest
// remaining region along its longest axis until it fits or the view
// budget is full. Distant parts still have support when off camera.
func (r *Renderer) splitCaustics(p *gfx.FramePacket, eye mgl32.Vec3, frustum *instanceCamera, panorama bool) {
	c := &r.caustics
	n := len(c.casters)
	for i := range n {
		o := c.casters[i]
		if o.sphere[3] <= causticMaxRadius {
			continue
		}
		k := r.rt.tlas.order[o.slot]
		g := r.rt.geometry[k]
		in := &p.Instances[r.rt.instOrder[k]]
		lo, hi := transformBox(in.Transform, g.lo, g.hi)
		var regions [causticMaxCasters]causticPatch
		regions[0] = causticPatch{lo: lo, hi: hi}
		count := 1
		for count <= causticMaxCasters-len(c.casters) {
			var at, axis int
			score := float32(0)
			for j, b := range regions[:count] {
				s := b.sphere()
				if s[3] <= causticMaxRadius {
					continue
				}
				w := s[3]
				if panorama || frustum.contains(s) {
					w *= 2
				}
				if w <= score {
					continue
				}
				at, score = j, w
				extent := b.hi.Sub(b.lo)
				axis = 0
				for d := 1; d < 3; d++ {
					if extent[d] > extent[axis] {
						axis = d
					}
				}
			}
			if score == 0 {
				break
			}
			b := &regions[at]
			mid := b.lo[axis] + (b.hi[axis]-b.lo[axis])*.5
			if !(mid > b.lo[axis] && mid < b.hi[axis]) {
				break
			}
			regions[count] = *b
			b.hi[axis], regions[count].lo[axis] = mid, mid
			count++
		}
		for j, b := range regions[:count] {
			part := o
			part.sphere = b.sphere()
			if !(part.sphere[3] > 0) {
				continue
			}
			part.worth = part.sphere[3] * part.sphere[3] / max(1, part.sphere.Vec3().Sub(eye).LenSqr())
			if !panorama && !frustum.contains(part.sphere) {
				part.worth *= .25
			}
			if count > 1 {
				for d := range 3 {
					if b.lo[d] == lo[d] {
						b.lo[d] = -math.MaxFloat32
					}
					if b.hi[d] == hi[d] {
						b.hi[d] = math.MaxFloat32
					}
				}
				b.index = uint32(j + 1)
				part.patch = b
			}
			if j == 0 {
				c.casters[i] = part
			} else {
				c.casters = append(c.casters, part)
			}
		}
	}
}

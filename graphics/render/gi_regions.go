package render

import (
	"cmp"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi"
)

func giSpacing(box dynamicgi.Region) float32 {
	var step float32
	for j, n := range box.Res {
		step = max(step, (box.Max[j]-box.Min[j])/float32(max(n-1, 1)))
	}
	return step
}

// Use local extents before rotation so a diagonal partition does not
// disappear into a broad axis-aligned bounding box. Focus the extra
// samples on the closest point of the wall to the snapped camera.
func (r *Renderer) wallRegion(p *gfx.FramePacket, base dynamicgi.Region, eye mgl32.Vec3) (dynamicgi.Region, bool) {
	step := giSpacing(base)
	if step <= 0 {
		return dynamicgi.Region{}, false
	}
	best := float32(math.MaxFloat32)
	var center mgl32.Vec3
	for i := range p.Instances {
		in := &p.Instances[i]
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok || m.dynamic || m.joints != 0 || m.morphs != nil {
			continue
		}
		model := in.Transform
		if !affineShadow(&model) || abs32(model.Det()) < 1e-10 {
			continue
		}
		thin, broad := false, 0
		for j, h := range m.half {
			axis := model.Col(j).Vec3()
			width := 2 * h * axis.Len()
			if width < step*.35 && abs32(axis[1]) < .8*axis.Len() {
				thin = true
			}
			if width >= step*.65 {
				broad++
			}
		}
		if !thin || broad < 2 {
			continue
		}
		local := model.Inv().Mul4x1(eye.Vec4(1)).Vec3()
		for j, h := range m.half {
			local[j] = max(m.center[j]-h, min(m.center[j]+h, local[j]))
		}
		pt := model.Mul4x1(local.Vec4(1)).Vec3()
		inside := true
		for j, x := range pt {
			if x < base.Min[j] || x > base.Max[j] {
				inside = false
			}
		}
		d := pt.Sub(eye).LenSqr()
		if inside && d < best {
			best, center = d, pt
		}
	}
	if best == math.MaxFloat32 {
		return dynamicgi.Region{}, false
	}
	box := base
	for j, x := range center {
		span := min(base.Max[j]-base.Min[j], 3.5*step)
		lo := max(base.Min[j], min(base.Max[j]-span, x-.5*span))
		box.Min[j], box.Max[j] = lo, lo+span
		box.Res[j] = 1 + int(math.Ceil(float64(2*span/step)-1e-5))
	}
	return box, true
}

// The same sorted regions give the same flat indices and temporal samples
// when cameras exchange slots. Keep authored bounds for indoor scenes.
func (r *Renderer) giRegions(p *gfx.FramePacket, c GIConfig, dst []dynamicgi.Region) []dynamicgi.Region {
	dst = dst[:0]
	g := &r.autoGI
	next := g.nextCenters[:0]
	for i := 0; i < max(len(p.Views), 1); i++ {
		q := *p
		if len(q.Views) > 0 {
			q.Views = p.Views[i : i+1]
		}
		center := giCenter(&q, c.Quality, g.centers)
		next = append(next, center)
		v := giGrid(&q, c.Quality, center)
		box := dynamicgi.Region{Min: v.Min, Max: v.Max, Res: v.Res}
		center = v.Min.Add(v.Max).Mul(.5)
		if c.RefineWalls {
			eye := center
			if p.Environment.Irradiance != nil && len(q.Views) > 0 && q.Views[0].View.Det() != 0 {
				eye = q.Views[0].View.Inv().Col(3).Vec3()
				step := max(giSpacing(box), .001)
				for axis, x := range eye {
					eye[axis] = step * float32(math.Round(float64(x/step)))
				}
			}
			if detail, ok := r.wallRegion(p, box, eye); ok {
				dst = append(dst, detail)
			}
		}
		dst = append(dst, box)
		if p.Environment.Irradiance == nil {
			half := v.Max.Sub(center)
			for level := 1; level < c.Cascades; level++ {
				half = half.Mul(2)
				box.Min, box.Max = center.Sub(half), center.Add(half)
				dst = append(dst, box)
			}
		}
	}
	g.centers, g.nextCenters = next, g.centers
	slices.SortFunc(dst, func(a, b dynamicgi.Region) int {
		if x := cmp.Compare(giSpacing(a), giSpacing(b)); x != 0 {
			return x
		}
		for j := range 3 {
			if x := cmp.Compare(a.Min[j], b.Min[j]); x != 0 {
				return x
			}
			if x := cmp.Compare(a.Max[j], b.Max[j]); x != 0 {
				return x
			}
			if x := cmp.Compare(a.Res[j], b.Res[j]); x != 0 {
				return x
			}
		}
		return 0
	})
	return slices.Compact(dst)
}

// Sample the authored light by position, including for a partial grid.
func regionSeed(seed *gfx.IrradianceVolume, pos mgl32.Vec3) [4][3]float32 {
	var empty [4][3]float32
	idx, stride := 0, 1
	for axis, n := range seed.Res {
		if n < 1 || n > gfx.MaxIrradianceProbes/stride {
			return empty
		}
		span := seed.Max[axis] - seed.Min[axis]
		k := n / 2
		if span > 0 {
			k = min(n-1, max(0, int(math.Round(float64((pos[axis]-seed.Min[axis])/span)*float64(n-1)))))
		}
		idx += stride * k
		stride *= n
	}
	if len(seed.SH) != stride {
		return empty
	}
	return seed.SH[idx]
}

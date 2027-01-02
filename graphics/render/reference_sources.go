package render

import (
	"encoding/binary"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

// ReferenceSources enables diffuse importance sampling in the radiometric
// integrator. HDR uses the full radiance map even with sampling disabled.
type ReferenceSources struct {
	Emissive, Sky bool
}

type luminousTriangle struct {
	slot, tri uint32
	power     float32
}

// The BLAS is in primitive order, so the same list can be searched by
// cumulative power and by the identity of a BSDF-sampled hit.
func (r *Renderer) luminousTriangles(p *gfx.FramePacket) []luminousTriangle {
	s := &r.rt
	var tris []luminousTriangle
	for slot, i := range s.tlas.order {
		record := s.inst[slot]
		brightness := luminance(record.Emission.Vec3())
		if !(brightness > 0) {
			continue
		}
		in := &p.Instances[s.instOrder[i]]
		m := s.meshes[in.Mesh]
		if m == nil || int(in.Submesh) >= len(m.parts) {
			continue
		}
		part := m.parts[in.Submesh]
		first := part.triOff

		end := m.nTris
		if k := int(in.Submesh) + 1; k < len(m.parts) {
			end = m.parts[k].triOff
		}
		// Pose uploads already provide the exact vertices for portable and
		// CPU-refitted native scenes. A GPU-only pose uses bind area as
		// a proposal. The shader always evaluates its PDF on the live BLAS.
		data, offset := m.tris, first
		posed := uint64(record.Offsets[1])*rayTriangleSize >= s.staticTris
		if posed && !s.gpu.enabled {
			data = s.poses.tris
			offset = record.Offsets[1] - uint32(s.staticTris/rayTriangleSize)
		}
		restSkin := posed && s.gpu.enabled && len(data) == 0
		if !restSkin && (uint64(offset)+uint64(end-first))*rayTriangleSize > uint64(len(data)) {
			continue
		}
		point := func(k uint32) mgl32.Vec3 {
			var pos mgl32.Vec3
			if restSkin {
				pos = m.deform.vertices[part.corners[k]].pos
			} else {
				for j := range 3 {
					pos[j] = math.Float32frombits(binary.LittleEndian.Uint32(data[(int(offset)*3+int(k))*16+4*j:]))
				}
			}
			return in.Transform.Mul4x1(pos.Vec4(1)).Vec3()
		}
		for j := first; j < end; j++ {
			k := 3 * (j - first)
			a, b, c := point(k), point(k+1), point(k+2)
			area := b.Sub(a).Cross(c.Sub(a)).Len() * .5
			if posed && s.gpu.enabled {
				area = max(area, 1e-6)
			}
			if area > 1e-10 && finite(area*brightness) {
				tris = append(tris, luminousTriangle{uint32(slot), record.Offsets[1] + j - first, area * brightness})
			}
		}
	}
	return tris
}

// Weight a cubemap texel by its solid angle. The one-texel tent includes
// adjacent dark cells that bilinear filtering can light up at their edges.
func skyDistribution(m *ibl.Map) []float32 {
	n := int(m.Size)
	cdf := make([]float32, 6*n*n)
	weights := make([]float64, len(cdf))
	var total float64
	for f, face := range m.Specular[0] {
		light := make([]float32, n*n)
		for k := range light {
			b := face[8*k:]
			light[k] = max(0, luminance(mgl32.Vec3{halfValue(b), halfValue(b[2:]), halfValue(b[4:])}))
		}
		for k, v := range light {
			x, y := k%n, k/n
			energy := float64(v) * .75
			for j := max(0, y-1); j <= min(n-1, y+1); j++ {
				for i := max(0, x-1); i <= min(n-1, x+1); i++ {
					energy += float64(light[j*n+i]) / 36
				}
			}
			u, w := float64(2*x+1)/float64(n)-1, float64(2*y+1)/float64(n)-1
			m2 := 1 + u*u + w*w
			total += energy / (m2 * math.Sqrt(m2))
			weights[f*n*n+k] = total
		}
	}
	if !(total > 0) {
		return nil
	}
	for i, v := range weights {
		cdf[i] = float32(v / total)
	}
	return cdf
}

// Two word header, triangle records (three words) and sky CDF.
func (r *Renderer) sourceTable(p *gfx.FramePacket, choice ReferenceSources) []byte {
	var tris []luminousTriangle
	var sky []float32
	if choice.Emissive {
		tris = r.luminousTriangles(p)
	}
	if choice.Sky && p.Environment.IBL != nil {
		sky = skyDistribution(p.Environment.IBL)
	}
	if len(tris)+len(sky) == 0 {
		return nil
	}
	data := make([]byte, 8, 8+12*len(tris)+4*len(sky))
	putU32(data, uint32(len(tris)))
	if len(sky) > 0 {
		putU32(data[4:], p.Environment.IBL.Size)
	}
	total, cdf := 0., 0.
	for _, t := range tris {
		total += float64(t.power)
	}
	for _, t := range tris {
		cdf += float64(t.power)
		off := len(data)
		data = appendFloats(data, float32(cdf/total), 0, 0)
		putU32(data[off+4:], t.slot)
		putU32(data[off+8:], t.tri)
	}
	return appendFloats(data, sky...)
}

package render

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// SmokeSolid places a signed distance field in packet space. Position is
// the origin of the field's local coordinates and the pivot of Spin, in
// radians per second. Velocity is measured in metres per second.
type SmokeSolid struct {
	Field                    *LiquidField
	Position, Velocity, Spin mgl32.Vec3
	Rotation                 mgl32.Quat // zero means identity
}

// NewMeshDistanceField bakes a closed, consistently wound collision mesh
// into an object-space field for liquids or smoke. The bake visits every
// triangle per sample. Use simple proxies and reuse the result as they move.
func NewMeshDistanceField(m *gfx.MeshData, cell float32) (*LiquidField, error) {
	if m == nil || len(m.Indices) == 0 || len(m.Indices)%3 != 0 || m.Format > gfx.MeshPosNormalUVTangentUV1Color || !finite(cell) || cell <= 0 {
		return nil, fmt.Errorf("render: invalid distance field mesh or cell")
	}
	stride := m.Format.Floats()
	if len(m.Vertices)%stride != 0 {
		return nil, fmt.Errorf("render: incomplete distance field vertex")
	}
	type triangle struct{ a, b, c, n mgl32.Vec3 }
	var faces []triangle
	var lo, hi mgl32.Vec3
	var points [3]mgl32.Vec3
	for i, id := range m.Indices {
		if uint64(id) >= uint64(len(m.Vertices)/stride) {
			return nil, fmt.Errorf("render: invalid distance field index %d", id)
		}
		p := mgl32.Vec3(m.Vertices[int(id)*stride:][:3])
		if !finite(p[:]...) {
			return nil, fmt.Errorf("render: invalid distance field position")
		}
		if i == 0 {
			lo, hi = p, p
		}
		for j := range 3 {
			lo[j], hi[j] = min(lo[j], p[j]), max(hi[j], p[j])
		}
		points[i%3] = p
		if i%3 == 2 {
			a, b, c := points[0], points[1], points[2]
			norm := b.Sub(a).Cross(c.Sub(a))
			if norm.LenSqr() > 0 {
				faces = append(faces, triangle{a, b, c, norm.Normalize()})
			}
		}
	}
	if len(faces) == 0 {
		return nil, fmt.Errorf("render: degenerate distance field mesh")
	}
	// Anchor the lattice to the pivot. Symmetric blade sections retain
	// their full centre depth even when thickness is not a multiple of cell.
	for j := range 3 {
		lo[j] = (float32(math.Floor(float64(lo[j]/cell))) - 1) * cell
		hi[j] = (float32(math.Ceil(float64(hi[j]/cell))) + 1) * cell
	}
	return NewLiquidField(lo, hi, cell, func(p mgl32.Vec3) float32 {
		best := float32(math.MaxFloat32)
		winding := 0.0
		for _, f := range faces {
			a, b, c := f.a.Sub(p), f.b.Sub(p), f.c.Sub(p)
			// Use the plane where the projection is inside, otherwise the
			// nearest of the three finite edges.
			if a.Cross(b).Dot(f.n) >= 0 && b.Cross(c).Dot(f.n) >= 0 && c.Cross(a).Dot(f.n) >= 0 {
				d := a.Dot(f.n)
				best = min(best, d*d)
			} else {
				for _, edge := range [3][2]mgl32.Vec3{{a, b}, {b, c}, {c, a}} {
					e := edge[1].Sub(edge[0])
					t := min(1, max(0, -edge[0].Dot(e)/e.LenSqr()))
					best = min(best, edge[0].Add(e.Mul(t)).LenSqr())
				}
			}
			if best == 0 {
				return 0
			}
			// Signed solid angle avoids parity ambiguity at shared edges.
			x, y, z := a.Len(), b.Len(), c.Len()
			winding += 2 * math.Atan2(float64(a.Dot(b.Cross(c))), float64(x*y*z+a.Dot(b)*z+b.Dot(c)*x+c.Dot(a)*y))
		}
		d := float32(math.Sqrt(float64(best)))
		if math.Abs(winding) > 2*math.Pi {
			return -d
		}
		return d
	})
}

// sampleSolid interpolates signed distances inside the field. Its box
// must enclose the entire solid with a positive outer band.
func (f *LiquidField) sampleSolid(p mgl32.Vec3) float32 {
	return f.sampleGrid(p.Sub(f.Min).Mul(1 / f.Cell))
}

func (f *LiquidField) sampleGrid(q mgl32.Vec3) float32 {
	var b [3]int
	for j, n := range f.Size {
		if !(q[j] >= 0 && q[j] <= float32(n-1)) {
			return math.MaxFloat32
		}
		b[j] = min(int(q[j]), n-2)
		q[j] -= float32(b[j])
	}
	x, y := f.Size[0], f.Size[1]
	at := b[0] + x*(b[1]+y*b[2])
	line := func(k int) float32 { return f.Distance[k]*(1-q[0]) + f.Distance[k+1]*q[0] }
	plane := func(k int) float32 { return line(k)*(1-q[1]) + line(k+x)*q[1] }
	return plane(at)*(1-q[2]) + plane(at+x*y)*q[2]
}

func (s *Smoke) setSolids(step *SmokeStep, solids []SmokeSolid) error {
	n := s.cfg.Grid
	size := uint64(n*n*n) * 8
	r := s.r
	for j := range solids {
		a := &solids[j]
		if a.Field == nil || a.Field.validate() != nil || !finite(a.Position[:]...) || !(a.Velocity.Len() <= 30) || !finite(a.Spin.Len(), a.Rotation.Len()) {
			return fmt.Errorf("render: invalid smoke solid %d", j)
		}
	}
	if s.wall == 0 {
		if r.plumes.simulated+size+uint64(r.plumes.words)*4 > r.volumeMemory() {
			return fmt.Errorf("render: smoke obstacles exceed Config.VolumeMemory")
		}
		id, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "smoke.obstacles", Size: size, Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemMesh})
		if err != nil {
			return err
		}
		s.wall = id
		s.pool = 0 // refresh both bind groups
		s.size += size
		r.plumes.simulated += size
		s.wallData = make([]byte, size)
	} else {
		clear(s.wallData)
	}
	pitch := step.Width / float32(n-1)
	for j := range solids {
		a := &solids[j]
		rot := a.Rotation
		if rot.Len() < 1e-6 {
			rot = mgl32.QuatIdent()
		}
		inv := rot.Normalize().Conjugate().Mat4()
		for k := range n * n * n {
			p := mgl32.Vec3{float32(k % n), float32(k / n % n), float32(k / n / n)}.Mul(pitch).Add(step.Min).Sub(a.Position)
			dist := a.Field.sampleSolid(inv.Mul4x1(p.Vec4(0)).Vec3())
			if dist > 0 {
				continue
			}
			dst := s.wallData[8*k:]
			if dist > halfValue(dst[6:]) {
				continue
			}
			v := a.Velocity.Add(a.Spin.Cross(p))
			if !finite(v[:]...) {
				return fmt.Errorf("render: nonfinite smoke wall velocity")
			}
			for axis := range 3 {
				binary.LittleEndian.PutUint16(dst[axis*2:], halfBits(min(30, max(-30, v[axis]))))
			}
			// Sign bit includes nodes exactly on the surface (negative zero).
			binary.LittleEndian.PutUint16(dst[6:], halfBits(dist)|0x8000)
		}
	}
	return r.dev.WriteBuffer(s.wall, 0, s.wallData)
}

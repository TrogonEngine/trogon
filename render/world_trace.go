package render

import (
	"encoding/binary"
	"errors"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"math"
)

// Stackless scene traversal shared by liquids and fire. Store it with the
// lighting tables so fragment shaders still fit the eight-buffer limit.
// A node has two rows, a triangle three. Reserve at most two nodes per face.
const (
	worldFaces = 16384
	worldRows  = 1 + 7*worldFaces
	fireRows   = 32 * 32 * 2 // eight radial transmittance samples per direction
)

type worldTrace struct {
	base, active uint32
	bvh          bvhBuilder
	faces        [][3]mgl32.Vec4
	rows         []mgl32.Vec4
	upload       []float32
}

// Table growth invalidates view bindings. Do this before preparing views.
func (s *worldTrace) reserve(r *Renderer, p *gfx.FramePacket) error {
	s.active = 0
	if !r.builtins || len(p.Liquids)+len(p.Volumes) == 0 || s.base != 0 {
		return nil
	}
	if len(p.Liquids) == 0 {
		radiant := false
		for i := range p.Volumes {
			v := &p.Volumes[i]
			if v.Glow > 0 || v.Emission != (mgl32.Vec3{}) {
				radiant = true
				break
			}
		}
		if !radiant {
			return nil
		}
	}
	first, err := r.extendTable(16 * (worldRows + fireRows*gfx.MaxVolumes))
	if errors.Is(err, gfx.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	s.base = uint32(first / 16)
	return nil
}

func (s *worldTrace) prepare(r *Renderer, p *gfx.FramePacket) error {
	if s.base == 0 || len(p.Liquids) == 0 && !r.plumes.radiant {
		return nil
	}
	b := &s.bvh
	b.lo, b.hi, s.faces = b.lo[:0], b.hi[:0], s.faces[:0]
	for i := range p.Instances {
		in := &p.Instances[i]
		m := r.rt.meshes[in.Mesh]
		mat, ok := r.material(in.Material)
		if !ok || mat.blend || mat.mask || m == nil || int(in.Submesh) >= len(m.parts) || waterShader(mat.lit.Shader) {
			continue
		}
		first, last := m.parts[in.Submesh].triOff, m.nTris
		if k := int(in.Submesh) + 1; k < len(m.parts) {
			last = m.parts[k].triOff
		}
		if uint64(last)*rayTriangleSize > uint64(len(m.tris)) || int(last-first) > worldFaces-len(s.faces) {
			continue
		}
		// A miss has no screen colour. Carry the unlit or diffuse and
		// emissive terms in the otherwise unused triangle components.
		var color mgl32.Vec3
		for k := range color {
			color[k] = mat.base[k] * in.Color[k]
			if mat.lit.Features&LitUnlit == 0 {
				color[k] = color[k]*orOne(p.Environment.Intensity) + mat.emission[k]
			}
		}
		for j := first; j < last; j++ {
			var face [3]mgl32.Vec4
			for v := range face {
				var q mgl32.Vec3
				for k := range q {
					q[k] = math.Float32frombits(binary.LittleEndian.Uint32(m.tris[int(j)*rayTriangleSize+16*v+4*k:]))
				}
				face[v] = in.Transform.Mul4x1(q.Vec4(1)).Vec3().Vec4(color[v])
			}
			var lo, hi mgl32.Vec3
			for k := range lo {
				lo[k] = min(face[0][k], face[1][k], face[2][k])
				hi[k] = max(face[0][k], face[1][k], face[2][k])
			}
			if !finite(lo[0], lo[1], lo[2], hi[0], hi[1], hi[2]) {
				continue
			}
			face[1] = face[1].Vec3().Sub(face[0].Vec3()).Vec4(color[1])
			face[2] = face[2].Vec3().Sub(face[0].Vec3()).Vec4(color[2])
			if mat.noCast {
				face[0][3] = -1 - max(0, face[0][3])
			}
			b.lo, b.hi = append(b.lo, lo), append(b.hi, hi)
			s.faces = append(s.faces, face)
		}
	}
	s.rows = append(s.rows[:0], mgl32.Vec4{})
	if len(s.faces) > 0 {
		b.build(4)
		s.emit(0)
	}
	s.rows[0] = mgl32.Vec4{float32(len(s.rows)), worldRows}
	s.active = s.base
	s.upload = s.upload[:0]
	for _, v := range s.rows {
		s.upload = append(s.upload, v[:]...)
	}
	return r.dev.WriteBuffer(r.shared.ltc, uint64(s.base)*16, floatBytes(s.upload))
}

// Preorder places the next child directly after its parent. On a miss
// jump over its entire subtree using the escape offset in lo.w.
func (s *worldTrace) emit(i uint32) {
	n := s.bvh.nodes[i]
	at := len(s.rows)
	s.rows = append(s.rows, n.lo.Vec4(0), n.hi.Vec4(float32(n.count)))
	if n.count == 0 {
		s.emit(n.leftOrFirst)
		s.emit(n.leftOrFirst + 1)
	} else {
		for _, j := range s.bvh.order[n.leftOrFirst : n.leftOrFirst+n.count] {
			s.rows = append(s.rows, s.faces[j][:]...)
		}
	}
	s.rows[at][3] = float32(len(s.rows))
}

package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A rate tile is too large to rely on a centre velocity sample at a
// silhouette. Track both projected footprints of each tagged part.
type ratePose struct {
	model    mgl32.Mat4
	box      shadowBox
	mesh     gfx.MeshID
	material gfx.MaterialID
	submesh  uint32
	unknown  bool
}

type rateMotion struct {
	prev, next map[uint64]ratePose
	mask       []byte
}

func (s *rateMotion) mark(r *Renderer, p *gfx.FramePacket, v *gfx.View, last lensHistory, valid bool, tile [4]uint32, w, h uint32) bool {
	clear(s.next)
	var marked, full bool
	protect := func(pose ratePose) {
		if !valid || full {
			return
		}
		if !marked {
			bytes := int((uint64(w)*uint64(h)+31)/32) * 4
			if cap(s.mask) < bytes {
				s.mask = make([]byte, bytes)
			}
			s.mask = s.mask[:bytes]
			clear(s.mask)
			marked = true
		}
		if pose.unknown || !s.cover(pose.box, r.frame.ViewProj, r.frame.Viewport, tile, w, h) {
			for i := range s.mask {
				s.mask[i] = 255
			}
			full = true
		}
	}
	// Compare poses in one origin and camera so a pan alone does not
	// penalize tagged scenery. Include parts that left the view entirely.
	delta := mgl32.Vec3{float32(last.origin[0] - v.Lens.Origin[0]), float32(last.origin[1] - v.Lens.Origin[1]), float32(last.origin[2] - v.Lens.Origin[2])}
	for i := range p.Instances {
		in := &p.Instances[i]
		id := in.MotionID
		if id == 0 {
			continue
		}
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok {
			continue
		}
		var joints []mgl32.Mat4
		if m.joints != 0 {
			joints, _ = jointsOf(p, in, m)
		}
		box, known := poseShadowBox(&in.Transform, m, 0, joints)
		unknown := !known || m.joints > 0 && len(joints) == 0 || m.dynamic || in.Morphs.Count != 0 || in.Play != 0
		if s.next == nil {
			s.next = make(map[uint64]ratePose)
		}
		pose := ratePose{in.Transform, box, in.Mesh, in.Material, in.Submesh, unknown}
		old, found := s.prev[id]
		if found {
			for k := range 3 {
				old.model[12+k] += delta[k]
			}
			old.box.center = old.box.center.Add(delta)
		}
		if !found || old != pose || len(joints) > 0 || unknown {
			protect(pose)
			if found {
				protect(old)
			}
		}
		s.next[id] = pose
	}
	for id, old := range s.prev {
		if _, seen := s.next[id]; !seen {
			old.box.center = old.box.center.Add(delta)
			protect(old)
		}
	}
	s.prev, s.next = s.next, s.prev
	return marked
}

// cover returns false when the box crosses the camera plane.
func (s *rateMotion) cover(box shadowBox, vp mgl32.Mat4, size mgl32.Vec4, tile [4]uint32, w, h uint32) bool {
	lo, hi := mgl32.Vec2{size[0], size[1]}, mgl32.Vec2{-1, -1}
	front := 0
	for corner := range 8 {
		p := box.center
		for k := range p {
			if corner&(1<<k) == 0 {
				p[k] -= box.half[k]
			} else {
				p[k] += box.half[k]
			}
		}
		clip := vp.Mul4x1(p.Vec4(1))
		if clip.W() <= 1e-5 {
			continue
		}
		front++
		x, y := (1+clip[0]/clip.W())*.5*size[0], (1-clip[1]/clip.W())*.5*size[1]
		lo[0], lo[1] = min(lo[0], x-1), min(lo[1], y-1)
		hi[0], hi[1] = max(hi[0], x+1), max(hi[1], y+1)
	}
	if front != 0 && front != 8 {
		return false
	}
	if front == 0 || hi[0] < 0 || hi[1] < 0 || lo[0] >= size[0] || lo[1] >= size[1] {
		return true
	}
	x0, y0 := uint32(max(0, lo[0]))/tile[0], uint32(max(0, lo[1]))/tile[1]
	x1, y1 := min(w-1, uint32(min(size[0], hi[0]))/tile[0]), min(h-1, uint32(min(size[1], hi[1]))/tile[1])
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			index := y*w + x
			s.mask[index/8] |= 1 << (index % 8)
		}
	}
	return true
}

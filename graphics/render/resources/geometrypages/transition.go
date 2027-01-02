package geometrypages

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type collapse struct {
	index  uint32
	target mgl32.Vec3
}

// Each child starts at the exact surviving vertex of its parent. The
// simplifier never collapses an open border, including UV seams. Both
// halves of an internal edge share the same map and the same clock.
func smoothMesh(m *gfx.MeshData, links []collapse) *gfx.MeshData {
	if len(links) == 0 {
		return m
	}
	copyMesh := *m
	var shape gfx.MorphTarget
	for _, link := range links {
		offset := int(link.index) * m.Format.Floats()
		origin := mgl32.Vec3(m.Vertices[offset : offset+3])
		shape.Vertices = append(shape.Vertices, link.index)
		shape.Position = append(shape.Position, link.target.Sub(origin))
	}
	copyMesh.Morphs = []gfx.MorphTarget{shape}
	return &copyMesh
}
func (h *Hierarchy) smooth(i int) (*gfx.MeshData, error) {
	m, err := h.Load(i)
	if err != nil {
		return nil, err
	}
	return smoothMesh(m, h.links[i]), nil
}

func (s *Stream) transition(n *node) float32 {
	if s.cfg.TransitionFrames == 0 {
		return 0
	}
	if n.visible == 0 || n.visible+1 != s.frame {
		n.start = s.frame
	}
	n.visible = s.frame
	frames := uint64(s.cfg.TransitionFrames)
	if age := s.frame - n.start; age < frames {
		s.moving = true
		return float32(frames-age) / float32(frames)
	}
	return 0
}

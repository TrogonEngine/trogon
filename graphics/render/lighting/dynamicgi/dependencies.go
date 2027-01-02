package dynamicgi

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// A probe remembers 96 bits of path dependencies. Four consecutive
// source triangles share a bit. Collisions include extra probes, never
// drop a hit. Float storage represents all 24-bit integers exactly.
type dependencies [4]uint32

// Only reuse converged results if all changes are opaque tint, emission
// or reflectance. Motion, new occluders, maps, glass and changes in the
// directional sampling distribution all require a normal sweep.
func (s *Scene) changedSurfaces(p *gfx.FramePacket, wind weather.Wind) (mask dependencies) {
	c := s.gpu
	if c == nil || !c.selective || s.grid.pending != 0 || c.submitted == 0 || len(s.parts) != len(s.staging) || s.wind != wind || len(s.skinRecords) > 0 || len(p.Joints)+len(p.Morphs) > 0 {
		return
	}
	for i, a := range s.parts {
		b := s.staging[i]
		if a == b {
			continue
		}
		if a.alpha != gfx.AlphaOpaque || a.stream.Buffer != 0 || a.bend != (gfx.WindBend{}) || a.Palette != 0 {
			return dependencies{}
		}
		a.Material = b.Material
		a.params.Emissive = b.params.Emissive
		for j := range 3 {
			a.Color[j] = b.Color[j]
			a.params.BaseColor[j] = b.params.BaseColor[j]
		}
		if a != b {
			return dependencies{}
		}
		for t := s.offsets[i] / 4; t*4 < s.offsets[i+1]; t++ {
			bit := t % 96
			mask[bit/24] |= 1 << uint(bit%24)
		}
	}
	return
}

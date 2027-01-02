package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const rtResolveGuide = "trogon.rt_guide"

type reflectionPose struct {
	model mgl32.Mat4
	mesh  gfx.MeshID
	part  uint32
}

type reflectionHistory struct {
	poses  *[2]map[uint64]reflectionPose
	offset uint32
	guide  gfx.TextureID
}

func (h *reflectionHistory) reset(i int) {
	h.offset = 0
	if h.poses != nil {
		clear(h.poses[i])
	}
}

// The raster motion stream culls off-camera instances. Track the ray scene
// separately, indexing by the same stable IDs even when TLAS order changes.
// Store current-world to prior-world matrices immediately before the hits,
// in reverse order so both tables use a single word offset in Frame.
func (h *reflectionHistory) appendPlacements(r *Renderer, p *gfx.FramePacket, i int, data []byte) []byte {
	if h.poses == nil {
		h.poses = new([2]map[uint64]reflectionPose)
	}
	if h.poses[i] == nil {
		h.poses[i] = make(map[uint64]reflectionPose)
	}
	now, old := h.poses[i], h.poses[1-i]
	order := r.rt.tlas.order
	for _, k := range order {
		in := &p.Instances[r.rt.instOrder[k]]
		if in.MotionID == 0 {
			continue
		}
		if _, duplicate := now[in.MotionID]; duplicate {
			now[in.MotionID] = reflectionPose{}
		} else {
			now[in.MotionID] = reflectionPose{in.Transform, in.Mesh, in.Submesh}
		}
	}
	for j := len(order) - 1; j >= 0; j-- {
		in := &p.Instances[r.rt.instOrder[order[j]]]
		m := mgl32.Ident4()
		if id := in.MotionID; id != 0 {
			a, b := now[id], old[id]
			if a.mesh == 0 || a.mesh != b.mesh || a.part != b.part || a.model.Det() == 0 {
				m = mgl32.Mat4{}
			} else if a.model != b.model {
				m = b.model.Mul4(a.model.Inv())
			}
		}
		for row := range 3 {
			v := m.Row(row)
			data = appendFloats(data, v[:]...)
		}
	}
	return data
}

func (h *reflectionHistory) resolve(r *Renderer, t *viewTargets, ctx *gfx.PassContext) error {
	if err := r.layerSurface(&h.guide, "rt.specular", t.bw, t.bh); err != nil {
		return err
	}
	pipe, err := r.cache.Get(fullscreenKey(rtResolveGuide, 0, hdrFormat))
	if err != nil {
		return err
	}
	drawLayer(ctx, "rt.specular", h.guide, pipe, t.rtResolve, t.w, t.h)
	return nil
}

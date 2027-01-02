package render

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A single read of the packed source serves every actor. Only the posed
// mesh (and therefore the welds, silhouette and cut) belongs to the draw.
type displacedRest struct {
	words                     int
	vertices, indices, deltas []uint32
}

type displacedPose struct {
	revision uint64
	joints   []mgl32.Mat4
	active   []byte
}

// displacedPrior is the pose of the frame before, while it differs from this
// one, for the motion vectors.
type displacedPrior struct {
	base             *displacedBase // nil without one
	model            mgl32.Mat4
	vertices, params gfx.BufferID
	group            gfx.BindGroupID
	lost             bool // that pose had other faces, so the surfaces cannot be compared
}

func (o *displacedPrior) forget(r *Renderer) {
	if o.base != nil {
		o.base.free(r)
	}
	r.Defer(o.group.Resource())
	o.base, o.group, o.lost = nil, 0, false
}

func (key displacedKey) prepare(vertices []uint32, words int, indices []uint32) *displacedMesh {
	m := newDisplacedMesh(vertices, words, key.uv, indices, key.texels, key.cells)
	if key.world > 0 {
		for i := range m.edges {
			e := &m.edges[i]
			e.bits = spacingBits(e.along.Len() * key.world)
		}
	}
	return m
}

// Resolve exactly the weights selected for drawing, before subdivision. A
// GPU clip can be sampled for just this actor without changing the packet.
func (d *displacedDraw) updatePose(r *Renderer, p *gfx.FramePacket, i int, m *mesh, key displacedKey, rest *displacedRest) (bool, error) {
	d.prior.forget(r)
	in := &p.Instances[i]
	var joints []mgl32.Mat4
	if m.joints != 0 {
		if in.Palette == 0 || uint64(in.Palette) > uint64(len(p.Palettes)) {
			return false, fmt.Errorf("missing palette %d", in.Palette)
		}
		pal := p.Palettes[in.Palette-1]
		if pal.Count < m.joints || uint64(pal.First)+uint64(pal.Count) > uint64(len(p.Joints)) {
			return false, fmt.Errorf("invalid palette %d", in.Palette)
		}
		if pal.First+pal.Count > gfx.MaxFrameJoints {
			return false, nil
		}
		if a := &r.animation; a.gpu {
			joints = make([]mgl32.Mat4, pal.Count)
			a.samplePalette(p, int(in.Palette-1), joints)
		} else {
			joints = p.Joints[pal.First:][:m.joints]
		}
	}
	var active []byte
	if targets := m.morphs; targets != nil {
		if targets.baked != nil && in.Play != 0 {
			active = playActive(p, in.Play, targets.baked.clips)
			if active == nil {
				return false, fmt.Errorf("invalid baked play %d", in.Play)
			}
			play := p.Plays[in.Play-1]
			if !finite(play.Blend, play.Start, play.Speed, play.NextStart, play.NextSpeed) {
				return false, fmt.Errorf("invalid play timing")
			}
		} else if in.Morphs.Count != 0 && targets.baked == nil {
			if uint64(in.Morphs.First)+uint64(in.Morphs.Count) > uint64(len(p.Morphs)) {
				return false, fmt.Errorf("invalid morph range for instance %d", i)
			}
			var scratch morphs
			state := r.packWeightSet(&scratch, p.Morphs[in.Morphs.First:][:in.Morphs.Count], targets.targets)
			active = rayActive(state.state, scratch.data)
		}
	}
	var revision uint64
	if stream := m.deformation; stream != nil {
		revision = stream.live.revision
	}
	if d.pose != nil && d.pose.revision == revision && d.base.mesh != nil && slices.Equal(d.pose.joints, joints) && slices.Equal(d.pose.active, active) {
		return true, nil
	}
	// A stream has the same fixed topology and UVs as its rest mesh.
	// Use its host mirror, lazily evaluated once per revision even on GPU.
	if stream := m.deformation; stream != nil && revision != 0 {
		copyRest := *rest
		copyRest.vertices = wordsOf(stream.live.host())
		rest = &copyRest
	}
	vertices := rest.pose(joints, active, m.morphs != nil && m.morphs.baked != nil)
	if len(vertices) == 0 {
		return false, nil
	}
	b := &displacedBase{ready: key.prepare(vertices, rest.words, rest.indices)}
	if err := b.finish(r); err != nil {
		return false, err
	}
	if b.bad {
		return false, nil
	}
	// The levels of the edges go on as long as the edges are the same.
	same := d.pose != nil && slices.Equal(d.base.mesh.faces, b.mesh.faces)
	switch {
	case same && in.MotionID != 0 && r.objectMotion():
		d.prior.base, d.prior.model = d.base, d.model
	case d.pose != nil:
		d.base.free(r)
		d.prior.lost = true
	}
	if !same {
		d.levels, d.raised = nil, false
	}
	d.base = b
	d.pose = &displacedPose{revision: revision, joints: slices.Clone(joints), active: slices.Clone(active)}
	d.epoch, d.changed = 0, true
	r.Defer(d.group.Resource())
	d.group = 0
	// encode refreshes the bounds. Keep the cut buffers and acceleration
	// structure until we know whether the edge subdivision changed.
	return true, nil
}

func (src *displacedRest) pose(joints []mgl32.Mat4, active []byte, baked bool) []uint32 {
	stride := src.words
	if len(joints) > 0 {
		stride += 8
	}
	vertices := make([]uint32, len(src.vertices)/stride*src.words)
	for i := range len(vertices) / src.words {
		record := src.vertices[i*stride:][:stride]
		vec := func(at int) mgl32.Vec3 {
			return mgl32.Vec3{math.Float32frombits(record[at]), math.Float32frombits(record[at+1]), math.Float32frombits(record[at+2])}
		}
		v, t := rtVertex{vec(0), vec(3)}, vec(8)
		if len(active) > 0 {
			if baked {
				v = v.baked(uint32(i), src.deltas, active)
			} else {
				v = v.morphSurface(uint32(i), src.deltas, active, &t)
			}
		}
		if len(joints) > 0 {
			var inf gfx.Influence
			for k := range 4 {
				inf.Joints[k] = uint16(math.Float32frombits(record[src.words+k])) & (gfx.MaxPaletteJoints - 1)
				inf.Weights[k] = math.Float32frombits(record[src.words+4+k])
			}
			v = v.skinSurface(inf, joints, &t)
		}
		if !finite(v.pos[:]...) || !finite(v.normal[:]...) || !finite(t[:]...) {
			return nil
		}
		if v.normal.LenSqr() > 1e-20 {
			v.normal = v.normal.Normalize()
		}
		out := vertices[i*src.words:][:src.words]
		copy(out, record)
		for k := range 3 {
			out[k], out[3+k], out[8+k] = math.Float32bits(v.pos[k]), math.Float32bits(v.normal[k]), math.Float32bits(t[k])
		}
	}
	return vertices
}

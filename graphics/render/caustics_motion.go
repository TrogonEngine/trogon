package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A focused spot follows the beam, not the paint on the receiving object.
// Track the three motions separately. Only rigid translations preserve our
// estimate of the previous surface normal and refracting interface.
type causticPart struct {
	id       uint64
	ordinal  int
	mesh     gfx.MeshID
	material gfx.MaterialID
	part     uint32
}

type causticPose struct {
	part     causticPart
	basis    mgl32.Mat3
	centre   mgl32.Vec3
	deformed bool
}

func causticObject(p *gfx.FramePacket, i int) causticPose {
	in := &p.Instances[i]
	key := causticPart{id: in.MotionID, mesh: in.Mesh, material: in.Material, part: in.Submesh}
	if key.id == 0 {
		key.ordinal = i
	}
	return causticPose{key, in.Transform.Mat3(), in.Transform.Col(3).Vec3(), in.Palette != 0 || in.Morphs.Count != 0 || in.Play != 0}
}

type causticBeam struct {
	caster   causticPose
	incident mgl32.Vec3
	distance float32 // zero for directional sources
	source   int
	light    gfx.Light
	valid    bool
}

type causticMotion struct {
	openings  [16]gpuRayOpening
	beam      causticBeam
	receivers []causticPose
	reject    bool
	pictures  [2]uint64
}

func (r *Renderer) singleBeam(p *gfx.FramePacket) causticBeam {
	c := &r.caustics
	if len(c.casters) != 1 || len(c.lamps) != 1 || !c.casters[0].glass {
		return causticBeam{}
	}
	o := c.casters[0]
	index := int(r.rt.instOrder[r.rt.tlas.order[o.slot]])
	b := causticBeam{caster: causticObject(p, index), source: c.lamps[0].index}
	b.caster.centre = o.sphere.Vec3()
	if b.source == -1 {
		b.incident = p.Sun.Direction
		b.light.Color = p.Sun.Color
		b.light.Radius = p.Sun.Angle
	} else if b.source >= 0 {
		b.light = p.Lights[b.source]
		b.incident = b.caster.centre.Sub(b.light.Position)
		b.distance = b.incident.Len()
		b.light.Position = mgl32.Vec3{}
	}
	if !b.caster.deformed && b.incident.LenSqr() > 1e-8 {
		b.incident = b.incident.Normalize()
		b.valid = true
	}
	return b
}

// g.last.frame guards the snapshot on submission failure or a skipped view.
// Pairs and the motion header are rebuilt together every time the view draws.
func (g *causticTargets) trackBeams(r *Renderer, p *gfx.FramePacket) {
	m := &g.motion
	old, b := m.beam, r.singleBeam(p)
	m.beam = b
	var pictures [2]uint64
	for _, k := range g.lamps {
		if p.Lights[k].Image != 0 {
			s := &r.shared.images
			pictures = [2]uint64{s.rowRevision, s.texelRevision}
			break
		}
	}
	// Different pictures can have exactly the same mean and light record.
	m.reject = m.pictures != pictures
	m.pictures = pictures
	head := g.head[4*causticMotionAt:]
	moved := g.still == 0 || old != b
	n := 0
	for _, box := range r.caustics.receivers {
		cur := causticObject(p, box.instance)
		var prev causticPose
		found := false
		for _, o := range m.receivers {
			if cur.part == o.part {
				if found {
					m.reject = true
				}
				prev, found = o, true
			}
		}
		if !found || cur.deformed || prev.deformed || prev.basis != cur.basis {
			m.reject = true
			continue
		}
		if prev.centre == cur.centre {
			continue
		}
		if n == 8 {
			m.reject = true
			break
		}
		at := head[(16+12*n)*4:]
		putFloats(at, box.lo[:])
		putFloats(at[16:], box.hi[:])
		delta := prev.centre.Sub(cur.centre)
		putFloats(at[32:], delta[:])
		n++
	}
	m.receivers = m.receivers[:0]
	for _, box := range r.caustics.receivers {
		m.receivers = append(m.receivers, causticObject(p, box.instance))
	}
	if !moved && n == 0 && !m.reject {
		return
	}
	g.still = 0
	// Beams that stay in place need no reprojection. The filter only drops
	// the history of what no longer shines there.
	if g.held && n == 0 && !m.reject {
		putU32(head[12:], 2)
		return
	}
	// An unresolved mixture of independently moving beams has no single
	// valid reprojection. Do not blend that frame into a displaced focus.
	if !b.valid || !old.valid || b.caster.part != old.caster.part || b.caster.basis != old.caster.basis ||
		b.source != old.source || b.light != old.light || b.incident.Dot(old.incident) < .94 {
		m.reject = true
	}
	if m.reject {
		return
	}
	putFloats(head, b.caster.centre[:])
	putU32(head[12:], 1)
	putFloats(head[16:], old.caster.centre[:])
	putU32(head[28:], uint32(n))
	putFloats(head[32:], b.incident[:])
	putF32(head[44:], b.distance)
	putFloats(head[48:], old.incident[:])
	putF32(head[60:], old.distance)
}

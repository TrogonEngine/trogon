package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Keep a small set of likely receiving surfaces for estimating the
// importance of a beam. No GPU readback or visibility decision depends
// on this proxy. In particular a missed box still gets launch samples.
type causticReceiver struct {
	instance int
	lo, hi   mgl32.Vec3
	area     float32
}

func (c *causticPipelines) noteReceiver(eye, lo, hi mgl32.Vec3, instance int) {
	const limit = 24
	size := hi.Sub(lo)
	area := size.LenSqr() / max(.01, lo.Add(hi).Mul(.5).Sub(eye).LenSqr())
	if !(area > 0) || !finite(area) {
		return
	}
	n := len(c.receivers)
	if n == limit {
		if c.receivers[n-1].area >= area {
			return
		}
	} else {
		c.receivers = append(c.receivers, causticReceiver{})
		n++
	}
	i := n - 1
	for i > 0 && c.receivers[i-1].area < area {
		c.receivers[i] = c.receivers[i-1]
		i--
	}
	c.receivers[i] = causticReceiver{instance, lo, hi, area}
}

// Test the outgoing axis of a transmissive caster against each padded
// box, accounting for the total light range along the bent path. Use a
// generous second footprint for rays deflected away from that axis.
func (b causticReceiver) intersects(o, d mgl32.Vec3, reach, pad float32) bool {
	start := float32(0)
	for i := range 3 {
		lo, hi := b.lo[i]-pad-o[i], b.hi[i]+pad-o[i]
		if mgl32.Abs(d[i]) < 1e-7 {
			if lo > 0 || hi < 0 {
				return false
			}
			continue
		}
		a, z := lo/d[i], hi/d[i]
		start, reach = max(start, min(a, z)), min(reach, max(a, z))
		if start > reach {
			return false
		}
	}
	return reach >= start
}

func (c *causticPipelines) pairWorth(p *gfx.FramePacket, l causticLamp, o causticCaster) float32 {
	if l.index == causticMesh || l.index == causticSky {
		return l.worth * o.worth
	}
	origin, radius := o.sphere.Vec3(), o.sphere[3]
	var d mgl32.Vec3
	var w, reach float32
	if l.index < 0 {
		w, d, reach = luminance(p.Sun.Color), p.Sun.Direction, 1e30
	} else {
		light := &p.Lights[l.index]
		w = causticWorth(light, o.sphere)
		d = origin.Sub(light.Position)
		reach = lightReach(light) - d.Len() + radius
	}
	w *= o.worth
	// Metal needs the hit normal, which is unknown until the trace.
	if w <= 0 || !o.glass || len(c.receivers) == 0 || d.LenSqr() < 1e-12 {
		return w
	}
	d = d.Normalize()
	confidence := float32(.015625)
	for _, box := range c.receivers {
		if box.intersects(origin, d, reach, radius*.5) {
			return w
		}
		if confidence < .2 && box.intersects(origin, d, reach, radius*1.5) {
			confidence = .2
		}
	}
	return w * confidence
}

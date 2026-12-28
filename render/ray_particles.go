package render

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Particle discs must remain visible to off-camera rays. Use a separate
// threaded BVH so neither native triangle refits nor the eight storage
// bindings depend on a changing population of short-lived particles.
type rayParticles struct {
	tree  bvhBuilder
	cards []gfx.Billboard
	data  []byte
}

func (a *rayParticles) add(p *gfx.FramePacket, q gfx.Billboard) {
	if !finite(q.GaussianDepth) || q.HalfSize[0] <= 0 || q.HalfSize[1] <= 0 || !finite(q.HalfSize[0], q.HalfSize[1], q.Spin) || !finite(q.Position[:]...) || !finite(q.Color[:]...) {
		return
	}
	blend := lookOf(p, &q).Blend
	if blend == gfx.ParticleUnseen || q.Color[3] <= 0 && blend != gfx.ParticlePremultiplied {
		return
	}
	radius := q.HalfSize.Len()
	if q.GaussianDepth > 0 {
		if !finite(q.Right[:]...) || !finite(q.Up[:]...) || q.Right.Cross(q.Up).Len() < 1e-5 {
			return
		}
		radius = 3 * max(q.GaussianDepth, q.HalfSize[0], q.HalfSize[1])
	}
	extent := mgl32.Vec3{radius, radius, radius}
	a.cards = append(a.cards, q)
	a.tree.lo = append(a.tree.lo, q.Position.Sub(extent))
	a.tree.hi = append(a.tree.hi, q.Position.Add(extent))
}

func rayEffectRandom(n uint32) float32 {
	h := (n ^ (n >> 16)) * 0x7feb352d
	h = (h ^ (h >> 15)) * 0x846ca68b
	return float32((h^(h>>16))>>8)/8388608 - 1
}

// Mirror the analytic birth and trajectory used by cs_effects. Screen
// depth collisions have no offscreen depth and use the uncollided path.
func (a *rayParticles) emitter(p *gfx.FramePacket, e *gfx.GPUEmitter, eye mgl32.Vec3) {
	if e.Mesh != 0 || p.Tick < e.StartTick || e.Lifetime == 0 || e.Count == 0 || e.Count > 256 {
		return
	}
	elapsed := p.Tick - e.StartTick
	if e.Burst && elapsed >= uint64(e.Lifetime) {
		return
	}
	time := (float32(elapsed%uint64(e.Lifetime)) + p.Alpha) / 60
	life := float32(e.Lifetime) / 60
	ratio := orOne(e.Significance)
	if e.Distance > 0 {
		ratio *= min(1, max(0, 2-2*e.Origin.Sub(eye).Len()/e.Distance))
	}
	count := min(e.Count, uint32(math.Ceil(float64(ratio*float32(e.Count)))))
	for j := range count {
		seed := e.Seed + j*7
		if e.Ribbon {
			seed = e.Seed
		}
		start, v := e.Origin, e.Velocity
		for k := range 3 {
			start[k] += e.Spread[k] * rayEffectRandom(seed+1+uint32(k))
			v[k] += e.Jitter[k] * rayEffectRandom(seed+4+uint32(k))
		}
		t, trail := time, e.TrailSeconds
		if e.Ribbon {
			trail = life / float32(count)
			t = trail * float32(j+1)
		} else if !e.Burst {
			u := time/life + .5*rayEffectRandom(seed) + .5
			t = (u - float32(math.Floor(float64(u)))) * life
		}
		pathAt := func(t float32) mgl32.Vec3 {
			accel := e.Acceleration
			if e.FieldSize > 0 {
				mid := start.Add(v.Mul(.5 * t)).Add(accel.Mul(.125 * t * t)).Sub(e.Origin).Mul(1 / e.FieldSize)
				field := e.Field
				for axis := range 3 {
					f := min(1, max(0, mid[axis]+.5))
					for k := range 4 >> axis {
						field[k] = field[2*k].Mul(1 - f).Add(field[2*k+1].Mul(f))
					}
				}
				accel = accel.Add(field[0])
			}
			return start.Add(v.Mul(t)).Add(accel.Mul(.5 * t * t))
		}
		u := t / life
		q := gfx.Billboard{Position: pathAt(t), HalfSize: e.Start.Mul(1 - u).Add(e.End.Mul(u)), Color: e.Color, Look: e.Look, Age: u, Seconds: t, Seed: .5*rayEffectRandom(seed) + .5}
		if !e.Ribbon {
			q.Color[3] *= 1 - u
		}
		if trail > 0 {
			axis := q.Position.Sub(pathAt(max(0, t-trail)))
			if length := axis.Len(); length > 1e-6 {
				q.Position = q.Position.Sub(axis.Mul(.5))
				q.Up = axis.Mul(1 / length)
				q.HalfSize[1] = length * .5
			}
		}
		a.add(p, q)
	}
}

func particleCoverage(id gfx.TextureID) coverageKey {
	return coverageKey{maps: [5]gfx.TextureID{id}}
}

// A node has bounds, a relative escape address and the leaf count.
// Leaf records follow their node. Branch children are consecutive subtrees.
func (a *rayParticles) flatten(i uint32, p *gfx.FramePacket, r *Renderer) {
	n := a.tree.nodes[i]
	first := len(a.data)
	a.data = appendFloats(a.data, n.lo[0], n.lo[1], n.lo[2], 0, n.hi[0], n.hi[1], n.hi[2], 0)
	putU32(a.data[first+28:], n.count)
	if n.count == 0 {
		a.flatten(n.leftOrFirst, p, r)
		a.flatten(n.leftOrFirst+1, p, r)
	} else {
		for _, j := range a.tree.order[n.leftOrFirst : n.leftOrFirst+n.count] {
			q := &a.cards[j]
			look := lookOf(p, q)
			a.data = appendFloats(a.data, q.Position[0], q.Position[1], q.Position[2], float32(look.Blend),
				q.Right[0], q.Right[1], q.Right[2], q.HalfSize[0], q.Up[0], q.Up[1], q.Up[2], q.HalfSize[1])
			a.data = appendFloats(a.data, q.Color[:]...)
			a.data = appendFloats(a.data, float32(math.Cos(float64(q.Spin))), float32(math.Sin(float64(q.Spin))), q.GaussianDepth, 0)
			if slot := r.looks.slot(q.Look); slot != 0 && look.Texture != 0 && q.GaussianDepth <= 0 {
				if head := r.rt.coverage.headers[particleCoverage(look.Texture)]; head != 0 {
					putU32(a.data[len(a.data)-4:], head)
					base := (slot - 1) * lookFloats * 4
					a.data = append(a.data, r.looks.data[base:base+20]...)
					a.data = appendFloats(a.data, q.Age, q.Seconds, q.Seed)
				}
			}
		}
	}
	putU32(a.data[first+12:], uint32((len(a.data)-first)/4))
}

func (r *Renderer) prepareRayParticles(p *gfx.FramePacket, t *viewTargets, v *gfx.View, index int) error {
	t.rayParticles = 0
	a := &r.rt.particles
	a.cards, a.tree.lo, a.tree.hi, a.data = a.cards[:0], a.tree.lo[:0], a.tree.hi[:0], a.data[:0]
	for _, q := range p.Billboards {
		a.add(p, q)
	}
	if len(p.GPUEmitters) > 0 {
		eye := v.View.Inv().Col(3).Vec3()
		for i := range p.GPUEmitters {
			a.emitter(p, &p.GPUEmitters[i], eye)
		}
	}
	if len(a.cards) > 0 {
		a.tree.build(4)
		a.flatten(0, p, r)
	}
	pixels := r.traceBytes(t.bw, t.bh)
	need := uint64(len(a.data))
	if need+pixels > r.cullLimit() {
		return fmt.Errorf("render: reflected particle buffer exceeds limits: %w", gfx.ErrUnsupported)
	}
	if t.rtOut == 0 || need > t.rtParticleBytes {
		for _, g := range []gfx.BindGroupID{t.rtTrace[0].id, t.rtTrace[1].id, t.rtResolve} {
			r.Defer(g.Resource())
		}
		t.rtTrace = [2]rayTraceGroup{}
		t.rtResolve = 0
		r.Defer(t.rtOut.Resource())
		t.rtOut = 0
		t.rtParticleBytes = min(r.cullLimit()-pixels, need+need/2)
		t.rtParticleBytes &^= 3
		// A new result buffer starts with empty reservoirs.
		if err := r.rtTargets(t, fmt.Sprintf("view%d", index)); err != nil {
			return err
		}
	}
	if need > 0 {
		t.rayParticles = uint32(pixels / 4)
		return r.dev.WriteBuffer(t.rtOut, pixels, a.data)
	}
	return nil
}

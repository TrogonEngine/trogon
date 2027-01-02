package render

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Particle discs must remain visible to off-camera rays. Use a separate
// threaded BVH so neither native triangle refits nor the eight storage
// bindings depend on a changing population of short-lived particles.
type rayParticles struct {
	boltFirst int
	treeBytes int
	tree      bvhBuilder
	cards     []gfx.Billboard
	data      []byte
}

func (a *rayParticles) add(p *gfx.FramePacket, q gfx.Billboard) {
	if q.GaussianDepth > 0 || q.HalfSize[0] <= 0 || q.HalfSize[1] <= 0 || !finite(q.HalfSize[0], q.HalfSize[1], q.Spin) || !finite(q.Position[:]...) || !finite(q.Color[:]...) {
		return
	}
	blend := lookOf(p, &q).Blend
	if blend == gfx.ParticleUnseen || q.Color[3] <= 0 && blend != gfx.ParticlePremultiplied {
		return
	}
	radius := q.HalfSize.Len()
	extent := mgl32.Vec3{radius, radius, radius}
	a.cards = append(a.cards, q)
	a.tree.lo = append(a.tree.lo, q.Position.Sub(extent))
	a.tree.hi = append(a.tree.hi, q.Position.Add(extent))
}

// Add the exact leader and branch segments already selected for raster.
// A reflected ray constructs its own facing direction at intersection.
func (a *rayParticles) bolts(s *strikeState, v *gfx.View, h uint32) {
	a.boltFirst = len(a.cards)
	if s.count == 0 {
		return
	}
	eye := v.View.Inv().Col(3).Vec3()
	pixel := mgl32.Abs(v.Proj.Inv()[5]) / float32(max(1, h))
	for i := range s.count {
		record := s.data[i*boltStride:]
		from, to := readStreamVec(record), readStreamVec(record[16:])
		axis := to.Sub(from)
		length := axis.Len()
		if length < 1e-5 {
			continue
		}
		center := from.Add(to).Mul(.5)
		width := readStreamFloat(record[12:])
		// Include the soft tails and a pixel footprint for distant strokes.
		radius := 14 * max(width, 2*pixel*center.Sub(eye).Len())
		extent := mgl32.Vec3{radius, radius, radius}
		for j := range 3 {
			extent[j] += .5 * mgl32.Abs(axis[j])
		}
		a.cards = append(a.cards, gfx.Billboard{Position: center, Up: axis.Mul(1 / length), HalfSize: mgl32.Vec2{width, length * .5}, Color: readStreamVec(record[32:]).Vec4(1)})
		a.tree.lo = append(a.tree.lo, center.Sub(extent))
		a.tree.hi = append(a.tree.hi, center.Add(extent))
	}
}

func rayEffectRandom(n uint32) float32 {
	h := (n ^ (n >> 16)) * 0x7feb352d
	h = (h ^ (h >> 15)) * 0x846ca68b
	return float32((h^(h>>16))>>8)/8388608 - 1
}

// Mirror the analytic birth and trajectory used by cs_effects. Screen
// depth collisions have no offscreen depth and use the uncollided path.
func (a *rayParticles) emitter(r *Renderer, p *gfx.FramePacket, e *gfx.GPUEmitter, eye mgl32.Vec3) {
	if e.Mesh == 0 {
		r.forEachEffect(p, e, eye, func(q gfx.Billboard) { a.add(p, q) })
	}
}

func (r *Renderer) forEachEffect(p *gfx.FramePacket, e *gfx.GPUEmitter, eye mgl32.Vec3, visit func(gfx.Billboard)) {
	if p.Tick < e.StartTick || e.Lifetime == 0 || e.Count == 0 || e.Count > gfx.MaxEmitterParticles {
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
	solids, nsolids := r.effectSolids(p, e)
	premultiplied := e.Mesh == 0 && lookOf(p, &gfx.Billboard{Look: e.Look}).Blend == gfx.ParticlePremultiplied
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
		pos, _ := effectWorldPath(pathAt, solids[:nsolids], life, t, e.Restitution)
		q := gfx.Billboard{Position: pos, HalfSize: e.Start.Mul(1 - u).Add(e.End.Mul(u)), Color: e.Color, Look: e.Look}
		q.Age, q.Seconds, q.Seed = u, t, .5*rayEffectRandom(seed)+.5
		if !e.Ribbon && !(e.Mesh != 0 && e.PreserveOpacity) {
			if premultiplied {
				q.Color = q.Color.Mul(1 - u)
			} else {
				q.Color[3] *= 1 - u
			}
		}
		if trail > 0 {
			tail, _ := effectWorldPath(pathAt, solids[:nsolids], life, max(0, t-trail), e.Restitution)
			axis := q.Position.Sub(tail)
			if length := axis.Len(); length > 1e-6 {
				q.Position = q.Position.Sub(axis.Mul(.5))
				q.Up = axis.Mul(1 / length)
				q.HalfSize[1] = length * .5
			}
		}
		visit(q)
	}
}

// A node has bounds, a relative escape address and the leaf count.
// Leaf records follow their node. Branch children are consecutive subtrees.
func (a *rayParticles) flatten(i uint32, r *Renderer, p *gfx.FramePacket) {
	n := a.tree.nodes[i]
	first := len(a.data)
	a.data = appendFloats(a.data, n.lo[0], n.lo[1], n.lo[2], 0, n.hi[0], n.hi[1], n.hi[2], 0)
	putU32(a.data[first+28:], n.count)
	if n.count == 0 {
		a.flatten(n.leftOrFirst, r, p)
		a.flatten(n.leftOrFirst+1, r, p)
	} else {
		for _, j := range a.tree.order[n.leftOrFirst : n.leftOrFirst+n.count] {
			q := &a.cards[j]
			if int(j) >= a.boltFirst {
				// Negative mode denotes a glowing line. No atlas payload.
				a.data = appendFloats(a.data, q.Position[0], q.Position[1], q.Position[2], -1, 0, 0, 0, q.HalfSize[0],
					q.Up[0], q.Up[1], q.Up[2], q.HalfSize[1], q.Color[0], q.Color[1], q.Color[2], 1, 1, 0, 0)
				continue
			}
			look := lookOf(p, q)
			a.data = appendFloats(a.data, q.Position[0], q.Position[1], q.Position[2], float32(look.Blend),
				q.Right[0], q.Right[1], q.Right[2], q.HalfSize[0], q.Up[0], q.Up[1], q.Up[2], q.HalfSize[1])
			a.data = appendFloats(a.data, q.Color[:]...)
			a.data = appendFloats(a.data, float32(math.Cos(float64(q.Spin))), float32(math.Sin(float64(q.Spin))))
			header := r.rt.coverage.headers[r.rayImage(look.Texture)]
			a.data = appendFloats(a.data, math.Float32frombits(header))
			if header != 0 {
				grid, flags := particleGrid(r, &look)
				a.data = appendFloats(a.data, grid[:]...)
				a.data = appendFloats(a.data, float32(flags), q.Age, q.Seconds, q.Seed)
			}
		}
	}
	putU32(a.data[first+12:], uint32((len(a.data)-first)/4))
}

// Exclude any specular-motion records appended after the tree.
func (a *rayParticles) payload() []byte { return a.data[:a.treeBytes] }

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
			a.emitter(r, p, &p.GPUEmitters[i], eye)
		}
	}
	a.bolts(&r.strikes, v, t.h)
	if len(a.cards) > 0 {
		a.tree.build(4)
		a.flatten(0, r, p)
	}
	a.treeBytes = len(a.data)
	pixels := r.traceBytes(t.bw, t.bh)
	if len(a.data) > 0 {
		t.rayParticles = uint32(pixels / 4)
	}
	extra := uint64(0)
	if r.adapter.SpecularGuides && t.role == roleOutput {
		a.data = t.taa.reflection.appendPlacements(r, p, t.taa.write, a.data)
		t.taa.reflection.offset = uint32((pixels + uint64(len(a.data))) / 4)
		extra = 24 * uint64((t.bw+1)/2) * uint64((t.bh+1)/2)
	}
	need := uint64(len(a.data)) + extra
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
		t.rtParticleBytes = min(r.cullLimit()-pixels, need+uint64(len(a.data))/2)
		t.rtParticleBytes &^= 3
		// A new result buffer starts with empty reservoirs.
		if err := r.rtTargets(t, fmt.Sprintf("view%d", index)); err != nil {
			return err
		}
	}
	if len(a.data) > 0 {
		return r.dev.WriteBuffer(t.rtOut, pixels, a.data)
	}
	return nil
}

// SnapshotMeshEmitters expands the current analytic mesh particles into
// rigid instances for reflections, shadows and path tracing. Pass the
// result to Render in place of the source packet. The first view chooses
// distance LOD. The input is unchanged and other arrays are shared.
// Effects requiring screen collisions, smoke feedback or child impacts stay
// on the GPU, since they cannot be reconstructed from the clock alone.
func (r *Renderer) SnapshotMeshEmitters(p *gfx.FramePacket) (*gfx.FramePacket, error) {
	if p == nil || len(p.Views) == 0 {
		return nil, fmt.Errorf("render: particle snapshot needs a view")
	}
	var next *gfx.FramePacket
	for i := range p.GPUEmitters {
		e := &p.GPUEmitters[i]
		if e.Mesh == 0 || e.DepthCollision || e.SmokeDrag > 0 || e.Impact.Limit > 0 {
			if next != nil {
				next.GPUEmitters = append(next.GPUEmitters, *e)
			}
			continue
		}
		if next == nil {
			copyPacket := *p
			next = &copyPacket
			next.Instances = slices.Clone(p.Instances)
			next.GPUEmitters = slices.Clone(p.GPUEmitters[:i])
			next.Revision = 0
		}
		if _, err := r.emitter(p, e); err != nil {
			return nil, err
		}
		m, _ := r.meshes.Get(meshHandle(e.Mesh))
		basis := e.MeshBasis
		if basis == (mgl32.Mat3{}) {
			basis = mgl32.Ident3()
		}
		eye := p.Views[0].View.Inv().Col(3).Vec3()
		r.forEachEffect(p, e, eye, func(q gfx.Billboard) {
			if q.HalfSize[0] <= 0 || q.HalfSize[1] <= 0 {
				return
			}
			pose := basis.Mat4()
			if speed := e.AngularVelocity.Len(); speed > 0 {
				pose = mgl32.HomogRotate3D(speed*q.Seconds, e.AngularVelocity.Mul(1/speed)).Mul4(pose)
			}
			pose = pose.Mul4(mgl32.Scale3D(q.HalfSize[0], q.HalfSize[1], q.HalfSize[0]))
			pose.SetCol(3, q.Position.Vec4(1))
			for j := range m.submeshes {
				mat := e.Material
				if e.Submaterials[j] != 0 {
					mat = e.Submaterials[j]
				}
				next.Instances = append(next.Instances, gfx.Instance{Mesh: e.Mesh, Material: mat, Submesh: uint32(j), Transform: pose, Color: q.Color, Channels: p.Environment.ParticleChannels})
			}
		})
	}
	if next == nil {
		return p, nil
	}
	return next, nil
}

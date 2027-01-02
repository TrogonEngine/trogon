package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
)

// Reserve authored solids first. Fill remaining slots by distance from
// the emitter to the nearest point of each box, independent of the view.
func (r *Renderer) effectSolids(p *gfx.FramePacket, e *gfx.GPUEmitter) (out [8]gfx.ParticleCollider, n int) {
	for _, box := range e.Colliders {
		if box != (gfx.ParticleCollider{}) {
			out[n] = box
			n++
		}
	}
	if !e.WorldCollision || n == len(out) {
		return
	}
	fixed := n
	var distances [8]float32
	for i := range p.Instances {
		in := &p.Instances[i]
		if mat, ok := r.material(in.Material); ok && (mat.blend || waterShader(mat.lit.Shader)) {
			continue
		}
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok {
			continue
		}
		b := casterBox(&in.Transform, m)
		if !b.valid() {
			continue
		}
		var d2 float32
		for j, x := range e.Origin {
			b.half[j] = max(b.half[j], .0005)
			delta := max(0, abs32(x-b.center[j])-b.half[j])
			d2 += delta * delta
		}
		at := n
		for at > fixed && d2 < distances[at-1] {
			at--
		}
		if at == len(out) {
			continue
		}
		// The parts of a model all have the box of its whole mesh.
		solid, known := gfx.ParticleCollider{Center: b.center, Half: b.half}, false
		for k := at - 1; k >= fixed && distances[k] == d2; k-- {
			known = known || out[k] == solid
		}
		if known {
			continue
		}
		n = min(len(out), n+1)
		copy(out[at+1:n], out[at:n-1])
		copy(distances[at+1:n], distances[at:n-1])
		out[at] = solid
		distances[at] = d2
	}
	return
}

// Match fx_intersect. A segment that starts inside may leave the solid.
func effectHit(origin, delta mgl32.Vec3, c gfx.ParticleCollider) (float32, mgl32.Vec3) {
	var normal mgl32.Vec3
	p := origin.Sub(c.Center)
	if c.Radius > 0 {
		a, b, q := delta.LenSqr(), p.Dot(delta), p.LenSqr()-c.Radius*c.Radius
		disc := b*b - a*q
		if a < 1e-15 || disc < 0 || q < 0 || b >= 0 {
			return 2, normal
		}
		t := (-b - float32(math.Sqrt(float64(disc)))) / a
		return t, p.Add(delta.Mul(t)).Normalize()
	}
	near, far := float32(-1), float32(1)
	for j, x := range p {
		if abs32(delta[j]) < 1e-9 {
			if abs32(x) > c.Half[j] {
				return 2, normal
			}
			continue
		}
		a, b := (-c.Half[j]-x)/delta[j], (c.Half[j]-x)/delta[j]
		if t := min(a, b); t > near {
			near = t
			normal = mgl32.Vec3{}
			normal[j] = 1
			if delta[j] > 0 {
				normal[j] = -1
			}
		}
		far = min(far, max(a, b))
	}
	if near < 0 || near > far {
		return 2, normal
	}
	return near, normal
}

type effectContact struct {
	at, normal mgl32.Vec3
	age        float32
}

func effectWorldPath(path func(float32) mgl32.Vec3, solids []gfx.ParticleCollider, life, t, restitution float32) (mgl32.Vec3, effectContact) {
	pos := path(t)
	if len(solids) > 0 {
		origin := path(0)
		dt := life / 16
		for j := range 16 {
			from := float32(j) * dt
			if from >= t {
				break
			}
			end := path(from + dt)
			line := end.Sub(origin)
			closest := float32(2)
			var normal mgl32.Vec3
			for _, box := range solids {
				u, n := effectHit(origin, line, box)
				if u >= 0 && u < closest {
					closest, normal = u, n
				}
			}
			hit := from + dt*closest
			if closest <= 1 && hit <= t {
				point := origin.Add(line.Mul(closest))
				pos = pos.Add(normal.Mul(.005 + (1+restitution)*max(0, point.Sub(pos).Dot(normal))))
				return pos, effectContact{point, normal, hit}
			}
			origin = end
		}
	}
	return pos, effectContact{age: -1}
}

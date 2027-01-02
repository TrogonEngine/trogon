package surfaces

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
)

// LeafGround samples the uppermost support at packet coordinates.
// Normal points up from the terrain or water. Zero means level ground.
type LeafGround func(x, z float32) (height float32, normal mgl32.Vec3, water bool)

type LeafPhase uint8

const (
	LeafAttached LeafPhase = iota
	LeafAirborne
	LeafGrounded
	LeafFloating
)

// LeafCycle follows one Plant. Its origin is the leaf attachment and
// its local Y is the blade normal. Retain this value across frames.
// The initial release captures the bent pose and wind for that season.
type LeafCycle struct {
	SecondsPerYear float64
	Wind           mgl32.Vec2
	Ground         LeafGround
	release        float64
	initial        gfx.Instance
	wind           mgl32.Vec2
	seed           float64
	started        bool
	landed         bool
	contact        float64
	support        mgl32.Vec3
	normal         mgl32.Vec3
	water          bool
	checked        float64
}

// Append replaces Plant.Append when litter is wanted. It appends exactly
// one instance, with the same motion ID throughout. Released is true on
// the first observation of a release, even if the tick crossed its time.
func (l *LeafCycle) Append(packet *gfx.FramePacket, p *Plant, year float64, limit float32) (phase LeafPhase, released bool) {
	if p.attached(year) {
		p.Append(packet, year, limit)
		return LeafAttached, false
	}
	when := p.DropYear(year)
	if year < when {
		when = p.DropYear(year - 1)
	}
	if !l.started || l.release != when {
		l.started, l.release, l.initial, l.wind = true, when, p.leafPose(when, limit), l.Wind
		l.landed, l.checked = false, 0
		l.seed = hash(int(p.Seed), 43) * 2 * math.Pi
		released = true
	}
	duration := l.SecondsPerYear
	if duration <= 0 {
		duration = 120
	}
	age := max(0., (year-when)*duration)
	l.land(age)
	inst := l.initial
	phase = LeafAirborne
	t := age
	if l.landed && age >= l.contact {
		t = l.contact
		phase = LeafGrounded
		if l.water {
			phase = LeafFloating
		}
	}
	at := l.position(t)
	if phase != LeafAirborne {
		at = l.support
		if phase == LeafFloating && l.Ground != nil {
			h, n, water := l.Ground(at[0], at[2])
			if water {
				at[1] = h
				l.normal = n
			}
		}
	}
	if t > 0 {
		spin := mgl32.HomogRotate3DY(float32(t * 2.8))
		roll := float32(.6 * (math.Sin(l.seed+t*6) - math.Sin(l.seed)))
		inst.Transform = spin.Mul4(mgl32.HomogRotate3DX(roll)).Mul4(inst.Transform)
	}
	if phase != LeafAirborne {
		n := l.normal
		if n.LenSqr() < 1e-8 {
			n = mgl32.Vec3{0, 1, 0}
		}
		// Settle over 150 ms without a jump in orientation.
		inst.Transform = settleBlade(inst.Transform, n.Normalize(), float32(smooth((age-t)/.15)))
	}
	inst.Transform.SetCol(3, at.Vec4(1))
	packet.Instances = append(packet.Instances, inst)
	return
}

// Terminal fall speed 2 m/s. Integrating the drag analytically makes
// playback independent of frame rate and allows direct timeline seeks.
func (l *LeafCycle) position(t float64) mgl32.Vec3 {
	q := l.initial.Transform.Col(3).Vec3()
	travel := float32(t + math.Expm1(-2*t)/2)
	q[0] += travel*l.wind[0] + float32(.1*(math.Sin(l.seed+3*t)-math.Sin(l.seed)))
	q[2] += travel*l.wind[1] + float32(.1*(math.Cos(l.seed+2*t)-math.Cos(l.seed)))
	q[1] -= float32(2 * (t + math.Expm1(-4.905*t)/4.905))
	return q
}

func (l *LeafCycle) land(age float64) {
	if l.landed {
		return
	}
	sample := func(t float64) (mgl32.Vec3, float32, mgl32.Vec3, bool) {
		p := l.position(t)
		if l.Ground == nil {
			return p, 0, mgl32.Vec3{0, 1, 0}, false
		}
		h, n, w := l.Ground(p[0], p[2])
		return p, h, n, w
	}
	// Fixed intervals and a final bisection avoid stepping through a bank.
	// Skip unbounded work on malformed deep terrain.
	for steps := 0; l.checked < age && steps < 8192; steps++ {
		lo, hi := l.checked, l.checked+1./60
		p, h, _, _ := sample(hi)
		if p[1] <= h {
			for range 14 {
				mid := (lo + hi) * .5
				v, y, _, _ := sample(mid)
				if v[1] <= y {
					hi = mid
				} else {
					lo = mid
				}
			}
			p, h, n, w := sample(hi)
			p[1] = h
			l.contact, l.support, l.normal, l.water, l.landed = hi, p, n, w, true
			return
		}
		l.checked = hi
	}
}

func settleBlade(model mgl32.Mat4, n mgl32.Vec3, f float32) mgl32.Mat4 {
	up := model.Col(1).Vec3()
	if up.LenSqr() < 1e-10 {
		return model
	}
	up = up.Normalize()
	if up.Dot(n) < 0 {
		n = n.Mul(-1)
	}
	axis := up.Cross(n)
	if axis.LenSqr() < 1e-10 {
		return model
	}
	angle := float32(math.Atan2(float64(axis.Len()), float64(up.Dot(n))))
	return mgl32.HomogRotate3D(angle*f, axis.Normalize()).Mul4(model)
}

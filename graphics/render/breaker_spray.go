package render

import (
	"errors"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// BreakerSpray tracks a square of water at fixed world samples, independent
// of the moving ocean mesh. Min is packet XZ. Translate it when rebasing.
// Count caps live droplets. Use one field per patch and frame sequence.
type BreakerSpray struct {
	Min         mgl32.Vec2
	Side, Count int
	Spacing     float32
	Seed        uint64
	prev, now   []float32
	time        float64
	origin      [2]float64
	spacing     float32
	drops       []sprayDrop
}

type sprayDrop struct {
	pos, vel          mgl32.Vec3
	age, life, radius float32
}

// Append follows Ocean.Append. The first frame establishes crest velocities.
// Rewinds and gaps above 250 ms start a new sequence.
func (s *BreakerSpray) Append(p *gfx.FramePacket, o *Ocean, f OceanFrame) error {
	if p == nil || o == nil || !o.uploaded || o.r == nil || o.r.closed || o.seconds != f.Seconds || s.Side < 3 || s.Side > 512 || s.Count < 0 || s.Count > 1<<20 || !(s.Spacing >= .1 && s.Spacing <= 10) || !finite(s.Min[:]...) || !finite(p.Environment.Wind.Velocity[:]...) {
		return errors.New("render: invalid breaker field or ocean frame")
	}
	n, h := s.Side, s.Spacing
	at := func(i int) mgl32.Vec2 { return s.Min.Add(mgl32.Vec2{float32(i%n) * h, float32(i/n) * h}) }
	delta := f.Seconds - s.time
	dt := float32(delta)
	origin := [2]float64{float64(s.Min[0]) + f.Origin[0], float64(s.Min[1]) + f.Origin[1]}
	if len(s.prev) != n*n || h != s.spacing || delta < 0 || delta > .25 || math.Abs(origin[0]-s.origin[0]) > .001 || math.Abs(origin[1]-s.origin[1]) > .001 {
		s.prev, s.now = make([]float32, n*n), make([]float32, n*n)
		s.drops = s.drops[:0]
		dt = 0
	}
	s.spacing, s.time, s.origin = h, f.Seconds, origin
	for i := range s.now {
		x := at(i)
		y, ok := o.HeightAt(x[0], x[1])
		if !ok {
			y = float32(math.NaN())
		}
		s.now[i] = y
	}
	wind := p.Environment.Wind.Velocity.Mul(1 - f.Calm)
	live := s.drops[:0]
	for _, d := range s.drops {
		d.age += dt
		if d.age >= d.life || len(live) >= s.Count {
			continue
		}
		// Ballistic motion with horizontal drag toward the air velocity.
		drag := float32(math.Exp(-3 * delta))
		for axis, k := range [2]int{0, 2} {
			v := d.vel[k] - wind[axis]
			d.pos[k] += wind[axis]*dt + v*(1-drag)/3
			d.vel[k] = wind[axis] + v*drag
		}
		d.pos[1] += dt * (d.vel[1] - 4.905*dt)
		d.vel[1] -= 9.81 * dt
		if y, ok := o.HeightAt(d.pos[0]+s.Min[0], d.pos[2]+s.Min[1]); ok && d.pos[1] > y {
			live = append(live, d)
		}
	}
	s.drops = live
	if dt > 0 && f.Calm < 1 && len(live) < s.Count {
		rng := rand.New(rand.NewPCG(s.Seed, math.Float64bits(f.Seconds)))
		// A rotating start stops the same edge monopolising a full pool.
		start := rng.IntN(n * n)
		for j := range n * n {
			i := (j + start) % (n * n)
			if i < n || i >= n*(n-1) || i%n == 0 || i%n == n-1 {
				continue
			}
			y := s.now[i]
			// At a translating crest, the time derivative of the slope has
			// the propagation direction, even as vertical speed crosses zero.
			lap := 4*y - s.now[i-1] - s.now[i+1] - s.now[i-n] - s.now[i+n]
			if !(lap > .045*h*h) {
				continue
			}
			x := at(i)
			level := f.Surface(x[0], x[1])
			depth := float32(60)
			if f.Bed != nil {
				depth = level - f.Bed(x[0], x[1])
			}
			if f.Water != nil {
				if _, d, _, ok := f.Water.Sample(x[0], x[1]); ok {
					depth = d
				}
			}
			crest := y - level
			if !(crest > .035 && depth > .025) {
				continue
			}
			rate := func(k int) float32 { return (s.now[k] - s.prev[k]) / dt }
			vy := rate(i)
			travel := mgl32.Vec2{rate(i+1) - rate(i-1), rate(i+n) - rate(i-n)}.Mul(.5 * h / lap)
			speed := travel.Len()
			if !(speed > .25 && vy > -.6 && speed < 35) {
				continue
			}
			// Deep-water steepness squared is crest height times curvature.
			// A shallow crest can also break by exceeding its depth limit.
			excess := max(crest*lap/(h*h)-.14, crest/depth-.39)
			if excess <= 0 {
				continue
			}
			count := int(min(12, dt*55*h*h*min(2, excess*5)*min(1, speed*.4)*(1-f.Calm)) + rng.Float32())
			for range count {
				v := travel.Mul(min(1, 5/speed) * (.33 + .4*rng.Float32()))
				d := sprayDrop{pos: mgl32.Vec3{x[0] - s.Min[0], y + .025, x[1] - s.Min[1]}, vel: mgl32.Vec3{v[0] + rng.Float32() - .5, 1.1 + min(2, max(0, vy)) + 2*rng.Float32(), v[1] + rng.Float32() - .5}, life: .32 + .48*rng.Float32(), radius: .012 + .034*rng.Float32()}
				s.drops = append(s.drops, d)
				if len(s.drops) == s.Count {
					break
				}
			}
			if len(s.drops) == s.Count {
				break
			}
		}
	}
	s.prev, s.now = s.now, s.prev
	for _, d := range s.drops {
		x := d.pos.Add(mgl32.Vec3{s.Min[0], 0, s.Min[1]})
		p.Billboards = append(p.Billboards, gfx.Billboard{Position: x, Center: x, HalfSize: mgl32.Vec2{d.radius, d.radius}, Color: mgl32.Vec4{.8, .92, 1, .78 * (1 - d.age/d.life)}})
	}
	return nil
}

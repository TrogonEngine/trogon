package physics_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// height is a surface in world coordinates.
type height func(x, z float64) float64

func flat(float64, float64) float64 { return 0 }

// slope rises along +X by an angle.
func slope(angle float64) height {
	return func(x, _ float64) float64 { return x * math.Tan(angle) }
}

// hills are smooth, at most .6 steep, and 12 m apart.
func hills(x, z float64) float64 {
	const k = 2 * math.Pi / 12
	return .5 * (math.Sin(k*x) + math.Cos(k*z))
}

// ground cuts a ground out of h.
func ground(x, z, step float32, w, d int, h height) physics.Ground {
	g := physics.Ground{Origin: vec3{x, 0, z}, Spacing: step, Width: w, Depth: d, Layer: 1}
	for j := range d {
		for i := range w {
			g.Heights = append(g.Heights, float32(h(float64(x)+float64(i)*float64(step), float64(z)+float64(j)*float64(step))))
		}
	}
	return g
}

// groundID is never the ID of an entity of these tests.
func groundID(n int) uuid.UUID { return uuid.UUID{byte(n * 37), 1: byte(n), 6: 0x70, 8: 0x80, 9: 1} }

// terrain covers the square from -8 n to 8 n m with grounds of 8 m and half
// metre cells that share their edges.
func (sc *scene) terrain(n int, h height) {
	sc.t.Helper()
	for k := range 4 * n * n {
		sc.ground(k, ground(float32(k%(2*n)-n)*8, float32(k/(2*n)-n)*8, .5, 17, 17, h))
	}
}

func (sc *scene) ground(n int, g physics.Ground) {
	sc.t.Helper()
	if err := sc.sp.SetGround(groundID(n), g); err != nil {
		sc.t.Fatal(err)
	}
}

func TestGroundsAreKept(t *testing.T) {
	sc := newScene(t)
	if ids := sc.sp.GroundIDs(nil); len(ids) != 0 {
		t.Fatalf("a new space has the grounds %v", ids)
	}
	want := []uuid.UUID{}
	for _, n := range []int{5, 2, 9, 2} {
		sc.ground(n, ground(float32(n), 0, 1, 3, 2, flat))
		if !slices.Contains(want, groundID(n)) {
			want = append(want, groundID(n))
		}
	}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if got := sc.sp.GroundIDs([]uuid.UUID{{1}}); !slices.Equal(got[1:], want) || got[0] != (uuid.UUID{1}) {
		t.Errorf("grounds %v, want %v", got, want)
	}
	if g, ok := sc.sp.Ground(groundID(9)); !ok || g.Origin != (vec3{9, 0, 0}) || len(g.Heights) != 6 {
		t.Errorf("ground 9: %+v %v", g, ok)
	}
	if !sc.sp.RemoveGround(groundID(9)) || sc.sp.RemoveGround(groundID(9)) {
		t.Error("a ground is not removed exactly once")
	}
	if _, ok := sc.sp.Ground(groundID(9)); ok {
		t.Error("a removed ground is there")
	}

	hash := sc.w.StateHash()
	bad := ground(0, 0, 1, 2, 2, flat)
	bad.Heights[3] = float32(math.NaN())
	if err := sc.sp.SetGround(groundID(2), bad); core.CodeOf(err) != core.CodeInvalid || !strings.Contains(err.Error(), groundID(2).String()) {
		t.Errorf("a NaN height: %v", err)
	}
	if err := sc.sp.SetGround(uuid.UUID{}, ground(0, 0, 1, 2, 2, flat)); core.CodeOf(err) != core.CodeInvalid {
		t.Errorf("the zero ID: %v", err)
	}
	if sc.w.StateHash() != hash {
		t.Error("a refused ground changed the state hash")
	}
}

// A body held by friction rests on a slope at its own distance, across the
// grid and whatever the seams, and falls asleep there. Without friction it
// slides at g sin a, with no speed across.
func TestBodiesOnAPlaneSlope(t *testing.T) {
	const angle = .4
	n := vec3{-float32(math.Sin(angle)), float32(math.Cos(angle)), 0}
	tilt := mgl32.QuatRotate(angle, vec3{0, 0, 1})
	shapes := []struct {
		name string
		c    physics.Collider
		rot  quat
		off  float32 // of its centre from the surface
	}{
		{"ball", ball(.3), ident(), .3},
		{"cube", cube(.4), tilt, .4},
		{"plank", box(vec3{1.2, .1, .4}), tilt, .1},
		{"capsule", capsule(.2, .8), tilt.Mul(mgl32.QuatRotate(math.Pi/2, vec3{1, 0, 0})), .2},
	}
	for _, s := range shapes {
		for _, grip := range []bool{true, false} {
			sc := newScene(t)
			sc.terrain(2, slope(angle))
			// Its centre over the corner of four grounds.
			from := n.Mul(s.off)
			e := sc.body(1, from, s.rot, s.c, func(b *physics.RigidBody) {
				b.Friction, b.LinearDamping, b.AngularDamping = 0, 0, 0
				if grip {
					b.Friction, b.LockRotation = 1, 7
				}
			})
			sc.tick(60)
			p, v := sc.pos(e), sc.rigid(e).LinearVelocity
			if d := p.Dot(n); !near(d, s.off, .011) {
				t.Errorf("%s (grip %v) is %v off the slope, want %v", s.name, grip, d, s.off)
			}
			if grip {
				if d := p.Sub(from).Len(); d > .02 || !sc.rigid(e).Sleeping {
					t.Errorf("%s slipped by %v, asleep %v", s.name, d, sc.rigid(e).Sleeping)
				}
				continue
			}
			want := vec3{-float32(math.Cos(angle)), -float32(math.Sin(angle)), 0}.Mul(9.81 * float32(math.Sin(angle)) * 60 * dt)
			if d := v.Sub(want).Len(); d > .05 {
				t.Errorf("%s slides at %v, want %v", s.name, v, want)
			}
		}
	}
}

// Sliding over the cells of level ground and from one ground to the next
// is as if there were none: the velocity and the height stay.
func TestGroundHasNoSeams(t *testing.T) {
	for _, at := range []float32{0, 4096} {
		sc := newScene(t)
		for k := range 16 {
			g := ground(float32(k%4-2)*8, float32(k/4-2)*8, .5, 17, 17, flat)
			g.Origin = g.Origin.Add(vec3{at, 3, at})
			sc.ground(k, g)
		}
		v := vec3{6, 0, .7}
		var es []world.Entity
		high := []float32{.3, .3, .2, .1}
		for i, c := range []physics.Collider{cube(.3), ball(.3), capsule(.2, .6), box(vec3{.7, .1, .5})} {
			rot := mgl32.QuatRotate(.3, vec3{0, 1, 0})
			if i == 2 {
				rot = rot.Mul(mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1}))
			}
			es = append(es, sc.body(2+i, vec3{at - 9, 3 + high[i], at - 6 + 3*float32(i)}, rot, c, func(b *physics.RigidBody) {
				b.LinearVelocity, b.Friction, b.LinearDamping = v, 0, 0
			}))
		}
		walker := sc.character(9, vec3{at - 9, 3.005, at + 6})
		was := sc.pos(walker)
		for k := range 150 {
			sc.walk(walker, vec3{6, 0, .7}, 1)
			now := sc.pos(walker)
			tol := float32(2e-4)
			if at > 0 { // rounding there
				tol = 2e-3
			}
			if d := now.Sub(was).Sub(v.Mul(dt)).Len(); d > tol && k > 0 {
				t.Fatalf("at %v, tick %d: the character moved by %v, want %v", at, k, now.Sub(was), v.Mul(dt))
			}
			if c := sc.char(walker); !c.OnFloor || c.FloorNormal != (vec3{0, 1, 0}) || !near(c.Velocity[0], 6, 1e-4) || !near(c.Velocity[2], .7, 1e-4) {
				t.Fatalf("at %v, tick %d: the character is %+v", at, k, c)
			}
			was = now
			for i, e := range es {
				b := sc.rigid(e)
				if d := b.LinearVelocity.Sub(v).Len(); d > .02 || b.AngularVelocity.Len() > .02 || !near(sc.pos(e)[1]-3, high[i], .006) {
					t.Fatalf("at %v, tick %d: body %d at %v goes %v and turns %v", at, k, i, sc.pos(e), b.LinearVelocity, b.AngularVelocity)
				}
			}
		}
	}
}

// A crest ahead is not felt before it is reached: not as something in the
// way, and not as something that turns the body.
func TestCrestsDoNotCatch(t *testing.T) {
	for _, fall := range []float64{.02, .3, 2} {
		sc := newScene(t)
		// Level, then down from x = .5, a line of the grid.
		sc.terrain(2, func(x, _ float64) float64 { return -fall * max(0, x-.5) })
		v := vec3{6, 0, .7}
		var es []world.Entity
		high := []float32{.3, .3, .2, .1}
		long := []float32{.3, 0, .3, .7} // how far each reaches ahead
		for i, c := range []physics.Collider{cube(.3), ball(.3), capsule(.2, .6), box(vec3{.7, .1, .5})} {
			rot := ident()
			if i == 2 {
				rot = mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1})
			}
			es = append(es, sc.body(2+i, vec3{-4, high[i], -6 + 3*float32(i)}, rot, c, func(b *physics.RigidBody) {
				b.LinearVelocity, b.Friction, b.LinearDamping = v, 0, 0
			}))
		}
		walker := sc.character(9, vec3{-4, .005, 6})
		for k := range 60 {
			was := sc.pos(walker)
			sc.walk(walker, v, 1)
			if d := sc.pos(walker).Sub(was); !near(d[0], v[0]*dt, 5e-4) || !near(d[2], v[2]*dt, 5e-4) || d[1] > 1e-4 {
				t.Fatalf("fall %v, tick %d: the character at %v moved by %v, want %v", fall, k, was, d, v.Mul(dt))
			}
			for i, e := range es {
				b, p := sc.rigid(e), sc.pos(e)
				if p[0]+long[i] < .5 && (b.LinearVelocity.Sub(v).Len() > .01 || b.AngularVelocity.Len() > .01) {
					t.Fatalf("fall %v, tick %d: body %d at %v goes %v and turns %v before the crest", fall, k, i, p, b.LinearVelocity, b.AngularVelocity)
				}
				if b.LinearVelocity[0] < v[0]-.01 || !near(b.LinearVelocity[2], v[2], .05) || b.LinearVelocity[1] > .01 {
					t.Fatalf("fall %v, tick %d: body %d at %v goes %v", fall, k, i, p, b.LinearVelocity)
				}
			}
		}
	}
}

// Grounds whose edges do not meet have a wall between them: to climb if it
// is low, to walk along if not, and to lean on.
func TestGroundEdges(t *testing.T) {
	for _, c := range []struct {
		step  float32
		climb bool
	}{{.005, true}, {.2, true}, {.6, false}, {5, false}} {
		for _, fine := range []float32{1, .25} { // the other may have another grid
			sc := newScene(t)
			sc.ground(1, ground(-8, -4, 1, 9, 9, flat))
			n := int(8/fine) + 1
			sc.ground(2, ground(0, -4, fine, n, n, func(float64, float64) float64 { return float64(c.step) }))
			e := sc.character(1, vec3{-1, .005, 0})
			sc.walk(e, vec3{3, 0, 1}, 60)
			p := sc.pos(e)
			if c.climb && (!near(p[1], c.step+.005, .006) || p[0] < 1.6 || !sc.char(e).OnFloor) {
				t.Errorf("a step of %v, cells of %v: ended at %v", c.step, fine, p)
			}
			if !c.climb && (!near(p[0], -.305, .002) || !near(p[1], .005, .001) || !near(p[2], 1, .02)) {
				t.Errorf("a wall of %v, cells of %v: ended at %v", c.step, fine, p)
			}
			if c.climb {
				continue
			}
			b := sc.body(2, vec3{-1, .3, -2}, ident(), cube(.3), func(b *physics.RigidBody) { b.LinearVelocity, b.Friction = vec3{5, 0, 0}, .1 })
			sc.tick(60)
			if p := sc.pos(b); p[0] > -.29 || !near(p[1], .3, .02) {
				t.Errorf("a cube thrown at a wall of %v, cells of %v, is at %v", c.step, fine, p)
			}
			if h, ok := sc.sp.RayCast(vec3{-2, .3, 1}, vec3{1, 0, 0}, 5, 1); !ok || h.Entity != groundID(2) || !near(h.Distance, 2, 1e-5) || h.Normal != (vec3{-1, 0, 0}) {
				t.Errorf("a ray at the wall: %+v %v", h, ok)
			}
		}
	}
}

// Casts without end, values without measure: nothing hangs or panics.
func TestGroundExtremes(t *testing.T) {
	inf, far := float32(math.Inf(1)), float32(math.MaxFloat32)
	sc := newScene(t)
	sc.terrain(2, hills)
	for _, d := range []vec3{{0, -1, 0}, {0, 1, 0}, {1, 0, 0}, {1e-6, -1, 0}, {1, -1e-6, 1}} {
		for _, o := range []vec3{{1, 20, 1}, {-1e7, 1e3, 0}, {100, -50, 3}} {
			h, ok := sc.sp.RayCast(o, d, inf, 1)
			s, hit := sc.sp.SphereCast(o, .5, d, inf, 1)
			if straight := d[1] == -1 && o[0] == 1; (ok && hit) != straight && (straight || d[1] >= 0 && o[1] > 5) {
				t.Errorf("from %v along %v: %v %v, %v %v", o, d, h, ok, s, hit)
			}
		}
	}
	for n, h := range []float32{far, -far, 1e20} {
		g := ground(-8, -8, 1, 17, 17, flat)
		for i := range g.Heights {
			g.Heights[i] *= h
			if i%3 == 0 {
				g.Heights[i] = h
			}
		}
		g.Origin[1] = h
		sc.ground(90+n, g)
	}
	e := sc.character(1, vec3{0, 1, 0})
	b := sc.body(2, vec3{3, 2, 0}, ident(), cube(.3), nil)
	sc.walk(e, vec3{1, 0, 1}, 5)
	sc.sp.RayCastAll(vec3{0, 5, 0}, vec3{1, -1, 0}, inf, physics.Filter{Mask: 1}, nil)
	sc.sp.OverlapBox(vec3{0, 1, 0}, ident(), vec3{1, 1, 1}, physics.Filter{Mask: 1}, nil)
	sc.sp.SphereCast(vec3{0, far, 0}, 1, vec3{0, -1, 0}, far, 1)
	for _, p := range []vec3{sc.pos(e), sc.pos(b)} {
		if p != p {
			t.Errorf("something is at %v", p)
		}
	}
}

// Over smooth hills a character keeps its speed over the ground and its
// feet on it, and a ball rolls without being thrown.
func TestSmoothHillsAreSmooth(t *testing.T) {
	sc := newScene(t)
	sc.terrain(3, hills)
	walker := sc.character(1, vec3{-20, float32(hills(-20, -11)) + .2, -11})
	sc.walk(walker, vec3{}, 30)
	was := sc.pos(walker)
	v := vec3{5, 0, 1.5}
	for k := range 420 {
		sc.walk(walker, v, 1)
		p := sc.pos(walker)
		d := p.Sub(was)
		if !near(d[0], v[0]*dt, 2e-3) || !near(d[2], v[2]*dt, 2e-3) || !sc.char(walker).OnFloor {
			t.Fatalf("tick %d at %v: moved by %v, want %v, on floor %v", k, p, d, v.Mul(dt), sc.char(walker).OnFloor)
		}
		// Its round foot touches beside its centre on a slope: by at most
		// r (1/cos a - 1) higher.
		if h := p[1] - float32(hills(float64(p[0]), float64(p[2]))); h < -.01 || h > .08 {
			t.Fatalf("tick %d: the feet are %v over the ground", k, h)
		}
		was = p
	}
	b := sc.body(2, vec3{-20, float32(hills(-20, 10)) + .5, 10}, ident(), ball(.4), func(b *physics.RigidBody) {
		b.LinearVelocity, b.LinearDamping, b.AngularDamping = vec3{4, 0, 0}, 0, 0
	})
	sc.tick(60)
	energy := func() float32 {
		r := sc.rigid(b)
		return r.LinearVelocity.Dot(r.LinearVelocity)/2 + .4*.16*r.AngularVelocity.Dot(r.AngularVelocity)/2 + 9.81*sc.pos(b)[1]
	}
	start := energy()
	for k := range 240 {
		sc.tick(1)
		p := sc.pos(b)
		if h := p[1] - float32(hills(float64(p[0]), float64(p[2]))); h < .38 || h > .6 {
			t.Fatalf("tick %d: the ball is %v over the ground at %v", k, h, p)
		}
	}
	if e := energy(); e > start+.2 || e < .75*start {
		t.Errorf("the ball went from %v J/kg to %v", start, e)
	}
}

// A character climbs up to its MaxSlope at its own speed, and no steeper.
func TestCharacterClimbsGround(t *testing.T) {
	for _, c := range []struct {
		angle  float64
		climbs bool
	}{{.3, true}, {.7, true}, {.75, true}, {.82, false}, {1.1, false}, {1.4, false}} {
		sc := newScene(t)
		// Level up to x = 0.
		sc.terrain(2, func(x, _ float64) float64 { return max(0, x*math.Tan(c.angle)) })
		e := sc.character(1, vec3{-2, .005, .2})
		sc.walk(e, vec3{3, 0, 0}, 120)
		p := sc.pos(e)
		if c.climbs {
			n := vec3{-float32(math.Sin(c.angle)), float32(math.Cos(c.angle)), 0}
			if !near(p[0], 4, .02) || !sc.char(e).OnFloor || sc.char(e).FloorNormal.Sub(n).Len() > 1e-3 {
				t.Errorf("slope %v: at %v, floor %v", c.angle, p, sc.char(e).FloorNormal)
			}
			// The centre of its foot is r + skin off the slope.
			if d := p.Add(vec3{0, .3, 0}).Dot(n); !near(d, .305, 5e-3) {
				t.Errorf("slope %v: %v off it", c.angle, d)
			}
		} else if p[1] > .06 || p[0] > .1 {
			t.Errorf("slope %v: climbed to %v", c.angle, p)
		}
	}
}

// Small, fast bodies do not go through, whatever they hit.
func TestNothingTunnelsThroughGround(t *testing.T) {
	r := rand.New(rand.NewPCG(8, 1))
	bumps := func(x, z float64) float64 { return .4*math.Sin(3*x)*math.Cos(2.6*z) + .3*math.Sin(7*x+z) }
	sc := newScene(t)
	sc.terrain(4, bumps)
	var es []world.Entity
	for i := range 60 {
		c := []physics.Collider{ball(.05), cube(.05), capsule(.04, .2), box(vec3{.3, .02, .2})}[i%4]
		c.Layer, c.Mask = 2, 1
		p := vec3{r.Float32()*16 - 8, 2 + r.Float32()*3, r.Float32()*16 - 8}
		v := vec3{r.Float32() - .5, -.3 - r.Float32(), r.Float32() - .5}.Normalize().Mul(float32(20 + 10*i%400))
		es = append(es, sc.body(1+i, p, mgl32.QuatRotate(r.Float32()*6, vec3{1, r.Float32(), 0}.Normalize()), c, func(b *physics.RigidBody) {
			b.LinearVelocity, b.Restitution = v, .3*float32(i%3)
		}))
	}
	for k := range 200 {
		sc.tick(1)
		for i, e := range es {
			p := sc.pos(e)
			if max(p[0], -p[0], p[2], -p[2]) > 31 {
				continue // over the edge of the world
			}
			h, ok := sc.sp.RayCast(vec3{p[0], 50, p[2]}, vec3{0, -1, 0}, 100, 1)
			if !ok || p[1] < h.Point[1]-.02 {
				t.Fatalf("tick %d: body %d is at %v, under %v", k, i, p, h.Point)
			}
		}
	}
}

// Crates dropped on a ridge stay out of it, however sharp it is. A few hit
// it so fast that they are a little inside for a moment.
func TestSharpRidgeHoldsCrates(t *testing.T) {
	for _, steep := range []float64{1.2, 2, 3} { // 50, 63 and 72 degrees
		for name, c := range map[string]physics.Collider{"box": cube(.25), "hull": hullOf(cubeMesh), "compound": compoundOf(cubeMesh)} {
			sc := hullScene(t)
			sc.terrain(2, func(x, _ float64) float64 { return 8 - steep*math.Abs(x) })
			c.Mask, c.Layer = 1, 2 // not each other
			r := rand.New(rand.NewPCG(1, 3))
			var crates [80]world.Entity
			for i := range crates {
				turn := mgl32.QuatRotate(r.Float32()*6, vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5}.Normalize())
				crates[i] = sc.body(i+1, vec3{r.Float32()*.4 - .2, 8.8, r.Float32()*24 - 12}, turn, c, nil)
				if name != "box" {
					sc.xf(crates[i]).Scale = vec3{.5, .5, .5}
				}
			}
			deep := map[world.Entity]bool{}
			for range 90 {
				sc.tick(1)
				for _, e := range crates {
					if len(sc.sp.OverlapBox(sc.pos(e), sc.xf(e).Rotation, vec3{.15, .15, .15}, physics.Filter{Mask: 1}, nil)) > 0 {
						deep[e] = true
					}
				}
			}
			if len(deep) > 1 {
				t.Errorf("%d of %d (%s) went more than 10 cm into a ridge with sides of %v", len(deep), len(crates), name, steep)
			}
		}
	}
}

// Crates thrown on ridges that reach their centres slide off them: none
// hangs in the air with the speed that it gains, and none goes through.
func TestThrownCratesDoNotHang(t *testing.T) {
	ridges := func(x, _ float64) float64 { return math.Abs(math.Mod(x+80, 1) - .5) }
	for _, seed := range []uint64{0, 3, 9, 12} {
		r := rand.New(rand.NewPCG(seed, 3))
		sc := newScene(t)
		sc.terrain(2, ridges)
		var crates [40]world.Entity
		for i := range crates {
			c := box(vec3{.1 + r.Float32()*.5, .1 + r.Float32()*.5, .1 + r.Float32()*.5})
			c.Mask, c.Layer = 1, 2 // not each other
			x, z := r.Float32()*24-12, r.Float32()*24-12
			at := vec3{x, float32(ridges(float64(x), 0)) + 2 + r.Float32()*6, z}
			turn := mgl32.QuatRotate(r.Float32()*6, vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5}.Normalize())
			crates[i] = sc.body(i+1, at, turn, c, func(b *physics.RigidBody) {
				b.LinearVelocity = vec3{r.Float32()*8 - 4, -r.Float32() * 8, r.Float32()*8 - 4}
			})
		}
		sc.tick(600)
		var was [len(crates)]vec3
		for i, e := range crates {
			was[i] = sc.pos(e)
		}
		sc.tick(60)
		for i, e := range crates {
			p, v := sc.pos(e), sc.rigid(e).LinearVelocity.Len()
			if v > 1 && p.Sub(was[i]).Len() < .01 {
				t.Errorf("seed %d: crate %d hangs at %v with %v m/s", seed, i+1, p, v)
			}
			if inside := max(p[0], -p[0], p[2], -p[2]) < 15.9; inside && p[1] < 0 {
				t.Errorf("seed %d: crate %d is at %v, under all of the ground", seed, i+1, p)
			}
		}
	}
}

// What ends up below the surface is in the ground, and comes up.
func TestGroundIsSolidBelow(t *testing.T) {
	sc := newScene(t)
	sc.terrain(1, hills)
	top := float32(hills(1.2, 2.3))
	in := physics.Filter{Mask: 1}
	for _, deep := range []float32{.02, 1, 30, 900} {
		p := vec3{1.2, top - deep, 2.3}
		if h, ok := sc.sp.RayCast(p, vec3{.3, 1, 0}, 5, 1); !ok || h.Distance != 0 || h.Point != p {
			t.Errorf("a ray from %v below: %+v %v", deep, h, ok)
		}
		if h, ok := sc.sp.SphereCast(p, .1, vec3{0, -1, 0}, 5, 1); !ok || h.Distance != 0 {
			t.Errorf("a sphere going down from %v below: %+v %v", deep, h, ok)
		}
		if a, b, c := sc.sp.OverlapSphere(p, 0, in, nil), sc.sp.OverlapCapsule(p, p.Sub(vec3{0, 1, 0}), .2, in, nil),
			sc.sp.OverlapBox(p, ident(), vec3{.01, .01, .01}, in, nil); len(a) != 1 || len(b) != 1 || len(c) != 1 {
			t.Errorf("%v below: the overlaps are %v, %v and %v", deep, a, b, c)
		}
		if _, ok := sc.sp.PlaceSphere(p, vec3{1.2, top, 2.3}, .1, 1); ok {
			t.Errorf("placed a sphere from %v below", deep)
		}
	}
	e := sc.character(1, vec3{1.2, top - 3, 2.3})
	sc.walk(e, vec3{}, 3)
	if p := sc.pos(e); p[1] < float32(hills(float64(p[0]), float64(p[2])))-.01 || p.Sub(vec3{1.2, top, 2.3}).Len() > .3 {
		t.Errorf("a character 3 m below came out at %v, want %v", p, top)
	}
	for i, c := range []physics.Collider{ball(.2), cube(.2), capsule(.1, .4), box(vec3{.5, .05, .3})} {
		b := sc.body(2+i, vec3{-5 + 2*float32(i), float32(hills(-5+2*float64(i), -4)) - 1, -4}, ident(), c, func(b *physics.RigidBody) { b.AngularDamping = 3 })
		for k := range 240 {
			was := sc.pos(b)[1]
			sc.tick(1)
			if p := sc.pos(b); k < 10 && p[1] <= was {
				t.Fatalf("body %d goes from %v to %v", i, was, p)
			}
		}
		if p := sc.pos(b); p[1] < float32(hills(float64(p[0]), float64(p[2]))) {
			t.Errorf("body %d ended at %v, below the surface", i, p)
		}
	}
}

// A platform that comes down on a character finds the ground under it.
func TestCrushedAgainstGround(t *testing.T) {
	sc := newScene(t)
	sc.terrain(1, flat)
	lid := sc.solid(1, vec3{0, 2.2, 0}, ident(), kinematic(box(vec3{1, .2, 1})))
	e := sc.character(2, vec3{0, .005, 0})
	sc.tick(2)
	var got []physics.Crushed
	for range 30 {
		sc.xf(lid).Position[1] -= .02
		sc.tick(1)
		got = append(got, sc.sp.Crushed()...)
	}
	if len(got) == 0 || got[0].Character != id(2) || got[0].Pusher != id(1) || !slices.Contains(sc.sp.GroundIDs(nil), got[0].Obstacle) {
		t.Errorf("crushed: %v", got)
	}
	if y := sc.pos(e)[1]; y < -.01 {
		t.Errorf("pushed to %v, into the ground", y)
	}
}

func TestGroundLayers(t *testing.T) {
	sc := newScene(t)
	g := ground(-4, -4, 1, 9, 9, flat)
	g.Layer = 4
	sc.ground(1, g)
	on := sc.body(1, vec3{-2, .3, 0}, ident(), cube(.3), nil)
	off := sc.body(2, vec3{2, .3, 0}, ident(), cube(.3), nil)
	sc.s.Get(off, physics.ColliderComponentID).(*physics.Collider).Mask = 1
	sc.tick(30)
	if a, b := sc.pos(on)[1], sc.pos(off)[1]; !near(a, .3, .01) || b > -.5 {
		t.Errorf("the body that sees the ground is at %v, the other at %v", a, b)
	}
	for mask, want := range map[uint32]bool{1: false, 4: true, 6: true} {
		if _, ok := sc.sp.RayCast(vec3{0, 1, 0}, vec3{0, -1, 0}, 2, mask); ok != want {
			t.Errorf("ray with mask %d: %v", mask, ok)
		}
		if _, ok := sc.sp.CapsuleCast(vec3{0, 1, 0}, vec3{0, 2, 0}, .2, vec3{0, -1, 0}, 2, mask); ok != want {
			t.Errorf("capsule with mask %d: %v", mask, ok)
		}
		if got := sc.sp.OverlapSphere(vec3{}, .5, physics.Filter{Mask: mask}, nil); slices.Contains(got, groundID(1)) != want {
			t.Errorf("overlap with mask %d: %v", mask, got)
		}
		if got := sc.sp.RayCastAll(vec3{-4.5, .01, .5}, vec3{0, -1, 0}, 2, physics.Filter{Mask: mask}, nil); len(got) != 0 {
			t.Errorf("a ray beside the ground with mask %d: %v", mask, got)
		}
	}
}

// RayCastAll has one hit for each ground and everything else on the way.
func TestRayCastAllOverGrounds(t *testing.T) {
	sc := newScene(t)
	sc.terrain(2, hills)
	sc.solid(1, vec3{0, 0, .3}, ident(), box(vec3{.1, 5, 5}))
	sc.tick(1)
	o, d := vec3{-15, .2, .3}, vec3{1, 0, 0}
	hits := sc.sp.RayCastAll(o, d, 40, physics.Filter{Mask: 1}, nil)
	if len(hits) != 5 {
		t.Fatalf("%d hits: %v", len(hits), hits)
	}
	first, ok := sc.sp.RayCast(o, d, 40, 1)
	if !ok || hits[0] != first {
		t.Errorf("the first is %v, RayCast has %v", hits[0], first)
	}
	if !slices.IsSortedFunc(hits, func(a, b physics.Hit) int { return int(math.Copysign(1, float64(a.Distance-b.Distance))) }) {
		t.Errorf("not by distance: %v", hits)
	}
}

// A change of the ground is seen at once, and wakes what is over it.
func TestChangingGroundWakes(t *testing.T) {
	sc := newScene(t)
	sc.ground(1, ground(-8, -4, 1, 9, 9, flat))
	sc.ground(2, ground(0, -4, 1, 9, 9, flat))
	low := sc.body(1, vec3{-4, .5, 0}, ident(), cube(.5), nil)
	high := sc.body(2, vec3{-4, 1.5, 0}, ident(), cube(.5), nil)
	other := sc.body(3, vec3{4, .5, 0}, ident(), cube(.5), nil)
	sleeping := func() [3]bool {
		return [3]bool{sc.rigid(low).Sleeping, sc.rigid(high).Sleeping, sc.rigid(other).Sleeping}
	}
	sc.tick(90)
	if sleeping() != [3]bool{true, true, true} {
		t.Fatalf("asleep: %v", sleeping())
	}
	// The same ground again: they wake, and settle.
	g, _ := sc.sp.Ground(groundID(1))
	sc.ground(1, g)
	sc.tick(1)
	if sleeping() != [3]bool{false, false, true} {
		t.Errorf("after setting it again asleep: %v", sleeping())
	}
	sc.tick(90)
	// Half a metre higher.
	g.Origin[1] = .5
	sc.ground(1, g)
	if h, ok := sc.sp.RayCast(vec3{-4.7, 3, 0}, vec3{0, -1, 0}, 5, 1); !ok || h.Point[1] != .5 {
		t.Errorf("a ray before the step: %v %v", h, ok)
	}
	sc.tick(120)
	if a, b := sc.pos(low)[1], sc.pos(high)[1]; !near(a, 1, .02) || !near(b, 2, .02) {
		t.Errorf("raised to %v and %v, want 1 and 2", a, b)
	}
	if !sc.sp.RemoveGround(groundID(1)) {
		t.Fatal("no ground 1")
	}
	if _, ok := sc.sp.RayCast(vec3{-4.7, 3, 0}, vec3{0, -1, 0}, 5, 1); ok {
		t.Error("a ray hits a ground that is gone")
	}
	sc.tick(30)
	if a, b, c := sc.pos(low)[1], sc.pos(high)[1], sc.pos(other)[1]; a > 0 || b > 1 || !near(c, .5, .02) || !sc.rigid(other).Sleeping {
		t.Errorf("with the ground gone they are at %v, %v and %v", a, b, c)
	}
}

// A heap of everything dropped into a rough hollow stays over the surface
// and comes to rest.
func TestHeapSettlesOnGround(t *testing.T) {
	bowl := func(x, z float64) float64 { return .12*(x*x+z*z) + .15*math.Sin(5*x)*math.Cos(4*z) }
	sc := newScene(t)
	sc.terrain(1, bowl)
	r := rand.New(rand.NewPCG(2, 1))
	const n = 40
	for i := range n {
		c := []physics.Collider{cube(.3), ball(.3), capsule(.2, .5), box(vec3{.5, .1, .3})}[i%4]
		c.Layer = 2
		pos := vec3{r.Float32()*3 - 1.5, 1 + float32(i)*.2, r.Float32()*3 - 1.5}
		rot := mgl32.QuatRotate(r.Float32()*6, vec3{r.Float32(), 1, r.Float32()}.Normalize())
		sc.body(1+i, pos, rot, c, func(b *physics.RigidBody) { b.AngularDamping = .5 })
	}
	awake := n
	for k := 0; k < 25 && awake > 0; k++ {
		sc.tick(60)
		awake = 0
		for i := range n {
			e, _ := sc.s.Lookup(id(1 + i))
			if !sc.rigid(e).Sleeping {
				awake++
			}
			// The thinnest is .1 from its centre to its face.
			p := sc.pos(e)
			if h, ok := sc.sp.RayCast(p, vec3{0, -1, 0}, 12, 1); !ok || h.Distance < .07 {
				t.Fatalf("after %d s body %d is at %v, over %v", k+1, i, p, h)
			}
		}
	}
	if awake > 0 {
		t.Errorf("%d bodies still awake after 25 s", awake)
	}
}

// landslide is a busy scene on terrain whose far half comes and goes.
func landslide(t testing.TB, order func(i, n int) int) (*scene, func(k int)) {
	sc := newScene(t)
	h := func(x, z float64) float64 { return hills(x, z) + .1*math.Sin(5*x)*math.Sin(4*z) }
	pieces := func() []physics.Ground {
		var out []physics.Ground
		for k := range 16 {
			out = append(out, ground(float32(k%4-2)*8, float32(k/4-2)*8, .5, 17, 17, h))
		}
		return out
	}()
	for k := range 16 {
		n := order(k, 16)
		sc.ground(n, pieces[n])
	}
	for i := range 30 {
		c := []physics.Collider{cube(.3), ball(.3), capsule(.2, .5), box(vec3{.5, .15, .3})}[i%4]
		sc.body(1+i, vec3{2*float32(i%6) - 5, 2 + .5*float32(i/6), 2*float32(i%5) - 4}, mgl32.QuatRotate(float32(i), vec3{1, 1, 0}.Normalize()), c, nil)
	}
	sc.character(100, vec3{0, 1.5, 0})
	return sc, func(k int) {
		for range k {
			n := int(sc.app.Clock().Tick())
			for k := range 16 {
				switch i := order(k, 16); {
				case i%4 < 2:
				case n%100 == 40:
					sc.sp.RemoveGround(groundID(i))
				case n%100 == 60:
					sc.ground(i, pieces[i])
				}
			}
			walker, _ := sc.s.Lookup(id(100))
			a := float64(n) / 50
			sc.walk(walker, vec3{3 * float32(math.Cos(a)), 0, 3 * float32(math.Sin(a))}, 1)
		}
	}
}

func TestGroundReplayIsBitEqual(t *testing.T) {
	run := func(order func(i, n int) int) (out []uint64) {
		sc, step := landslide(t, order)
		out = append(out, sc.w.StateHash())
		for range 200 {
			step(1)
			out = append(out, sc.w.StateHash())
		}
		return out
	}
	want := run(func(i, _ int) int { return i })
	for name, order := range map[string]func(i, n int) int{
		"again": func(i, _ int) int { return i }, "reversed": func(i, n int) int { return n - 1 - i }, "mixed": func(i, n int) int { return i * 7 % n },
	} {
		got := run(order)
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: the state hash differs from tick %d", name, i)
				break
			}
		}
	}
}

func TestGroundCheckpointReplays(t *testing.T) {
	sc, step := landslide(t, func(i, _ int) int { return i })
	for _, at := range []int{30, 25} { // with all the grounds, and with half
		step(at)
		sc.ground(50, ground(-40, 0, 1, 3, 3, flat)) // not yet seen by a step
		saved, err := sc.w.CheckpointResources()
		if err != nil {
			t.Fatal(err)
		}
		tick, hash, ids := sc.app.Clock().Tick(), sc.w.StateHash(), sc.sp.GroundIDs(nil)
		run := func() (out []uint64) {
			for range 100 {
				step(1)
				out = append(out, sc.w.StateHash())
			}
			return out
		}
		want := run()
		for range 2 {
			sc.sp.RemoveGround(groundID(0))
			sc.ground(51, ground(40, 0, 1, 3, 3, flat))
			if err := sc.w.RestoreResources(saved); err != nil {
				t.Fatal(err)
			}
			sc.app.Clock().Restore(tick)
			if got := sc.w.StateHash(); got != hash || !slices.Equal(sc.sp.GroundIDs(nil), ids) {
				t.Fatalf("restored hash %x, want %x, grounds %v", got, hash, sc.sp.GroundIDs(nil))
			}
			if got := run(); !slices.Equal(got, want) {
				t.Fatal("the restored branch went another way")
			}
		}
	}
}

// The state hash covers every part of every ground.
func TestStateHashCoversGrounds(t *testing.T) {
	of := func(change func(*physics.Ground)) uint64 {
		sc := newScene(t)
		g := ground(0, 0, 1, 4, 3, hills)
		change(&g)
		sc.ground(1, g)
		sc.tick(1)
		return sc.w.StateHash()
	}
	seen := map[uint64]string{}
	for name, change := range map[string]func(*physics.Ground){
		"":        func(*physics.Ground) {},
		"height":  func(g *physics.Ground) { g.Heights[7] += 1e-6 },
		"origin":  func(g *physics.Ground) { g.Origin[1] = 1 },
		"spacing": func(g *physics.Ground) { g.Spacing = 2 },
		"turned":  func(g *physics.Ground) { g.Width, g.Depth = 3, 4 },
		"layer":   func(g *physics.Ground) { g.Layer = 2 },
	} {
		h := of(change)
		if other, ok := seen[h]; ok {
			t.Errorf("%q and %q have the same hash", name, other)
		}
		seen[h] = name
	}
	sc := newScene(t)
	sc.tick(1)
	empty := sc.w.StateHash()
	again := newScene(t)
	again.ground(1, ground(0, 0, 1, 4, 3, hills))
	again.sp.RemoveGround(groundID(1))
	again.tick(1)
	if again.w.StateHash() != empty {
		t.Error("a ground that is gone is still in the hash")
	}
}

func TestGroundStepAllocatesNothing(t *testing.T) {
	sc, step := landslide(t, func(i, _ int) int { return i })
	step(340) // the far half is back by 360 and gone by 440
	sc.tick(40)
	walker, _ := sc.s.Lookup(id(100))
	var hits []physics.Hit
	var ids []uuid.UUID
	if n := testing.AllocsPerRun(40, func() { sc.walk(walker, vec3{2, 0, 1}, 1) }); n != 0 {
		t.Errorf("a step on terrain allocates %v times", n)
	}
	query := func() {
		o, d := vec3{-15, 3, -15}, vec3{1, -.1, 1}
		sc.sp.RayCast(o, d, 60, 1)
		sc.sp.SphereCast(o, .5, d, 60, 1)
		sc.sp.CapsuleCast(o, o.Add(vec3{0, 1, 1}), .3, d, 60, 1)
		sc.sp.PlaceSphere(o, vec3{-15, 0, -15}, .3, 1)
		hits = sc.sp.RayCastAll(o, d, 60, physics.Filter{Mask: 1}, hits[:0])
		ids = sc.sp.OverlapSphere(vec3{}, 1, physics.Filter{Mask: 1}, ids[:0])
		ids = sc.sp.OverlapBox(vec3{}, ident(), vec3{2, 1, 1}, physics.Filter{Mask: 1}, ids[:0])
		ids = sc.sp.GroundIDs(ids[:0])
	}
	query()
	if n := testing.AllocsPerRun(40, query); n != 0 {
		t.Errorf("queries of terrain allocate %v times", n)
	}
}

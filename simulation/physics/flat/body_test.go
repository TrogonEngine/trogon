package flat

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

const g0 = 9.81

// crate is a 1 m default body, changed by opts.
func crate(n int, pos v2, opts ...func(*Body)) Body {
	b := DefaultBody()
	b.ID, b.Position = id(n), pos
	for _, o := range opts {
		o(&b)
	}
	return b
}

func shaped(s Shape) func(*Body)      { return func(b *Body) { b.Shape = s } }
func going(v v2) func(*Body)          { return func(b *Body) { b.Velocity = v } }
func rough(f float32) func(*Body)     { return func(b *Body) { b.Friction = f } }
func bouncy(r float32) func(*Body)    { return func(b *Body) { b.Restitution = r } }
func turnedBy(a float32) func(*Body)  { return func(b *Body) { b.Rotation = a } }
func undamped(b *Body)                { b.LinearDamping, b.AngularDamping = 0, 0 }
func weighing(kg float32) func(*Body) { return func(b *Body) { b.Mass = kg } }

// yard is a space with gravity, and bodies.
func yard(t testing.TB, cs []Collider, bs ...Body) *Space {
	t.Helper()
	s := space(t, cs...)
	if err := s.SetGravity(v2{0, -g0}); err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		if err := s.AddBody(b); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func floor() []Collider { return []Collider{rect(9000, -500, -1, 500, 0)} }

func run(t testing.TB, s *Space, n int) {
	t.Helper()
	for range n {
		step(t, s)
	}
}

func get(t testing.TB, s *Space, n int) Body {
	t.Helper()
	b, ok := s.Body(id(n))
	if !ok {
		t.Fatalf("no body %d", n)
	}
	return b
}

func TestMassOfShapes(t *testing.T) {
	// A rectangle and a triangle by their textbook formulas, the capsule by
	// summing slices of it.
	r, l := .3, 1.4
	area, inertia := 0.0, 0.0
	const n = 4000
	for i := range n {
		y := (float64(i)+.5)/n*(l+2*r) - (l/2 + r)
		half := r
		if d := math.Abs(y) - l/2; d > 0 {
			half = math.Sqrt(r*r - d*d)
		}
		da := 2 * half * (l + 2*r) / n
		area += da
		inertia += da * (y*y + half*half/3)
	}
	tri := poly3(t, v2{1, 1}, v2{4, 1}, v2{1, 3})
	for _, c := range []struct {
		name       string
		s          Shape
		m, i       float64
		x, y       float32
		density    float32
		tolerances float64
	}{
		{"circle", Circle(.5).Offset(v2{2, 1}), 3 * math.Pi * .25, 3 * math.Pi * .25 * .125, 2, 1, 3, 1e-6},
		{"box", Box(v2{1, .25}), 2 * 1, 2 * (4 + .25) / 12, 0, 0, 2, 1e-6},
		{"offset box", Box(v2{1, .25}).Offset(v2{0, 7}), 2 * 1, 2 * (4 + .25) / 12, 0, 7, 2, 1e-5},
		{"capsule", Capsule(v2{1, 0}, v2{1, 1.4}, .3), area, inertia, 1, .7, 1, 1e-4},
		{"triangle", tri, 3, 3 * (9 + 4) / 18.0, 2, 1 + 2/3.0, 1, 1e-6},
	} {
		m, err := c.s.Mass(c.density)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(float64(m.Mass)-c.m) > c.tolerances*c.m || math.Abs(float64(m.Inertia)-c.i) > c.tolerances*c.i || !nearV(m.Center, v2{c.x, c.y}, 1e-5) {
			t.Errorf("%s: %+v, want %v %v at %v %v", c.name, m, c.m, c.i, c.x, c.y)
		}
	}
	// A given mass scales the inertia.
	s := yard(t, nil, crate(1, v2{}, weighing(6)))
	if m, ok := s.BodyMass(id(1)); !ok || m.Mass != 6 || !near(m.Inertia, 1, 1e-6) {
		t.Errorf("a crate of 6 kg: %+v", m)
	}
	if _, err := Circle(0).Mass(1); err == nil {
		t.Error("a point has a mass")
	}
	if _, err := Circle(1).Mass(0); err == nil {
		t.Error("density 0")
	}
}

func TestSpun(t *testing.T) {
	for i := -4000; i <= 4000; i++ {
		a := float64(i) * .002
		r := spun(a)
		s, c := math.Sincos(a)
		if math.Abs(r.c-c) > 1e-15 || math.Abs(r.s-s) > 1e-15 {
			t.Fatalf("spun(%v) = %v, want %v %v", a, r, c, s)
		}
	}
}

func TestFreeFall(t *testing.T) {
	s := yard(t, nil, crate(1, v2{3, 100}, going(v2{2, 5})), crate(2, v2{0, 50}, func(b *Body) { b.GravityScale = -.5 }))
	run(t, s, 60)
	// The solver takes four steps a tick, each with the speed at its end.
	h := 1.0 / 240
	b := get(t, s, 1)
	want := v2{5, float32(100 + 5 - g0/2 - g0*h/2)}
	if !nearV(b.Position, want, 1e-3) || !nearV(b.Velocity, v2{2, 5 - g0}, 1e-4) || b.Rotation != 0 {
		t.Errorf("after 1 s: %v at %v, want %v", b.Position, b.Velocity, want)
	}
	if b := get(t, s, 2); !near(b.Position[1], float32(50+g0/4), .02) {
		t.Errorf("gravity scale -0.5: at %v", b.Position)
	}
}

func TestDamping(t *testing.T) {
	s := space(t)
	b := crate(1, v2{}, going(v2{10, 0}), func(b *Body) { b.LinearDamping, b.AngularDamping, b.AngularVelocity = 1, 2, 5 })
	if err := s.AddBody(b); err != nil {
		t.Fatal(err)
	}
	run(t, s, 60)
	if b = get(t, s, 1); !near(b.Velocity[0], 10/math.E, .02) || !near(b.AngularVelocity, 5/math.E/math.E, .02) {
		t.Errorf("after 1 s: %v %v", b.Velocity, b.AngularVelocity)
	}
}

// Forces, torques and impulses change speed by force times time over mass,
// and turn the body when they are off its centre, which need not be its
// origin.
func TestForcesAndImpulses(t *testing.T) {
	s := space(t)
	for i := range 6 {
		if err := s.AddBody(crate(i+1, v2{float32(i) * 10, 0}, weighing(2), undamped, shaped(Box(v2{.5, .5}).Offset(v2{0, 3})))); err != nil {
			t.Fatal(err)
		}
	}
	inertia := float32(2.0 / 6)
	for range 60 {
		for _, err := range []error{s.ApplyForce(id(1), v2{4, 0}), s.ApplyForceAt(id(2), v2{4, 0}, v2{10, 3}), s.ApplyTorque(id(3), inertia)} {
			if err != nil {
				t.Fatal(err)
			}
		}
		step(t, s)
	}
	if b := get(t, s, 1); !nearV(b.Velocity, v2{2, 0}, 1e-5) || b.AngularVelocity != 0 {
		t.Errorf("force: %v %v", b.Velocity, b.AngularVelocity)
	}
	if b := get(t, s, 2); !nearV(b.Velocity, v2{2, 0}, 1e-5) || b.AngularVelocity != 0 {
		t.Errorf("force at the centre: %v %v", b.Velocity, b.AngularVelocity)
	}
	if b := get(t, s, 3); !near(b.AngularVelocity, 1, 1e-5) || b.Velocity != (v2{}) {
		t.Errorf("torque: %v %v", b.Velocity, b.AngularVelocity)
	}
	run(t, s, 1)
	if b := get(t, s, 1); !nearV(b.Velocity, v2{2, 0}, 1e-5) {
		t.Errorf("the force stayed: %v", b.Velocity)
	}
	for _, err := range []error{s.ApplyImpulse(id(4), v2{0, 6}), s.ApplyImpulseAt(id(5), v2{2, 0}, v2{40, 2.5}), s.ApplyAngularImpulse(id(6), inertia)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if b := get(t, s, 4); b.Velocity != (v2{0, 3}) {
		t.Errorf("impulse: %v", b.Velocity)
	}
	if b := get(t, s, 5); !nearV(b.Velocity, v2{1, 0}, 1e-6) || !near(b.AngularVelocity, 2*.5/inertia, 1e-5) {
		t.Errorf("impulse under the centre: %v %v", b.Velocity, b.AngularVelocity)
	}
	if b := get(t, s, 6); !near(b.AngularVelocity, 1, 1e-6) {
		t.Errorf("angular impulse: %v", b.AngularVelocity)
	}
	// What turns about its centre of mass carries its origin around it.
	run(t, s, 60)
	if b := get(t, s, 6); !nearV(b.Position, v2{50 + 3*float32(math.Sin(1)), 3 - 3*float32(math.Cos(1))}, 1e-3) || !near(b.Rotation, 1, 1e-4) {
		t.Errorf("turned by 1 rad: at %v, %v", b.Position, b.Rotation)
	}
	if p, ok := s.LocalPoint(id(6), v2{50, 3}); !ok || !nearV(p, v2{0, 3}, 1e-3) {
		t.Errorf("the centre is at %v", p)
	}
}

// A crate holds on a slope up to atan(friction), and slides on a steeper
// one at g (sin a - friction cos a).
func TestFrictionOnSlope(t *testing.T) {
	const mu = .5
	limit := math.Atan(mu)
	for _, off := range []float64{-.02, .02, .2} {
		a := limit + off
		sin, cos := math.Sincos(a)
		up := v2{float32(-sin), float32(cos)}
		s := yard(t, []Collider{with(1, Box(v2{100, .5}), up.Mul(-.5), rotated(float32(a)))},
			crate(2, up.Mul(.5), turnedBy(float32(a)), rough(mu), func(b *Body) { b.CanSleep = false }))
		run(t, s, 120)
		b := get(t, s, 2)
		v, want := float64(b.Velocity.Len()), 2*g0*(sin-mu*cos)
		if off < 0 {
			want = 0
		}
		if math.Abs(v-want) > .01+.01*want {
			t.Errorf("at %.3f rad, limit %.3f: %v m/s after 2 s, want %v", a, limit, v, want)
		}
		if off < 0 && b.Position.Sub(up.Mul(.5)).Len() > .01 {
			t.Errorf("crept to %v", b.Position)
		}
	}
}

// What loses its friction on the way slides on as fast as it was.
func TestFrictionTakenAway(t *testing.T) {
	s := yard(t, floor(), crate(1, v2{0, .5}, going(v2{5, 0}), rough(.5), undamped))
	run(t, s, 20)
	b := get(t, s, 1)
	v := b.Velocity[0]
	b.Friction = 0
	if err := s.SetBody(b); err != nil {
		t.Fatal(err)
	}
	run(t, s, 60)
	if b = get(t, s, 1); !near(b.Velocity[0], v, .01) || v > 4 {
		t.Errorf("went at %v, then at %v", v, b.Velocity)
	}
}

// A ball comes back up to restitution squared of its height.
func TestBounce(t *testing.T) {
	for _, e := range []float32{0, .5, .8, 1} {
		s := yard(t, floor(), crate(1, v2{0, 2.5}, shaped(Circle(.5)), bouncy(e), undamped))
		top, down := float32(0), false
		for range 150 {
			run(t, s, 1)
			b := get(t, s, 1)
			if down = down || b.Velocity[1] > 0 || (e == 0 && b.Position[1] < .51); down {
				top = max(top, b.Position[1]-.5)
			}
			if down && b.Velocity[1] < 0 {
				break
			}
		}
		if want := 2 * e * e; !near(top, want, .03+.06*want) {
			t.Errorf("restitution %v: up to %v, want %v", e, top, want)
		}
	}
}

// A ball without friction leaves a floor as light leaves a mirror, and a
// box that lands flat does so too, wherever in the step they hit it.
func TestObliqueBounce(t *testing.T) {
	for name, sh := range map[string]Shape{"ball": Circle(.1), "capsule": Capsule(v2{0, -.1}, v2{0, .1}, .1), "box": Box(v2{.1, .1})} {
		for _, v := range []v2{{3, -3}, {6, -3}, {10, -5}, {-15, -12}, {40, -8}} {
			for _, spin := range []float32{0, 20} {
				if spin != 0 && name != "ball" {
					continue
				}
				for k := range 40 {
					b := crate(1, v2{0, .5 + float32(k)*.01}, shaped(sh), going(v), bouncy(1), rough(0), undamped)
					b.AngularVelocity = spin
					s := yard(t, floor(), b)
					if err := s.SetGravity(v2{}); err != nil {
						t.Fatal(err)
					}
					run(t, s, 30)
					if b = get(t, s, 1); !nearV(b.Velocity, v2{v[0], -v[1]}, .01) || !near(b.AngularVelocity, spin, .05) {
						t.Fatalf("%s from %v m going %v turning %v: leaves at %v turning %v", name, .5+float32(k)*.01, v, spin, b.Velocity, b.AngularVelocity)
					}
				}
			}
		}
	}
	// Nor do two such balls turn each other, or lose energy.
	for k := range 40 {
		ball := func(n int, pos, v v2) Body {
			return crate(n, pos, shaped(Circle(.1)), going(v), bouncy(1), rough(0), undamped)
		}
		s := space(t)
		for _, b := range []Body{ball(1, v2{-1, float32(k)*.007 - .14}, v2{10, 0}), ball(2, v2{float32(k%7) * .1, 0}, v2{})} {
			if err := s.AddBody(b); err != nil {
				t.Fatal(err)
			}
		}
		run(t, s, 40)
		a, b := get(t, s, 1), get(t, s, 2)
		if e := a.Velocity.LenSqr() + b.Velocity.LenSqr(); !near(e, 100, 1) || !near(a.AngularVelocity, 0, .1) || !near(b.AngularVelocity, 0, .1) || b.Velocity == (v2{}) {
			t.Errorf("balls %d: %v turning %v and %v turning %v", k, a.Velocity, a.AngularVelocity, b.Velocity, b.AngularVelocity)
		}
	}
}

// Bodies that run into each other keep their momentum, linear and angular.
func TestMomentum(t *testing.T) {
	s := space(t)
	for i, b := range []Body{
		crate(1, v2{-3, .2}, going(v2{6, 0}), undamped, bouncy(.5)),
		crate(2, v2{0, 0}, undamped, shaped(Capsule(v2{0, -.5}, v2{0, .5}, .3)), weighing(40)),
		crate(3, v2{3, -.3}, going(v2{-9, 1}), undamped, shaped(Circle(.4)), weighing(25)),
	} {
		b.CanSleep = false
		if i == 1 {
			b.AngularVelocity = 2
		}
		if err := s.AddBody(b); err != nil {
			t.Fatal(err)
		}
	}
	total := func() (p vec, l float64) {
		for i := range s.dyn.bodies {
			b := &s.dyn.bodies[i]
			q := scale(b.v, 1/b.im)
			p = add(p, q)
			l += cross(b.com, q) + b.w/b.ii
		}
		return p, l
	}
	p0, l0 := total()
	hits := 0
	for range 120 {
		step(t, s)
		hits += len(s.Contacts())
		p, l := total()
		if length(sub(p, p0)) > 1e-9*length(p0) || math.Abs(l-l0) > 3e-2*math.Abs(l0) {
			t.Fatalf("momentum %v %v became %v %v", p0, l0, p, l)
		}
	}
	if hits == 0 {
		t.Fatal("they never met")
	}
	// Equal balls that meet head on swap their speeds.
	s = space(t)
	for i, v := range []float32{4, 0} {
		if err := s.AddBody(crate(i+1, v2{float32(i) * 2, 0}, shaped(Circle(.5)), going(v2{v, 0}), bouncy(1), undamped)); err != nil {
			t.Fatal(err)
		}
	}
	run(t, s, 40)
	if a, b := get(t, s, 1), get(t, s, 2); !near(a.Velocity[0], 0, .01) || !near(b.Velocity[0], 4, .01) {
		t.Errorf("after the hit: %v and %v", a.Velocity, b.Velocity)
	}
}

// Ten crates stay in a straight stack, fall asleep, and wake together.
func TestStack(t *testing.T) {
	var bs []Body
	for i := range 10 {
		bs = append(bs, crate(i+1, v2{0, .5 + float32(i)*1.01}))
	}
	s := yard(t, floor(), bs...)
	for k := range 600 {
		step(t, s)
		if k == 45 { // awake: the floor carries the weight of all ten
			e := s.Contacts()[1]
			if e.Body != id(1) || e.Other != id(9000) || !near(e.Impulse, 1000*g0/60, 1000*g0/60*.05) || !nearV(e.Normal, v2{0, 1}, 1e-3) || e.Phase != physics.TriggerStay {
				t.Errorf("under the stack: %+v", e)
			}
		}
	}
	for i := range 10 {
		b := get(t, s, i+1)
		if !nearV(b.Position, v2{0, .5 + float32(i)}, .02+.01*float32(i)) || !near(b.Rotation, 0, .006) || !b.Sleeping {
			t.Errorf("crate %d: at %v turned %v, sleeping %v", i+1, b.Position, b.Rotation, b.Sleeping)
		}
	}
	if len(s.Contacts()) != 0 {
		t.Errorf("sleeping bodies report %v", s.Contacts())
	}
	if err := s.Wake(id(5)); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if get(t, s, i+1).Sleeping {
			t.Fatalf("crate %d sleeps on", i+1)
		}
	}
	step(t, s)
	if n := len(s.Contacts()); n != 10 {
		t.Fatalf("%d contacts, want 10", n)
	}
	for _, e := range s.Contacts() {
		if e.Phase != physics.TriggerStay || e.Impulse == 0 {
			t.Errorf("after waking: %+v", e)
		}
	}
	// Without the lowest one the rest come down.
	run(t, s, 120)
	s.Remove(id(1))
	step(t, s)
	exits := 0
	for _, e := range s.Contacts() {
		if e.Phase == physics.TriggerExit && (e.Body == id(1) || e.Other == id(1)) {
			exits++
		}
	}
	if exits != 2 {
		t.Errorf("%d exits for the crate removed: %+v", exits, s.Contacts())
	}
	run(t, s, 300)
	if b := get(t, s, 2); !near(b.Position[1], .5, .04) {
		t.Errorf("the second crate is at %v", b.Position)
	}
}

// Bodies slide and roll over the seams of a floor of tiles as over one
// piece.
func TestBodiesOnSeams(t *testing.T) {
	for name, sh := range map[string]Shape{"box": Box(v2{.4, .4}), "ball": Circle(.4), "capsule": Capsule(v2{-.4, 0}, v2{.4, 0}, .4)} {
		for _, v := range []float32{3, 20} {
			b := crate(1000, v2{.5, .4}, shaped(sh), going(v2{v, 0}), rough(0), undamped)
			s := yard(t, tiles(1, -2, 0, 60), b)
			x := b.Position[0]
			for k := range 120 {
				step(t, s)
				x += v * dt
				b = get(t, s, 1000)
				if !near(b.Velocity[0], v, .005*v) || !near(b.Position[0], x, .01) || !near(b.Position[1], .4, .01) || !near(b.Rotation, 0, .01) {
					t.Fatalf("%s at %v m/s, tick %d: %+v", name, v, k, b)
				}
				if x > 56 {
					break
				}
			}
		}
	}
}

// Nor does such a floor throw back what lands on it, as the inner sides of
// its boxes would.
func TestLandingOnSeams(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 5))
	many := tiles(1, -10, 0, 60)
	for _, sh := range []Shape{Box(v2{.2, .2}), Circle(.1), Capsule(v2{-.1, 0}, v2{.1, 0}, .1)} {
		for k := range 1000 {
			e := float32(k % 2)
			v := v2{1 + 20*r.Float32(), -1 - 12*r.Float32()}
			b := crate(1000, v2{20 + r.Float32()*3, .4 + r.Float32()*.5}, shaped(sh), going(v), bouncy(e), rough(0), undamped)
			b.GravityScale = 0
			s := yard(t, many, b)
			for i := 0; len(s.Contacts()) == 0; i++ {
				if step(t, s); i > 60 {
					t.Fatalf("%v from %v going %v never landed", sh.kind, b.Position, v)
				}
			}
			run(t, s, 2)
			if got := get(t, s, 1000); !near(got.Velocity[0], v[0], .1) || (sh.kind == kindCircle && !near(got.Velocity[1], -v[1]*e, .1)) {
				t.Errorf("%v from %v going %v, bounce %v: leaves at %v", sh.kind, b.Position, v, e, got.Velocity)
			}
		}
	}
	// A step up is in the way of all.
	stairs := append(tiles(1, -10, 0, 30), rect(900, 20, 0, 21, .3))
	s := yard(t, stairs, crate(1000, v2{19, .3}, shaped(Box(v2{.2, .2})), going(v2{9, -3}), rough(0), undamped))
	run(t, s, 30)
	if b := get(t, s, 1000); b.Velocity[0] > .1 {
		t.Errorf("went over the step at %v", b.Velocity)
	}
}

// Nothing goes through a thin wall, nor through a thin body that weighs as
// good as the world.
func TestNoTunnelling(t *testing.T) {
	shapes := map[string]Shape{"ball": Circle(.1), "box": Box(v2{.1, .1}), "rod": Box(v2{.5, .03}), "capsule": Capsule(v2{0, -.4}, v2{0, .4}, .05)}
	for name, sh := range shapes {
		for _, v := range []float32{5, 40, 300, 5000} {
			for _, spin := range []float32{0, 15} {
				cs := []Collider{rect(1, 10, -2000, 10.02, 2000), rect(2, -10.02, -2000, -10, 2000)}
				s := space(t, cs...)
				b := crate(3, v2{-3, 0}, shaped(sh), going(v2{v, v / 50}), bouncy(.3), undamped)
				b.AngularVelocity = spin
				if err := s.AddBody(b); err != nil {
					t.Fatal(err)
				}
				hit := false
				for k := range 200 {
					step(t, s)
					hit = hit || len(s.Contacts()) > 0
					if b = get(t, s, 3); max(b.Position[0], -b.Position[0]) > 10 {
						t.Fatalf("%s at %v m/s: through the wall at tick %d: %v", name, v, k, b.Position)
					}
				}
				if !hit {
					t.Errorf("%s at %v m/s met no wall: %+v", name, v, b)
				}
			}
		}
	}
	// Two bullets that meet in mid step.
	s := space(t)
	for i := range 2 {
		side := float32(1 - 2*i)
		if err := s.AddBody(crate(i+1, v2{-7 * side, 0}, shaped(Circle(.05)), going(v2{600 * side, 0}))); err != nil {
			t.Fatal(err)
		}
	}
	run(t, s, 20)
	if a, b := get(t, s, 1), get(t, s, 2); a.Position[0] > b.Position[0] {
		t.Errorf("the bullets passed each other: %v %v", a.Position, b.Position)
	}
}

// One-way colliders stop bodies from above and let them pass from below.
func TestBodiesOneWay(t *testing.T) {
	s := yard(t, []Collider{rect(1, -2, 2, 2, 2.2, oneWay)}, crate(2, v2{0, 0}, going(v2{0, 9.5}), undamped), crate(3, v2{0, 9}))
	passed := false
	for range 240 {
		step(t, s)
		y := get(t, s, 2).Position[1]
		passed = passed || y > 2.7
		if passed && y < 2.65 {
			t.Fatalf("fell through: %v", y)
		}
	}
	if b := get(t, s, 2); !passed || !near(b.Position[1], 2.7, .02) {
		t.Errorf("the crate from below is at %v, passed %v", b.Position, passed)
	}
	// At 80 m/s, down and up.
	for _, v := range []float32{-80, 80} {
		s := space(t, rect(1, -2, 0, 2, .1, oneWay))
		if err := s.AddBody(crate(2, v2{0, -v / 20}, going(v2{0, v}))); err != nil {
			t.Fatal(err)
		}
		run(t, s, 20)
		if y := get(t, s, 2).Position[1]; (v < 0) != (near(y, .6, .02)) || (v > 0 && y < 10) {
			t.Errorf("at %v m/s it ends at %v", v, y)
		}
	}
}

// Lifts carry bodies, by friction sideways, and walls push them.
func TestMovingCollidersMoveBodies(t *testing.T) {
	s := yard(t, []Collider{rect(1, -3, -1, 3, 0, kinematic)}, crate(2, v2{0, .5}))
	run(t, s, 5)
	for k := range 120 {
		f := float32(k+1) / 60
		move(t, s, 1, v2{f * f / 2, -.5 + f}, 0)
		step(t, s)
	}
	if b := get(t, s, 2); !nearV(b.Position, v2{2, 2.5}, .05) || !nearV(b.Velocity, v2{2, 1}, .05) {
		t.Errorf("on the lift: %v %v", b.Position, b.Velocity)
	}
	for _, d := range []float32{.05, 1, 30} {
		s := yard(t, append(floor(), rect(1, -20, 0, -19.9, 2, kinematic)), crate(2, v2{0, .5}, rough(.2)))
		for k := range 40 {
			x := -19.95 + d*float32(k+1)
			move(t, s, 1, v2{x, 1}, 0)
			step(t, s)
			if b := get(t, s, 2); b.Position[0] < x+.5 {
				t.Fatalf("the wall at %v m a step passed the crate: %v, %v", d, x, b.Position)
			}
		}
	}
	// A turning bar sweeps a ball along.
	s = space(t, with(1, Box(v2{2, .1}), v2{}, kinematic))
	if err := s.AddBody(crate(2, v2{1.5, .4}, shaped(Circle(.3)))); err != nil {
		t.Fatal(err)
	}
	for k := range 30 {
		move(t, s, 1, v2{}, .05*float32(k+1))
		step(t, s)
	}
	if b := get(t, s, 2); b.Velocity[1] < 1 || clearOf(s, 2) < -.01 {
		t.Errorf("the bar did not take the ball: %+v", b)
	}
}

// clearOf is how far body n is from the nearest collider that can stop it.
func clearOf(s *Space, n int) float64 {
	b, _ := s.Body(id(n))
	best := math.Inf(1)
	for i := range s.items {
		it := &s.items[i]
		if it.used && it.ID != b.ID && !it.Trigger && !it.OneWay && !it.character && it.Layer&b.Mask != 0 {
			best = min(best, gap(b.Shape, b.Position, b.Rotation, it.Shape, it.Position, it.Rotation))
		}
	}
	return best
}

func TestBodyLayers(t *testing.T) {
	on := func(l, m uint32) func(*Body) { return func(b *Body) { b.Layer, b.Mask = l, m } }
	s := yard(t, floor(), crate(1, v2{0, .5}, on(1, 1)), crate(2, v2{0, 3}, on(2, 3)), crate(3, v2{4, .5}), crate(4, v2{4, 3}, on(1, 0)))
	run(t, s, 120)
	if b := get(t, s, 2); !near(b.Position[1], .5, .02) {
		t.Errorf("2 is not on 1's mask, yet stopped at %v", b.Position)
	}
	if b := get(t, s, 4); b.Position[1] > -5 {
		t.Errorf("an empty mask stopped at %v", b.Position)
	}
	if h, ok := s.RayCast(v2{4, 5}, v2{0, -1}, 10, 1); !ok || h.ID != id(3) || !near(h.Distance, 4, .02) {
		t.Errorf("a ray finds %+v", h)
	}
	if got := s.Overlap(Circle(.1), v2{0, .5}, 0, physics.Filter{Mask: 2}, nil); !slices.Equal(got, []uuid.UUID{id(2)}) {
		t.Errorf("overlap finds %v", got)
	}
	if s.Len() != 1 {
		t.Errorf("%d colliders", s.Len())
	}
	if _, ok := s.Collider(id(1)); ok {
		t.Error("a body is a collider")
	}
	if err := s.Move(id(1), v2{}, 0); err == nil {
		t.Error("a body was moved")
	}
}

func TestBodiesInTriggers(t *testing.T) {
	s := yard(t, append(floor(), rect(9, -1, 0, 1, 3, trigger), rect(8, 9, 0, 9.1, 3, trigger), rect(7, -20, 0, -19, 2, trigger, kinematic)),
		crate(2, v2{0, 3.6}), crate(3, v2{-5, .5}, going(v2{0, 0})))
	var log []string
	for range 120 {
		step(t, s)
		if e := events(s); len(log) == 0 || log[len(log)-1] != e {
			log = append(log, e)
		}
	}
	if want := []string{"", "9-2 enter;", "9-2 stay;"}; !slices.Equal(log, want) || !get(t, s, 2).Sleeping {
		t.Errorf("events %q, want %q; sleeping %v", log, want, get(t, s, 2).Sleeping)
	}
	// A trigger passes over a sleeping body without waking it.
	move(t, s, 7, v2{-5, 1}, 0)
	step(t, s)
	if e := events(s); e != "7-3 enter;9-2 stay;" || !get(t, s, 3).Sleeping {
		t.Errorf("over a sleeper: %q", e)
	}
	step(t, s)
	if e := events(s); e != "7-3 stay;9-2 stay;" {
		t.Errorf("then: %q", e)
	}
	move(t, s, 7, v2{50, 1}, 0)
	step(t, s)
	// It crossed 2 on the way.
	if e := events(s); e != "7-2 enter;7-3 exit;9-2 stay;" {
		t.Errorf("gone: %q", e)
	}
	// A bullet crosses a thin one within a step.
	if err := s.AddBody(crate(4, v2{5, 1.5}, shaped(Circle(.1)), going(v2{600, 0}))); err != nil {
		t.Fatal(err)
	}
	step(t, s)
	if e := events(s); e != "7-2 exit;8-4 enter;9-2 stay;" {
		t.Errorf("the bullet: %q", e)
	}
	s.Remove(id(2))
	step(t, s)
	if e := events(s); e != "8-4 exit;9-2 exit;" {
		t.Errorf("after removal: %q", e)
	}
}

// A body that is pushed out of what it was put into is not at rest before it
// is out.
func TestPushedOutDoesNotSleep(t *testing.T) {
	s := yard(t, []Collider{rect(100, -20, -8, 20, 0)}, crate(1, v2{0, -3.6}))
	run(t, s, 300)
	if b := get(t, s, 1); !near(b.Position[1], .5, .02) || !b.Sleeping {
		t.Errorf("at %v, sleeping %v", b.Position, b.Sleeping)
	}
}

// What changes near a sleeping body wakes it; what does not, does not.
func TestSleepingAndWaking(t *testing.T) {
	fresh := func() *Space {
		s := yard(t, append(floor(), rect(1, 3, 0, 4, 1), rect(2, -3, 5, -2, 6, kinematic), rect(3, -.6, -5, .6, -4)), crate(10, v2{0, .5}), crate(11, v2{20, .5}))
		run(t, s, 60)
		if !get(t, s, 10).Sleeping || !get(t, s, 11).Sleeping {
			t.Fatal("not asleep after a second")
		}
		return s
	}
	for name, f := range map[string]func(s *Space) error{
		"force":    func(s *Space) error { return s.ApplyForce(id(10), v2{1, 0}) },
		"impulse":  func(s *Space) error { return s.ApplyImpulse(id(10), v2{1, 0}) },
		"velocity": func(s *Space) error { return s.SetVelocity(id(10), v2{0, 0}, 0) },
		"set":      func(s *Space) error { b, _ := s.Body(id(10)); return s.SetBody(b) },
		"collider": func(s *Space) error { return s.Add(rect(4, .4, .4, 1, 1)) },
		"moved":    func(s *Space) error { return s.Move(id(2), v2{0, 1.5}, 0) },
		"trigger":  func(s *Space) error { return s.Add(rect(4, .4, .4, 1, 1, trigger)) },
		"body":     func(s *Space) error { return s.AddBody(crate(12, v2{0, 1.5})) },
		"joint":    func(s *Space) error { return s.AddJoint(Joint{ID: id(1), A: id(10)}) },
	} {
		s := fresh()
		if err := f(s); err != nil {
			t.Fatal(err)
		}
		if get(t, s, 10).Sleeping || !get(t, s, 11).Sleeping {
			t.Errorf("%s: sleeping %v and %v", name, get(t, s, 10).Sleeping, get(t, s, 11).Sleeping)
		}
	}
	s := fresh()
	move(t, s, 1, v2{4.5, .5}, 0) // well away from it
	move(t, s, 3, v2{0, -6}, 0)
	run(t, s, 10)
	if !get(t, s, 10).Sleeping {
		t.Error("something far away woke it")
	}
	// One rolls into it.
	if err := s.AddBody(crate(12, v2{-4, .5}, shaped(Circle(.5)), going(v2{6, 0}))); err != nil {
		t.Fatal(err)
	}
	for k := range 60 {
		step(t, s)
		if b := get(t, s, 10); !b.Sleeping {
			if k < 20 {
				t.Errorf("woke at tick %d, long before the hit", k)
			}
			break
		}
	}
	run(t, s, 5)
	if b := get(t, s, 10); b.Position[0] < .05 {
		t.Errorf("not pushed: %+v", b)
	}
	// The floor goes.
	s = fresh()
	s.Remove(id(9000))
	run(t, s, 30)
	if b := get(t, s, 10); b.Position[1] > -.5 {
		t.Errorf("hangs in the air at %v", b.Position)
	}
	// Gravity changes.
	s = fresh()
	if err := s.SetGravity(v2{0, 1}); err != nil {
		t.Fatal(err)
	}
	run(t, s, 60)
	if b := get(t, s, 11); b.Position[1] < .9 {
		t.Errorf("does not rise: %v", b.Position)
	}
	// One that may not sleep keeps what it touches awake.
	s = yard(t, floor(), crate(1, v2{0, .5}), crate(2, v2{0, 1.5}, func(b *Body) { b.CanSleep = false }), crate(3, v2{5, .5}))
	run(t, s, 90)
	if get(t, s, 1).Sleeping || get(t, s, 2).Sleeping || !get(t, s, 3).Sleeping {
		t.Error("CanSleep is ignored")
	}
}

func TestSetBody(t *testing.T) {
	s := yard(t, floor(), crate(1, v2{0, 5}), crate(2, v2{5, .5}))
	run(t, s, 7)
	// Writing a body back changes nothing.
	c := s.Clone()
	if err := s.SetBody(get(t, s, 1)); err != nil {
		t.Fatal(err)
	}
	run(t, s, 100)
	run(t, c, 100)
	if a, b := get(t, s, 1), get(t, c, 1); a != b {
		t.Errorf("it went another way: %+v, %+v", a, b)
	}
	b := get(t, s, 1)
	b.Position, b.Shape, b.Velocity = v2{-5, 3}, Circle(.25), v2{0, -1}
	if err := s.SetBody(b); err != nil {
		t.Fatal(err)
	}
	run(t, s, 200)
	if b = get(t, s, 1); !nearV(b.Position, v2{-5, .25}, .01) {
		t.Errorf("put at -5 as a ball: at %v", b.Position)
	}
	b.FixedRotation, b.AngularVelocity = true, 4
	if err := s.SetBody(b); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyAngularImpulse(b.ID, 100); err != nil {
		t.Fatal(err)
	}
	was := b.Rotation
	run(t, s, 20)
	if b = get(t, s, 1); b.AngularVelocity != 0 || b.Rotation != was {
		t.Errorf("fixed, and turns: %+v", b)
	}
	if got := s.Bodies(nil); len(got) != 2 || got[0].ID != id(1) || got[1].ID != id(2) {
		t.Errorf("bodies: %v", got)
	}
}

func TestBodyErrors(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	s := yard(t, floor(), crate(1, v2{0, .5}))
	before := s.Clone()
	for want, b := range map[string]Body{
		"no ID":                         crate(1, v2{}, func(b *Body) { b.ID = uuid.UUID{} }),
		"the ID is taken":               crate(9000, v2{}),
		"no shape":                      crate(2, v2{}, shaped(Shape{})),
		"under":                         crate(2, v2{}, shaped(Circle(0))),
		"box is 0 by":                   crate(2, v2{}, shaped(Box(v2{0, 1}))),
		"position":                      crate(2, v2{nan, 0}),
		"rotation":                      crate(2, v2{}, turnedBy(inf)),
		"velocity [NaN":                 crate(2, v2{}, going(v2{nan, 0})),
		"angular velocity":              crate(2, v2{}, func(b *Body) { b.AngularVelocity = nan }),
		"density -1":                    crate(2, v2{}, func(b *Body) { b.Density = -1 }),
		"neither a density nor a mass":  crate(2, v2{}, func(b *Body) { b.Density = 0 }),
		"mass NaN":                      crate(2, v2{}, weighing(nan)),
		"its mass 1.0000000116":         crate(2, v2{}, weighing(1e-7)),
		"friction":                      crate(2, v2{}, rough(-1)),
		"restitution 2 is not from 0":   crate(2, v2{}, bouncy(2)),
		"linear damping":                crate(2, v2{}, func(b *Body) { b.LinearDamping = -1 }),
		"angular damping":               crate(2, v2{}, func(b *Body) { b.AngularDamping = inf }),
		"gravity scale NaN is not from": crate(2, v2{}, func(b *Body) { b.GravityScale = nan }),
	} {
		if err := s.AddBody(b); err == nil || !strings.HasPrefix(err.Error(), "flat: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("add: %v, want %q", err, want)
		}
		if b.ID == id(2) {
			b.ID = id(1)
			if err := s.SetBody(b); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("set: %v, want %q", err, want)
			}
		}
	}
	for want, err := range map[string]error{
		"flat: set: no body":                s.SetBody(crate(5, v2{})),
		"flat: force: no body":              s.ApplyForce(id(5), v2{}),
		"flat: wake: no body":               s.Wake(id(9000)),
		"flat: set velocity: no body":       s.SetVelocity(id(5), v2{}, 0),
		"velocity [+Inf 0]":                 s.SetVelocity(id(1), v2{inf, 0}, 0),
		"force [NaN 0]":                     s.ApplyForce(id(1), v2{nan, 0}),
		"point [0 NaN]":                     s.ApplyForceAt(id(1), v2{}, v2{0, nan}),
		"impulse [0 +Inf]":                  s.ApplyImpulse(id(1), v2{0, inf}),
		"torque NaN":                        s.ApplyTorque(id(1), nan),
		"angular impulse +Inf":              s.ApplyAngularImpulse(id(1), inf),
		"impulse: point":                    s.ApplyImpulseAt(id(1), v2{}, v2{inf, 0}),
		"flat: gravity [NaN 0]":             s.SetGravity(v2{nan, 0}),
		"a body has that ID":                s.Step(dt, []Character{func() Character { c := hero(v2{}); c.ID = id(1); return c }()}),
		"push -1 is not from 0":             s.Step(dt, []Character{func() Character { c := hero(v2{}); c.Push = -1; return c }()}),
		"collider " + id(1).String() + ": ": s.Add(rect(1, 0, 0, 1, 1)),
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	if _, ok := s.Body(id(9000)); ok {
		t.Error("the floor is a body")
	}
	if _, ok := s.BodyMass(id(5)); ok {
		t.Error("the mass of nothing")
	}
	if _, ok := s.LocalPoint(id(5), v2{}); ok {
		t.Error("a point of nothing")
	}
	run(t, s, 30)
	run(t, before, 30)
	if a, b := get(t, s, 1), get(t, before, 1); a != b {
		t.Errorf("the refused calls changed something: %+v, %+v", a, b)
	}
	// A space without bodies has none of it.
	var empty Space
	if _, ok := empty.Body(id(1)); ok || empty.Contacts() != nil || empty.Bodies(nil) != nil || empty.Gravity() != (v2{}) || empty.Remove(id(1)) || empty.RemoveJoint(id(1)) {
		t.Error("an empty space has bodies")
	}
}

// A body that slides along a floor of several colliders ends its contact
// with each one that it leaves.
func TestExitsOverSeams(t *testing.T) {
	for _, v := range []float32{.6, 1, 1.5, 3, 6} {
		b := crate(1000, v2{.5, .5}, shaped(Box(v2{.5, .5})), going(v2{v, 0}), rough(0), undamped)
		s := yard(t, tiles(1, -2, 0, 8), b)
		on := map[uuid.UUID]bool{}
		left := 0
		for range int(16 / v / dt) { // and falls off its end
			step(t, s)
			for _, e := range s.Contacts() {
				switch e.Phase {
				case physics.TriggerEnter:
					if on[e.Other] {
						t.Errorf("at %v m/s it enters %v twice", v, e.Other)
					}
					on[e.Other] = true
				case physics.TriggerExit:
					if !on[e.Other] {
						t.Errorf("at %v m/s it leaves %v twice", v, e.Other)
					}
					delete(on, e.Other)
					left++
				}
			}
		}
		if len(on) > 0 || left < 5 {
			t.Errorf("at %v m/s it left %d boxes and is still on %d", v, left, len(on))
		}
	}
}

// Waking a body looks at those that sleep with it and at no others, so that a
// change that wakes everything takes as long as there are bodies.
func TestWakingLooksAtTheIslandOnly(t *testing.T) {
	const alone = 300
	var bs []Body
	for i := range alone {
		bs = append(bs, crate(2*i, v2{float32(i) * 1.5, .5}))
	}
	// Two stacks of three, their IDs among those of the others.
	for i := range 6 {
		bs = append(bs, crate(2*i+1, v2{-10 - 5*float32(i%2), .5 + float32(i/2)}))
	}
	s := yard(t, floor(), bs...)
	run(t, s, 120)
	if s.dyn.asleep != len(bs) {
		t.Fatalf("%d of %d sleep", s.dyn.asleep, len(bs))
	}
	looked := 0
	for i := range s.dyn.bodies {
		b := &s.dyn.bodies[i]
		others := s.others(b)
		looked += len(others)
		want := 0
		if b.com[0] < -5 {
			want = 2
		}
		if len(others) != want || !slices.IsSorted(others) {
			t.Fatalf("body %d sleeps with %v, want %d others", i, others, want)
		}
		for _, k := range others {
			if o := &s.dyn.bodies[k]; o == b || math.Abs(o.com[0]-b.com[0]) > .5 {
				t.Fatalf("body %d sleeps with %d", i, k)
			}
		}
	}
	if looked != 6*2 {
		t.Fatalf("looked at %d bodies", looked)
	}
	if err := s.Wake(bs[alone].ID); err != nil {
		t.Fatal(err)
	}
	if s.dyn.asleep != len(bs)-3 {
		t.Fatalf("one of a stack woke %d bodies", len(bs)-s.dyn.asleep)
	}
	if err := s.SetGravity(v2{0, 5}); err != nil {
		t.Fatal(err)
	}
	if s.dyn.asleep != 0 {
		t.Fatalf("%d sleep on when gravity changes", s.dyn.asleep)
	}
}

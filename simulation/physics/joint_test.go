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

const pi = float32(math.Pi)

// join adds a joint to e, attached as the two entities are now.
func (sc *scene) join(e, other world.Entity, set func(*physics.Joint)) *physics.Joint {
	sc.t.Helper()
	j := add[physics.Joint](sc, e, physics.JointComponentID)
	set(j)
	to := world.IdentityGlobal()
	if !other.IsZero() {
		j.Other = sc.s.ID(other)
		to, _ = world.WorldTransform(sc.s, other)
	}
	self, _ := world.WorldTransform(sc.s, e)
	min, max, length := j.Min, j.Max, j.Length
	if err := j.Attach(self, to); err != nil {
		sc.t.Fatal(err)
	}
	if j.Kind == physics.JointDistance && length > 0 {
		j.Min, j.Max, j.Length = min, max, length
	}
	return j
}

func (sc *scene) jointOf(e world.Entity) *physics.Joint {
	return sc.s.Get(e, physics.JointComponentID).(*physics.Joint)
}

func (sc *scene) noneRefused() {
	sc.t.Helper()
	if r, b := sc.sp.RefusedJoints(), sc.sp.Refused(); len(r) > 0 || len(b) > 0 {
		sc.t.Fatalf("refused %v %v", r, b)
	}
}

// angle is how far e turned about an axis since it was level.
func (sc *scene) angle(e world.Entity, axis vec3) float32 {
	q := sc.xf(e).Rotation
	return float32(2 * math.Atan2(float64(q.V.Dot(axis)), float64(q.W)))
}

var nobody world.Entity

// free makes a body that keeps its energy and stays awake.
func free(b *physics.RigidBody) { b.AngularDamping, b.CanSleep = 0, false }

// crossings returns the mean period in seconds of a signal that swings about
// 0, one sample a tick.
func crossings(x []float32) float32 {
	first, last, n := -1., 0., 0
	for i := 1; i < len(x); i++ {
		if x[i-1] < 0 && x[i] >= 0 {
			at := float64(i-1) + float64(-x[i-1]/(x[i]-x[i-1]))
			if first < 0 {
				first = at
			} else {
				n++
			}
			last = at
		}
	}
	return float32((last-first)/float64(n)) * dt
}

func TestPendulumPeriod(t *testing.T) {
	const g, l = 9.81, 1.5
	for _, c := range []struct {
		name string
		c    physics.Collider
		kind uint8
		i    float32 // moment of inertia about the centre, per kg
	}{
		{"ball on a ball joint", ball(.2), physics.JointBall, .4 * .2 * .2},
		{"box on a hinge", box(vec3{.1, .6, .2}), physics.JointHinge, (.1*.1 + .6*.6) / 3},
	} {
		sc := newScene(t)
		const lean = .06
		e := sc.body(1, vec3{l * lean, -l * float32(math.Cos(lean)), 0}, mgl32.QuatRotate(lean, vec3{0, 0, 1}), c.c, free)
		sc.join(e, nobody, func(j *physics.Joint) {
			j.Kind, j.Anchor, j.Axis = c.kind, vec3{0, l, 0}, vec3{0, 0, 1}
		})
		var x []float32
		top := float32(0)
		for i := range 1200 {
			sc.tick(1)
			x = append(x, sc.pos(e)[0])
			if i > 1000 {
				top = max(top, sc.pos(e)[0])
			}
			if r := sc.pos(e).Len(); !near(r, l, 1e-3) {
				t.Fatalf("%s: %v m from its pivot", c.name, r)
			}
		}
		want := 2 * pi * float32(math.Sqrt(float64((l*l+c.i)/(g*l)))) * (1 + lean*lean/16)
		if got := crossings(x); !near(got, want, .005*want) {
			t.Errorf("%s: period %v s, want %v", c.name, got, want)
		}
		if top < .8*l*lean || top > 1.02*l*lean {
			t.Errorf("%s: after 20 s it swings %v m, from %v", c.name, top, l*lean)
		}
	}
}

// chain hangs n capsules, each .4 long, and a weight of the given mass.
func (sc *scene) chain(first, n int, top vec3, weight float32, set func(*physics.RigidBody)) []world.Entity {
	var es []world.Entity
	var up world.Entity
	for i := range n {
		c, at := capsule(.05, .3), top.Sub(vec3{0, .2 + .4*float32(i), 0})
		e := sc.body(first+i, at, ident(), c, set)
		sc.join(e, up, func(j *physics.Joint) { j.Kind, j.Anchor = physics.JointBall, vec3{0, .2, 0} })
		es, up = append(es, e), e
	}
	if weight > 0 {
		e := sc.body(first+n, top.Sub(vec3{0, .4*float32(n) + .2, 0}), ident(), ball(.2), func(b *physics.RigidBody) {
			if set != nil {
				set(b)
			}
			b.Mass = weight
		})
		sc.join(e, up, func(j *physics.Joint) { j.Kind, j.Anchor = physics.JointBall, vec3{0, .2, 0} })
		es = append(es, e)
	}
	return es
}

// A hanging chain stays within 1% of its length, with a weight of up to ten
// links, even as it takes up the load.
func TestHangingChainHardlyStretches(t *testing.T) {
	for _, c := range []struct {
		links         int
		weight, share float32
	}{{10, 0, .003}, {30, 0, .01}, {10, 10, .01}, {10, 100, .07}} {
		sc := newScene(t)
		es := sc.chain(1, c.links, vec3{0, 20, 0}, c.weight, sleepless)
		last := es[len(es)-1]
		was := sc.pos(last)
		long := 20 - was[1]
		worst := float32(0)
		for range 600 {
			sc.tick(1)
			worst = max(worst, was[1]-sc.pos(last)[1])
		}
		sc.noneRefused()
		d := was.Sub(sc.pos(last))
		if worst > c.share*long || d[1] < 0 || max(d[0], -d[0], d[2], -d[2]) > 1e-3 {
			t.Errorf("%d links and %v kg: the end went %v m, at worst %v down, want at most %v", c.links, c.weight, d, worst, c.share*long)
		}
		if v := sc.rigid(last).LinearVelocity.Len(); v > .02 {
			t.Errorf("%d links and %v kg: still at %v m/s", c.links, c.weight, v)
		}
	}
}

// A swinging chain with a heavy end, ten times a link, holds together.
func TestSwingingChainHolds(t *testing.T) {
	sc := newScene(t)
	es := sc.chain(1, 8, vec3{0, 20, 0}, 10, free)
	sc.rigid(es[8]).LinearVelocity = vec3{6, 0, 1}
	worst := float32(0)
	for range 600 {
		sc.tick(1)
		end := vec3{0, 20, 0}
		for i, e := range es {
			q := sc.xf(e).Rotation
			worst = max(worst, sc.pos(e).Add(q.Rotate(vec3{0, .2, 0})).Sub(end).Len())
			end = sc.pos(e).Sub(q.Rotate(vec3{0, .2, 0}))
			if v := sc.rigid(e).LinearVelocity.Len(); v > 12 {
				t.Fatalf("link %d at %v m/s", i, v)
			}
		}
	}
	if worst > .02 {
		t.Errorf("a joint came %v m apart", worst)
	}
}

func TestHingeLimits(t *testing.T) {
	sc := newScene(t)
	arm := sc.body(1, vec3{1, 0, 0}, ident(), box(vec3{1, .1, .1}), free)
	sc.join(arm, nobody, func(j *physics.Joint) {
		j.Kind, j.Anchor, j.Axis = physics.JointHinge, vec3{-1, 0, 0}, vec3{0, 0, 3}
		j.Limited, j.Min, j.Max = true, -.5, .25
	})
	lo, hi := float32(0), float32(0)
	run := func(n int) {
		for range n {
			sc.tick(1)
			a := sc.angle(arm, vec3{0, 0, 1})
			lo, hi = min(lo, a), max(hi, a)
			// The other axes stay where they are.
			if z := sc.xf(arm).Rotation.Rotate(vec3{0, 0, 1})[2]; z < .9999 {
				t.Fatalf("the hinge's axis leans: %v", z)
			}
		}
	}
	run(180)
	if a := sc.angle(arm, vec3{0, 0, 1}); !near(a, -.5, .002) {
		t.Errorf("it rests at %v, want -0.5", a)
	}
	_ = sc.sp.SetGravity(vec3{0, 20, 5})
	run(180)
	if a := sc.angle(arm, vec3{0, 0, 1}); !near(a, .25, .004) {
		t.Errorf("it rests at %v, want 0.25", a)
	}
	if lo < -.51 || hi > .26 {
		t.Errorf("it turned from %v to %v", lo, hi)
	}
	// Off level, past half a turn and the long way round.
	for _, c := range []struct{ min, max, g, want float32 }{{-3, 3, -1, -pi / 2}, {1, 3.1, -1, 3.1}, {1, 3.1, 1, pi / 2}, {.5, .5, 1, .5}, {-pi, -2, 1, -pi}, {-pi, -2, -1, -2}} {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{0, 9.81 * c.g, 0})
		// Started at an angle within the limits.
		at := (c.min + c.max) / 2
		e := sc.body(1, vec3{}, ident(), box(vec3{1, .1, .1}), func(b *physics.RigidBody) { b.AngularDamping, b.CanSleep = 8, false })
		sc.xf(e).Rotation = mgl32.QuatRotate(at, vec3{0, 0, 1})
		sc.xf(e).Position = sc.xf(e).Rotation.Rotate(vec3{1, 0, 0})
		*add[physics.Joint](sc, e, physics.JointComponentID) = physics.Joint{Kind: physics.JointHinge, Anchor: vec3{-1, 0, 0}, Axis: vec3{0, 0, 1},
			Limited: true, Min: c.min, Max: c.max}
		sc.tick(600)
		sc.noneRefused()
		if a := sc.angle(e, vec3{0, 0, 1}); !near(a, c.want, .02) && !near(a-2*pi, c.want, .02) && !near(a+2*pi, c.want, .02) {
			t.Errorf("limits %v to %v, gravity %v: at %v, want %v", c.min, c.max, c.g, a, c.want)
		}
	}
}

func TestSwingAndTwistLimits(t *testing.T) {
	for _, tilt := range []quat{ident(), mgl32.QuatRotate(1.9, vec3{1, 1, 0}.Normalize()), mgl32.QuatRotate(3, vec3{0, 0, 1})} {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		post := sc.solid(1, vec3{3, 2, 1}, tilt, cube(.1))
		axis := tilt.Rotate(vec3{0, -1, 0})
		arm := sc.body(2, vec3{3, 2, 1}.Add(axis.Mul(.6)), tilt, capsule(.1, .8), free)
		j := sc.join(arm, post, func(j *physics.Joint) {
			j.Kind, j.Anchor, j.Axis = physics.JointBall, vec3{0, .6, 0}, vec3{0, -1, 0}
			j.Limited, j.Swing, j.Min, j.Max = true, .6, -.3, .8
		})
		r := rand.New(rand.NewPCG(3, 4))
		lean, least, most := float32(0), float32(0), float32(0)
		for i := range 1200 {
			if i%60 == 0 {
				w := vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5}.Mul(16)
				sc.rigid(arm).AngularVelocity = w
			}
			sc.tick(1)
			rel := tilt.Inverse().Mul(sc.xf(arm).Rotation).Mul(j.Rest.Inverse())
			lean = max(lean, float32(math.Acos(float64(min(1, rel.Rotate(j.Axis).Dot(j.Axis))))))
			tw := float32(2 * math.Atan2(float64(rel.V.Dot(j.Axis)), float64(rel.W)))
			if tw > pi {
				tw -= 2 * pi
			} else if tw < -pi {
				tw += 2 * pi
			}
			least, most = min(least, tw), max(most, tw)
		}
		if lean > .63 || least < -.33 || most > .83 {
			t.Errorf("it leaned %v of 0.6 and twisted from %v to %v of -0.3 to 0.8", lean, least, most)
		}
		if lean < .55 || least > -.25 || most < .7 {
			t.Errorf("it never came near its limits: %v, %v, %v", lean, least, most)
		}
	}
}

func TestMotors(t *testing.T) {
	// A wheel of 2 kg about X: the moment of a cube of half size .5 is m/6·1².
	const mass, inertia = 2, 2. / 6
	wheel := func(set func(*physics.Joint)) (*scene, world.Entity) {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		e := sc.body(1, vec3{0, 5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass, b.AngularDamping = mass, 0 })
		sc.join(e, nobody, func(j *physics.Joint) { j.Kind, j.Axis = physics.JointHinge, vec3{1, 0, 0}; set(j) })
		return sc, e
	}
	sc, e := wheel(func(j *physics.Joint) { j.Motor, j.Target, j.MaxForce = physics.MotorSpeed, -6, 1 })
	// 1 N·m takes it to 6 rad/s in 2 s.
	sc.tick(60)
	if w := sc.rigid(e).AngularVelocity[0]; !near(w, -1/inertia, .02) {
		t.Errorf("after a second at 1 N·m: %v rad/s, want %v", w, -1/inertia)
	}
	sc.tick(120)
	if w := sc.rigid(e).AngularVelocity[0]; !near(w, -6, .001) {
		t.Errorf("at speed: %v rad/s, want -6", w)
	}
	// It is not at rest, however slow.
	sc.jointOf(e).Target = .02
	sc.tick(300)
	if w := sc.rigid(e).AngularVelocity[0]; sc.rigid(e).Sleeping || !near(w, .02, .001) {
		t.Errorf("a slow motor sleeps %v at %v rad/s", sc.rigid(e).Sleeping, w)
	}

	// Against a weight on an arm: 1 kg at 1 m needs 9.81 N·m when level.
	for _, c := range []struct{ torque, least, most float32 }{{9, -pi / 2, 0}, {10.5, 1, 100}} {
		sc := newScene(t)
		arm := sc.body(1, vec3{0, -1, 0}, ident(), ball(.1), free)
		sc.join(arm, nobody, func(j *physics.Joint) {
			j.Kind, j.Axis, j.Anchor = physics.JointHinge, vec3{0, 0, 1}, vec3{0, 1, 0}
			j.Motor, j.Target, j.MaxForce = physics.MotorSpeed, .5, c.torque
		})
		angle := float32(0)
		for range 480 {
			sc.tick(1)
			angle += sc.rigid(arm).AngularVelocity[2] * dt
		}
		if angle -= pi / 2; angle < c.least || angle > c.most {
			t.Errorf("a motor of %v N·m lifted 9.81 to %v rad from level", c.torque, angle)
		}
	}

	// To a position: as stiff as it can be, and as a spring.
	for _, freq := range []float32{0, 2} {
		sc, e := wheel(func(j *physics.Joint) {
			j.Motor, j.Target, j.MaxForce, j.Frequency = physics.MotorPosition, 2.5, 50, freq
		})
		top := float32(0)
		for range 180 {
			sc.tick(1)
			top = max(top, sc.angle(e, vec3{1, 0, 0}))
		}
		if a := sc.angle(e, vec3{1, 0, 0}); !near(a, 2.5, .002) || top > 2.53 || !sc.rigid(e).Sleeping {
			t.Errorf("frequency %v: at %v after at most %v, asleep %v", freq, a, top, sc.rigid(e).Sleeping)
		}
		// A new target wakes it, and it takes the short way.
		sc.jointOf(e).Target = -2.5
		for range 180 {
			sc.tick(1)
			if a := sc.angle(e, vec3{1, 0, 0}); a > -2.4 && a < 2.4 {
				t.Fatalf("it went the long way, by %v", a)
			}
		}
	}

	// A lift: a slider holds 3 kg at its place and speed, or not.
	lift := func(set func(*physics.Joint)) (*scene, world.Entity) {
		sc := newScene(t)
		e := sc.body(1, vec3{1, 2, 3}, mgl32.QuatRotate(1, vec3{1, 0, 0}), cube(.5), func(b *physics.RigidBody) { b.Mass = 3 })
		sc.join(e, nobody, func(j *physics.Joint) {
			j.Kind, j.Axis = physics.JointSlider, mgl32.QuatRotate(-1, vec3{1, 0, 0}).Rotate(vec3{0, 1, 0})
			set(j)
		})
		return sc, e
	}
	sc, e = lift(func(j *physics.Joint) { j.Motor, j.Target, j.MaxForce = physics.MotorSpeed, 1.5, 40 })
	sc.tick(120)
	if p, v := sc.pos(e), sc.rigid(e).LinearVelocity; !near(v[1], 1.5, .001) || !near(p[0], 1, .001) || !near(p[2], 3, .001) {
		t.Errorf("lift at %v, %v m/s", p, v)
	}
	sc, e = lift(func(j *physics.Joint) { j.Motor, j.Target, j.MaxForce = physics.MotorSpeed, 1.5, 20 })
	sc.tick(60)
	if v, want := sc.rigid(e).LinearVelocity[1], float32(20./3-9.81); !near(v, want, .05) {
		t.Errorf("overloaded it goes at %v m/s after a second, want %v", v, want)
	}
	sc, e = lift(func(j *physics.Joint) {
		j.Motor, j.Target, j.MaxForce, j.Limited, j.Min, j.Max = physics.MotorPosition, 5, 1000, true, -1, 2
	})
	sc.tick(120)
	if y := sc.pos(e)[1]; !near(y, 4, .01) {
		t.Errorf("at %v, want at its upper limit, 4", y)
	}
	sc.jointOf(e).Motor = physics.MotorOff
	sc.tick(120)
	if y := sc.pos(e)[1]; !near(y, 1, .005) || !sc.rigid(e).Sleeping {
		t.Errorf("at %v, want asleep on its lower limit, 1", y)
	}
}

func TestSpringFrequency(t *testing.T) {
	for _, c := range []struct{ hz, damping float32 }{{1, 0}, {3, 0}, {2, .1}} {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		e := sc.body(1, vec3{2.3, 0, 0}, ident(), ball(.2), free)
		sc.join(e, nobody, func(j *physics.Joint) {
			j.Kind, j.Length, j.Min, j.Max, j.Frequency, j.Damping = physics.JointDistance, 2, 0, 10, c.hz, c.damping
		})
		var x []float32
		for range 240 {
			sc.tick(1)
			x = append(x, sc.pos(e)[0]-2)
		}
		want := 1 / (c.hz * float32(math.Sqrt(float64(1-c.damping*c.damping))))
		if got := crossings(x); !near(got, want, .01*want) {
			t.Errorf("%v Hz at %v: period %v s, want %v", c.hz, c.damping, got, want)
		}
		if c.damping > 0 {
			// After two periods it has shrunk by e^(-ζω·2T).
			n := int(2*want/dt + .5)
			if got, want := x[n]/.3, float32(math.Exp(float64(-c.damping*2*pi*c.hz*2*want))); !near(got, want, .06) {
				t.Errorf("damping %v: %v of the swing left, want %v", c.damping, got, want)
			}
		}
	}
	// Between two bodies the frequency is the pair's.
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	a, b := sc.body(1, vec3{-.6, 0, 0}, ident(), ball(.2), free), sc.body(2, vec3{.6, 0, 0}, ident(), ball(.2), free)
	sc.rigid(b).Mass = 5
	sc.join(a, b, func(j *physics.Joint) {
		j.Kind, j.Length, j.Max, j.Frequency, j.Damping = physics.JointDistance, 1, 10, 2, 0
	})
	var x []float32
	for range 240 {
		sc.tick(1)
		x = append(x, sc.pos(b).Sub(sc.pos(a)).Len()-1)
	}
	if got := crossings(x); !near(got, .5, .005) {
		t.Errorf("a pair at 2 Hz: period %v s", got)
	}
}

func TestRodAndRope(t *testing.T) {
	sc := newScene(t)
	rod := sc.body(1, vec3{2, 10, 0}, ident(), ball(.2), free)
	sc.join(rod, nobody, func(j *physics.Joint) { j.Kind, j.OtherAnchor, j.Length = physics.JointDistance, vec3{0, 10, 0}, 0 })
	rope := sc.body(2, vec3{0, 10, 9}, ident(), ball(.2), free)
	sc.join(rope, nobody, func(j *physics.Joint) {
		j.Kind, j.OtherAnchor, j.Min, j.Max, j.Length = physics.JointDistance, vec3{0, 10, 10}, 0, 3, 1
	})
	for i := range 600 {
		sc.tick(1)
		if l := sc.pos(rod).Sub(vec3{0, 10, 0}).Len(); !near(l, 2, .003) {
			t.Fatalf("tick %d: the rod is %v m long", i, l)
		}
		if l := sc.pos(rope).Sub(vec3{0, 10, 10}).Len(); l > 3.02 {
			t.Fatalf("tick %d: the rope is %v m long", i, l)
		}
		if i == 30 { // slack: free fall
			if y := sc.pos(rope)[1]; !near(y, 10-9.81*31*31*dt*dt/2, .03) {
				t.Errorf("on a slack rope it fell to %v", y)
			}
		}
	}
	sc.noneRefused()
}

// Bodies that start the wrong way round, or cannot turn, do not upset a
// joint.
func TestJointsCloseAndHoldLockedBodies(t *testing.T) {
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	hinge := physics.DefaultJoint()
	hinge.Kind, hinge.Axis, hinge.OtherAnchor = physics.JointHinge, vec3{-1, 0, 0}, vec3{0, 5, 0}
	for i, rot := range []quat{mgl32.QuatRotate(pi, vec3{0, 0, 1}), mgl32.QuatRotate(3, vec3{0, 1, 1}.Normalize())} {
		hinge.OtherAnchor[2] = 5 * float32(i)
		e := sc.body(1+i, vec3{.5, 4, 5 * float32(i)}, rot, cube(.2), func(b *physics.RigidBody) { b.CanSleep = false })
		*add[physics.Joint](sc, e, physics.JointComponentID) = hinge
	}
	sc.tick(120)
	for i := range 2 {
		e, _ := sc.s.Lookup(id(1 + i))
		if p, a := sc.pos(e), sc.xf(e).Rotation.Rotate(vec3{1, 0, 0}); p.Sub(vec3{0, 5, 5 * float32(i)}).Len() > .001 || a[0] < .9999 {
			t.Errorf("body %d closed to %v, its axis %v", i, p, a)
		}
	}
	sc = newScene(t)
	var es []world.Entity
	for i, lock := range []uint8{physics.LockX | physics.LockZ, physics.LockX | physics.LockY | physics.LockZ} {
		for kind := physics.JointFixed; kind <= physics.JointSlider; kind++ {
			e := sc.body(10*i+int(kind)+1, vec3{float32(i) * 5, 5, 5 * float32(kind)}, ident(), box(vec3{.5, .1, .1}), func(b *physics.RigidBody) {
				b.LockRotation, b.CanSleep = lock, false
			})
			sc.join(e, nobody, func(j *physics.Joint) { j.Kind, j.Anchor, j.Axis = kind, vec3{-.5, 0, 0}, vec3{1, 0, 0} })
			es = append(es, e)
		}
	}
	sc.tick(300)
	sc.noneRefused()
	for _, e := range es {
		if y, v := sc.pos(e)[1], sc.rigid(e).LinearVelocity.Len(); !near(y, 5, .002) || v > 1e-3 {
			t.Errorf("a locked body hangs at %v, %v m/s", y, v)
		}
	}
}

// What a joint let go of falls, and what it took up instead hangs.
func TestJointChangesEnds(t *testing.T) {
	sc := newScene(t)
	var es []world.Entity
	for i := range 3 {
		es = append(es, sc.body(1+i, vec3{3 * float32(i), 5, 0}, ident(), cube(.2), nil))
	}
	hook := sc.entity(9, vec3{0, 7, 0}, ident())
	rope := sc.join(hook, es[0], func(j *physics.Joint) { j.Kind, j.Length = physics.JointDistance, 0 })
	sc.join(es[2], nobody, func(*physics.Joint) {})
	sc.sp.Wake(id(2))
	hold := sc.join(es[1], nobody, func(*physics.Joint) {})
	sc.tick(60)
	for i, e := range es {
		if y := sc.pos(e)[1]; !near(y, 5, .002) || !sc.rigid(e).Sleeping {
			t.Fatalf("body %d at %v, asleep %v", i, y, sc.rigid(e).Sleeping)
		}
	}
	rope.Other, rope.Min, rope.Max = id(2), 0, 10
	hold.Broken = true
	sc.tick(60)
	a, b, c := sc.pos(es[0]), sc.pos(es[1]), sc.pos(es[2])
	if a[1] > .5 || b[1] > .5 || !near(c[1], 5, .002) {
		t.Errorf("after a change of ends: %v %v %v", a, b, c)
	}
	for range 300 {
		sc.tick(1)
		if d := sc.pos(es[1]).Sub(vec3{0, 7, 0}).Len(); d > 10.2 {
			t.Fatalf("the rope is %v m long", d)
		}
	}
}

// Free pairs of every kind, spinning, keep their momentum.
func TestJointsConserveMomentum(t *testing.T) {
	for kind := physics.JointFixed; kind <= physics.JointDistance; kind++ {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		es := []world.Entity{
			sc.body(1, vec3{-.6, 0, 0}, ident(), cube(.5), free),
			sc.body(2, vec3{.6, 0, 0}, ident(), ball(.5), free),
			sc.body(3, vec3{1.8, 0, 0}, ident(), cube(.5), free),
		}
		sc.rigid(es[0]).Mass = 4
		sc.rigid(es[0]).LinearVelocity, sc.rigid(es[1]).AngularVelocity = vec3{1, 2, 0}, vec3{1, 3, -2}
		for i := range 2 {
			sc.join(es[i], es[i+1], func(j *physics.Joint) {
				j.Kind, j.Anchor, j.Axis = kind, vec3{.6, 0, 0}, vec3{1, 1, 0}
				j.Limited, j.Min, j.Max = true, -.3, .3
				if kind == physics.JointDistance {
					j.Min, j.Max, j.Length = 1, 1.5, 1
				}
			})
		}
		p0, l0, e0 := sc.momentum(es)
		sc.tick(300)
		sc.noneRefused()
		p1, l1, e1 := sc.momentum(es)
		if d := p1.Sub(p0).Len(); d > .002 {
			t.Errorf("kind %d: momentum went from %v to %v", kind, p0, p1)
		}
		if d := l1.Sub(l0).Len(); d > .02*l0.Len() {
			t.Errorf("kind %d: angular momentum went from %v to %v", kind, l0, l1)
		}
		if e1 > e0*1.01 {
			t.Errorf("kind %d: energy went from %v to %v", kind, e0, e1)
		}
	}
}

// Two bodies fixed together move as one.
func TestFixedIsRigid(t *testing.T) {
	sc := newScene(t)
	// A shelf of three boxes from a wall, 1 kg each.
	wall := sc.solid(9, vec3{}, ident(), box(vec3{.5, 2, 2}))
	up := wall
	var es []world.Entity
	for i := range 3 {
		e := sc.body(1+i, vec3{1 + float32(i), 0, 0}, ident(), box(vec3{.5, .1, .3}), sleepless)
		sc.join(e, up, func(j *physics.Joint) { j.Anchor = vec3{-.5, 0, 0} })
		es, up = append(es, e), e
	}
	sc.tick(600)
	for i, e := range es {
		p := sc.pos(e)
		if want := float32(1 + i); !near(p[0], want, .01) || !near(p[1], 0, .05) || !near(p[2], 0, .001) {
			t.Errorf("box %d sags to %v", i, p)
		}
	}
}

func TestJointsBreak(t *testing.T) {
	// 2 kg hang with 19.62 N, and 1 m out from a fixed joint with 19.62 N·m.
	for _, c := range []struct {
		name           string
		kind           uint8
		at             vec3
		force, torque  float32
		breaks         bool
		wantF, wantTor float32
	}{
		{"holds", physics.JointBall, vec3{0, -1, 0}, 20.5, 0, false, 0, 0},
		{"pulled apart", physics.JointBall, vec3{0, -1, 0}, 19, 0, true, 19.62, 0},
		{"rod", physics.JointDistance, vec3{0, -1, 0}, 19, 0, true, 19.62, 0},
		{"slider", physics.JointSlider, vec3{0, -1, 0}, 19, 0, true, 19.62, 0},
		{"bracket holds", physics.JointFixed, vec3{1, 0, 0}, 20.5, 20.5, false, 0, 0},
		{"bent off", physics.JointFixed, vec3{1, 0, 0}, 0, 19, true, 19.62, 19.62},
		{"hinge bent off", physics.JointHinge, vec3{1, 0, 0}, 0, 19, true, 19.62, 19.62},
	} {
		sc := newScene(t)
		e := sc.body(1, c.at, ident(), cube(.2), func(b *physics.RigidBody) { b.Mass = 2 })
		sc.join(e, nobody, func(j *physics.Joint) {
			j.Kind, j.Axis, j.Anchor, j.Length = c.kind, vec3{1, 0, 0}, c.at.Mul(-1), 0
			if c.kind == physics.JointDistance {
				j.Anchor = vec3{}
			}
		})
		// Load it gently, so that nothing swings.
		var got []physics.JointBreak
		for k := range 240 {
			_ = sc.sp.SetGravity(vec3{0, -9.81 * min(1, float32(k)/120), 0})
			if k == 180 {
				sc.jointOf(e).BreakForce, sc.jointOf(e).BreakTorque = c.force, c.torque
			}
			sc.tick(1)
			got = append(got, sc.sp.Breaks()...)
		}
		sc.noneRefused()
		if (len(got) == 1) != c.breaks || len(got) > 1 || sc.jointOf(e).Broken != c.breaks {
			t.Errorf("%s: breaks %v, broken %v", c.name, got, sc.jointOf(e).Broken)
			continue
		}
		if !c.breaks {
			continue
		}
		if b := got[0]; b.Joint != id(1) || b.Other != (uuid.UUID{}) || !near(b.Force, c.wantF, .2) || !near(b.Torque, c.wantTor, .4) {
			t.Errorf("%s: %+v, want %v N and %v N·m", c.name, b, c.wantF, c.wantTor)
		}
		if y, want := sc.pos(e)[1], c.at[1]-9.81/2*.95; y > want {
			t.Errorf("%s: at %v, want falling below %v", c.name, y, want)
		}
		// Mended, it holds again.
		j := sc.jointOf(e)
		j.BreakForce, j.BreakTorque, j.Broken = 0, 0, false
		sc.tick(120)
		if p := sc.pos(e); p.Sub(c.at).Len() > .2 && c.kind != physics.JointHinge && c.kind != physics.JointDistance {
			t.Errorf("%s: mended, it is at %v", c.name, p)
		}
	}
}

func TestChainSleepsAndWakes(t *testing.T) {
	settle := func() (*scene, []world.Entity) {
		sc := newScene(t)
		es := sc.chain(1, 6, vec3{0, 5, 0}, 0, nil)
		sc.rigid(es[5]).LinearVelocity = vec3{.5, 0, 0}
		for _, e := range es {
			sc.rigid(e).LinearDamping = 2
		}
		for k := 0; k < 30 && !sc.rigid(es[0]).Sleeping; k++ {
			sc.tick(60)
			for _, e := range es {
				if sc.rigid(e).Sleeping != sc.rigid(es[0]).Sleeping {
					t.Fatal("a part of the chain sleeps")
				}
			}
		}
		if !sc.rigid(es[0]).Sleeping {
			t.Fatal("the chain never sleeps")
		}
		return sc, es
	}
	sc, es := settle()
	was := *sc.xf(es[5])
	sc.tick(30)
	if *sc.xf(es[5]) != was {
		t.Error("a sleeping chain moved")
	}
	for name, stir := range map[string]func(sc *scene, es []world.Entity){
		"a link":        func(sc *scene, _ []world.Entity) { sc.sp.Wake(id(6)) },
		"joint removed": func(sc *scene, es []world.Entity) { sc.s.Remove(es[3], physics.JointComponentID) },
		"broken":        func(sc *scene, es []world.Entity) { sc.jointOf(es[3]).Broken = true },
		"changed":       func(sc *scene, es []world.Entity) { sc.jointOf(es[0]).OtherAnchor[0] = .1 },
		"link gone":     func(sc *scene, es []world.Entity) { _ = sc.s.Destroy(es[2]) },
		"a new joint": func(sc *scene, es []world.Entity) {
			e := sc.body(50, vec3{0, 2, 0}, ident(), ball(.1), nil)
			sc.join(e, es[5], func(j *physics.Joint) { j.Kind = physics.JointBall })
		},
	} {
		sc, es := settle()
		stir(sc, es)
		sc.tick(1)
		for i, e := range es {
			if name == "link gone" && i == 2 {
				continue
			}
			// What hangs free of the change may sleep on.
			if i >= 3 && sc.rigid(e).Sleeping {
				t.Errorf("%s: link %d sleeps", name, i)
			}
		}
	}
	// A world file keeps it asleep, and one link wakes it all.
	sc, _ = settle()
	data := world.AppendWorld(nil, sc.s, core.SnapshotPersist)
	again := newScene(t)
	if err := world.LoadWorld(again.s, data, core.SnapshotPersist); err != nil {
		t.Fatal(err)
	}
	asleep := func() (n int) {
		for i := range 6 {
			if e, _ := again.s.Lookup(id(1 + i)); again.rigid(e).Sleeping {
				n++
			}
		}
		return n
	}
	again.tick(10)
	if n := asleep(); n != 6 {
		t.Errorf("%d of 6 links sleep after loading", n)
	}
	e, _ := again.s.Lookup(id(2))
	again.rigid(e).LinearVelocity = vec3{.1, 0, 0}
	again.tick(1)
	if n := asleep(); n != 0 {
		t.Errorf("%d links slept through it", n)
	}
}

// Ends that the joint cannot move take the body along.
func TestJointFollowsItsOtherEnd(t *testing.T) {
	for name, make := range map[string]func(sc *scene) world.Entity{
		"kinematic": func(sc *scene) world.Entity { return sc.solid(1, vec3{0, 5, 0}, ident(), kinematic(cube(.3))) },
		"plain":     func(sc *scene) world.Entity { return sc.entity(1, vec3{0, 5, 0}, ident()) },
		"static":    func(sc *scene) world.Entity { return sc.solid(1, vec3{0, 5, 0}, ident(), cube(.3)) },
	} {
		sc := newScene(t)
		hand := make(sc)
		// The joint may be on either of the two.
		e := sc.body(2, vec3{1, 5, 0}, ident(), cube(.2), nil)
		sc.join(hand, e, func(j *physics.Joint) { j.Anchor = vec3{.5, 0, 0} })
		sc.tick(120)
		if !sc.rigid(e).Sleeping {
			t.Fatalf("%s: held still, it does not sleep", name)
		}
		for k := range 120 {
			x := sc.xf(hand)
			x.Position[0] += 2 * dt
			x.Rotation = mgl32.QuatRotate(pi/2*float32(k+1)/120, vec3{0, 1, 0})
			sc.tick(1)
			want := x.Position.Add(x.Rotation.Rotate(vec3{1, 0, 0}))
			if d := sc.pos(e).Sub(want).Len(); d > .02 {
				t.Fatalf("%s: tick %d: %v m from its place", name, k, d)
			}
		}
		// After a jump it comes along without being thrown.
		sc.xf(hand).Position = vec3{0, 8, 0}
		for range 180 {
			sc.tick(1)
			if v := sc.rigid(e).LinearVelocity.Len(); v > 12 {
				t.Fatalf("%s: thrown at %v m/s", name, v)
			}
		}
		if d := sc.pos(e).Sub(vec3{0, 8, -1}).Len(); d > .01 {
			t.Errorf("%s: %v m from its place after a jump", name, d)
		}
	}
	// A character holds a rope's end.
	sc := newScene(t)
	sc.floor()
	c := sc.character(1, vec3{})
	e := sc.body(2, vec3{-2, .3, 0}, ident(), ball(.3), nil)
	sc.join(e, c, func(j *physics.Joint) {
		j.Kind, j.OtherAnchor, j.Max, j.Length = physics.JointDistance, vec3{0, 1, 0}, 2.5, 1
	})
	sc.walk(c, vec3{2, 0, 0}, 180)
	if x, at := sc.pos(c)[0], sc.pos(e); x < 5.9 || sc.pos(c).Add(vec3{0, 1, 0}).Sub(at).Len() > 2.52 || at[0] < 2 {
		t.Errorf("character at %v, what it drags at %v", x, at)
	}
}

// Under scaled and turned parents, and on a child of a body, anchors are
// where they are authored.
func TestParentedJoint(t *testing.T) {
	sc := newScene(t)
	frame := sc.entity(1, vec3{3, 10, 2}, mgl32.QuatRotate(.8, vec3{0, 1, 0}))
	sc.xf(frame).Scale = vec3{2, 2, 2}
	child := func(n int, of world.Entity, pos vec3) world.Entity {
		e := sc.entity(n, pos, ident())
		add[world.Parent](sc, e, world.ParentComponentID).Entity = sc.s.ID(of)
		return e
	}
	global := func(e world.Entity) world.GlobalTransform { g, _ := world.WorldTransform(sc.s, e); return g }
	rigid := func(e world.Entity) {
		*add[physics.Collider](sc, e, physics.ColliderComponentID) = cube(.1)
		sleepless(add[physics.RigidBody](sc, e, physics.RigidBodyComponentID))
	}
	hook, weight := child(2, frame, vec3{0, 1, 0}), child(3, frame, vec3{0, .5, 0})
	rigid(weight)
	sc.join(weight, hook, func(j *physics.Joint) { j.Kind, j.Anchor = physics.JointBall, vec3{0, .5, 0} })
	if a := sc.jointOf(weight).OtherAnchor; a.Len() > 1e-5 {
		t.Fatalf("attached at %v, want the hook's origin", a)
	}
	// Below it a second weight, jointed to a place on the first: 1 m down.
	place := child(4, weight, vec3{0, -.25, 0})
	low := child(5, weight, vec3{0, -.5, 0})
	rigid(low)
	sc.join(place, low, func(j *physics.Joint) { j.Kind = physics.JointBall })
	sc.tick(120)
	sc.noneRefused()
	if a, b := global(weight).Position, global(low).Position; !near(a[1], 11, .002) || !near(b[1], 10, .003) || a.Sub(b).Len() > 1.003 {
		t.Errorf("weights at %v and %v", a, b)
	}
	// Knocked, they stay together.
	sc.rigid(low).LinearVelocity = vec3{3, 0, 1}
	for range 240 {
		sc.tick(1)
		a, b := global(place).Position, global(low)
		if d := a.Sub(b.Position.Add(b.Rotation.Rotate(vec3{0, .5, 0}))).Len(); d > .01 {
			t.Fatalf("%v m apart", d)
		}
		if d := global(weight).Position.Sub(global(hook).Position).Len(); !near(d, 1, .01) {
			t.Fatalf("%v m from the hook", d)
		}
	}
}

func TestJoinedBodiesCollideOnDemand(t *testing.T) {
	for _, collide := range []bool{false, true} {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		post := sc.solid(1, vec3{}, ident(), cube(.5))
		a := sc.body(2, vec3{1.2, 0, 0}, ident(), cube(.5), free)
		b := sc.body(3, vec3{2.4, 0, 0}, ident(), cube(.5), free)
		slide := func(j *physics.Joint) {
			j.Kind, j.Axis, j.Collide = physics.JointSlider, vec3{1, 0, 0}, collide
		}
		sc.join(a, post, slide)
		sc.join(b, a, slide)
		// Fast enough to be swept, too.
		sc.rigid(b).LinearVelocity, sc.rigid(a).LinearVelocity = vec3{-60, 0, 0}, vec3{-40, 0, 0}
		var pairs []uuid.UUID
		for range 30 {
			sc.tick(1)
			for _, c := range sc.sp.Contacts() {
				if c.Phase == physics.TriggerEnter {
					pairs = append(pairs, c.Body, c.Other)
				}
			}
		}
		x, y := sc.pos(a)[0], sc.pos(b)[0]
		if collide && (len(pairs) < 4 || x < .95 || y < x+.95) {
			t.Errorf("colliding: at %v and %v", x, y)
		}
		// The last box meets the post, which is not joined to it.
		if !collide && (x > -15 || !near(y, 1, .03) || !slices.Equal(pairs, []uuid.UUID{id(3), id(1)})) {
			t.Errorf("not colliding: at %v and %v after contacts of %v", x, y, pairs)
		}
	}
}

// ragdoll makes 11 jointed bodies standing at a place: pelvis, chest, head,
// and upper and lower arms and legs.
func (sc *scene) ragdoll(first int, at vec3, order func(int) int, set func(*physics.RigidBody)) []world.Entity {
	type part struct {
		pos  vec3
		c    physics.Collider
		mass float32
		to   int
		hook vec3 // the joint, from the ragdoll's feet
		kind uint8
		axis vec3
		lo   float32
		hi   float32
		cone float32
	}
	down, x := vec3{0, -1, 0}, vec3{1, 0, 0}
	side := func(s float32) []part {
		return []part{
			{vec3{.28 * s, 1.22, 0}, capsule(.05, .2), 2, 1, vec3{.28 * s, 1.37, 0}, physics.JointBall, down, -.8, .8, 1.3},
			{vec3{.28 * s, .92, 0}, capsule(.04, .2), 1.5, 0, vec3{.28 * s, 1.07, 0}, physics.JointHinge, x, -2.2, 0, 0},
			{vec3{.1 * s, .65, 0}, capsule(.07, .26), 8, 0, vec3{.1 * s, .85, 0}, physics.JointBall, down, -.4, .4, .9},
			{vec3{.1 * s, .23, 0}, capsule(.05, .3), 4, 0, vec3{.1 * s, .45, 0}, physics.JointHinge, x, 0, 2.2, 0},
		}
	}
	parts := []part{
		{pos: vec3{0, .95, 0}, c: box(vec3{.15, .1, .1}), mass: 12, to: -1},
		{vec3{0, 1.25, 0}, box(vec3{.18, .18, .11}), 20, 0, vec3{0, 1.06, 0}, physics.JointBall, vec3{0, 1, 0}, -.4, .4, .5},
		{vec3{0, 1.6, 0}, ball(.11), 5, 1, vec3{0, 1.46, 0}, physics.JointBall, vec3{0, 1, 0}, -.8, .8, .6},
	}
	for i, s := range []float32{-1, 1} {
		l := side(s)
		l[1].to, l[3].to = 3+4*i, 5+4*i
		parts = append(parts, l...)
	}
	es := make([]world.Entity, len(parts))
	for k := range parts {
		i := order(k)
		es[i] = sc.body(first+i, at.Add(parts[i].pos), ident(), parts[i].c, func(b *physics.RigidBody) {
			b.Mass, b.AngularDamping = parts[i].mass, 2
			if set != nil {
				set(b)
			}
		})
	}
	for k := range parts {
		if p := &parts[order(k)]; p.to >= 0 {
			sc.join(es[order(k)], es[p.to], func(j *physics.Joint) {
				j.Kind, j.Anchor, j.Axis = p.kind, p.hook.Sub(p.pos), p.axis
				j.Limited, j.Min, j.Max, j.Swing = true, p.lo, p.hi, p.cone
			})
		}
	}
	return es
}

// apart is the greatest gap between the anchors of the joints of es.
func (sc *scene) apart(es []world.Entity) float32 {
	worst := float32(0)
	for _, e := range es {
		j, _ := sc.s.Get(e, physics.JointComponentID).(*physics.Joint)
		if j == nil {
			continue
		}
		o, _ := sc.s.Lookup(j.Other)
		a, b := sc.xf(e), sc.xf(o)
		worst = max(worst, a.Position.Add(a.Rotation.Rotate(j.Anchor)).Sub(b.Position.Add(b.Rotation.Rotate(j.OtherAnchor))).Len())
	}
	return worst
}

func TestRagdollSettles(t *testing.T) {
	for seed := range uint64(4) {
		sc := newScene(t)
		sc.floor()
		es := sc.ragdoll(1, vec3{0, 1 + float32(seed), 0}, inOrder, nil)
		r := rand.New(rand.NewPCG(seed, 9))
		for _, e := range es {
			sc.rigid(e).LinearVelocity = vec3{2 * r.Float32(), 0, 2*r.Float32() - 1}
		}
		gap, asleep := float32(0), false
		for k := 0; k < 1200 && !asleep; k++ {
			sc.tick(1)
			if k > 0 {
				gap = max(gap, sc.apart(es))
			}
			asleep = true
			for i, e := range es {
				b := sc.rigid(e)
				asleep = asleep && b.Sleeping
				if v := b.LinearVelocity.Len(); !(v < 18) {
					t.Fatalf("seed %d: part %d at %v m/s", seed, i, v)
				}
				if y := sc.pos(e)[1]; !(y > 0) {
					t.Fatalf("seed %d: part %d is in the floor: %v", seed, i, y)
				}
			}
		}
		sc.noneRefused()
		if gap > .08 {
			t.Errorf("seed %d: a joint came %v m apart", seed, gap)
		}
		if !asleep {
			t.Errorf("seed %d: still awake after 20 s", seed)
		}
		for i, e := range es {
			if y := sc.pos(e)[1]; y > .6 {
				t.Errorf("seed %d: part %d rests at %v m", seed, i, y)
			}
		}
	}
}

// contraption is ragdolls, a bridge, a motor door and a breaking lamp, with
// a hand that moves.
func contraption(t testing.TB, order func(i, n int) int) (*scene, func(n int)) {
	sc := newScene(t)
	in := func(n int) func(int) int { return func(i int) int { return order(i, n) } }
	made := []func(){
		func() { sc.floor() },
		func() { sc.ragdoll(100, vec3{0, 1, 0}, in(11), nil) },
		func() { sc.ragdoll(200, vec3{.3, 3, .2}, in(11), nil) },
		func() { sc.chain(300, 8, vec3{3, 6, 0}, 10, nil) },
		func() {
			hand := sc.solid(400, vec3{-3, 2, 0}, ident(), kinematic(cube(.2)))
			e := sc.body(401, vec3{-2, 2, 0}, ident(), box(vec3{.6, .1, .3}), nil)
			sc.join(e, hand, func(j *physics.Joint) {
				j.Kind, j.Anchor, j.Axis, j.Motor, j.Target, j.MaxForce = physics.JointHinge, vec3{-1, 0, 0}, vec3{0, 1, 0}, physics.MotorSpeed, 3, 20
			})
		},
		func() {
			e := sc.body(500, vec3{0, 5, 3}, ident(), ball(.3), nil)
			sc.join(e, nobody, func(j *physics.Joint) {
				j.Kind, j.Length, j.OtherAnchor, j.Max, j.Frequency, j.BreakForce = physics.JointDistance, 1, vec3{1, 7, 3}, 3, 2, 60
			})
		},
	}
	for i := range made {
		made[order(i, len(made))]()
	}
	return sc, func(n int) {
		for range n {
			hand, _ := sc.s.Lookup(id(400))
			a := float64(sc.app.Clock().Tick()) / 30
			sc.xf(hand).Position = vec3{-3, 2 + .5*float32(math.Sin(a)), float32(math.Cos(a / 2))}
			sc.tick(1)
		}
	}
}

func TestJointsReplay(t *testing.T) {
	straight := func(i, _ int) int { return i }
	run := func(order func(int, int) int) (out []uint64) {
		sc, step := contraption(t, order)
		broke := 0
		for range 300 {
			step(1)
			broke += len(sc.sp.Breaks())
			out = append(out, sc.w.StateHash())
		}
		sc.noneRefused()
		if broke != 1 {
			t.Errorf("%d joints broke, want the spring", broke)
		}
		return out
	}
	want := run(straight)
	for name, order := range map[string]func(int, int) int{
		"again":    straight,
		"reversed": func(i, n int) int { return n - 1 - i },
		"shuffled": func(i, n int) int { return rand.New(rand.NewPCG(7, uint64(n))).Perm(n)[i] },
	} {
		got := run(order)
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: state hash differs from tick %d", name, i+1)
				break
			}
		}
	}
}

func TestJointsCheckpoint(t *testing.T) {
	sc, step := contraption(t, func(i, _ int) int { return i })
	for _, at := range []int{20, 90} {
		step(at)
		saved, err := sc.w.CheckpointResources()
		if err != nil {
			t.Fatal(err)
		}
		tick, hash := sc.app.Clock().Tick(), sc.w.StateHash()
		run := func() (out []uint64) {
			for range 100 {
				step(1)
				out = append(out, sc.w.StateHash())
			}
			return out
		}
		want := run()
		if err := sc.w.RestoreResources(saved); err != nil {
			t.Fatal(err)
		}
		sc.app.Clock().Restore(tick)
		if got := sc.w.StateHash(); got != hash {
			t.Fatalf("restored hash %x, want %x", got, hash)
		}
		if len(sc.sp.Breaks()) != 0 {
			t.Error("restoring broke joints")
		}
		if got := run(); !slices.Equal(got, want) {
			t.Fatal("the restored branch went another way")
		}
	}
}

func TestJointsAllocateNothing(t *testing.T) {
	sc, step := contraption(t, func(i, _ int) int { return i })
	bad := sc.body(600, vec3{20, 5, 0}, ident(), cube(.5), nil)
	add[physics.Joint](sc, bad, physics.JointComponentID).Other = id(601)
	step(300)
	if n := testing.AllocsPerRun(100, func() { step(1) }); n != 0 {
		t.Errorf("a step allocates %v times", n)
	}
	if n := len(sc.sp.RefusedJoints()); n != 1 {
		t.Errorf("%d refused", n)
	}
}

func TestRefusedJoints(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	hinge := func(set func(*physics.Joint)) func(*scene, *physics.Joint) {
		return func(_ *scene, j *physics.Joint) { j.Kind = physics.JointHinge; set(j) }
	}
	rope := func(set func(*physics.Joint)) func(*scene, *physics.Joint) {
		return func(_ *scene, j *physics.Joint) { j.Kind = physics.JointDistance; set(j) }
	}
	for _, c := range []struct {
		name string
		set  func(*scene, *physics.Joint)
		want string
	}{
		{"missing", func(_ *scene, j *physics.Joint) { j.Other = id(99) }, "does not exist"},
		{"itself", func(_ *scene, j *physics.Joint) { j.Other = id(1) }, "same body"},
		{"a place on itself", func(sc *scene, j *physics.Joint) {
			add[world.Parent](sc, sc.entity(3, vec3{}, ident()), world.ParentComponentID).Entity = id(1)
			j.Other = id(3)
		}, "same body"},
		{"no transform", func(sc *scene, j *physics.Joint) {
			if _, err := sc.s.Spawn(id(3)); err != nil {
				t.Fatal(err)
			}
			j.Other = id(3)
		}, "other: no world.transform"},
		{"lost", func(sc *scene, j *physics.Joint) {
			sc.entity(3, vec3{nan, 0, 0}, ident())
			j.Other = id(3)
		}, "other: the transform is not finite"},
		{"kind", func(_ *scene, j *physics.Joint) { j.Kind = 9 }, "kind"},
		{"motor", hinge(func(j *physics.Joint) { j.Motor = 9 }), "motor"},
		{"anchor", func(_ *scene, j *physics.Joint) { j.Anchor[1] = nan }, "anchor"},
		{"far anchor", func(_ *scene, j *physics.Joint) { j.Anchor[1] = 101 }, "over 100 m"},
		{"huge anchor", func(_ *scene, j *physics.Joint) { j.Anchor[1] = 1e38 }, "over 100 m"},
		{"rest", func(_ *scene, j *physics.Joint) { j.Rest.V[1] = inf }, "rest"},
		{"axis 0", hinge(func(j *physics.Joint) { j.Axis = vec3{} }), "axis"},
		{"axis NaN", hinge(func(j *physics.Joint) { j.Axis[0] = nan }), "axis"},
		{"min > max", hinge(func(j *physics.Joint) { j.Limited, j.Min, j.Max = true, 1, 0 }), "min is above max"},
		{"min NaN", hinge(func(j *physics.Joint) { j.Limited, j.Min = true, nan }), "min and max"},
		{"past a turn", hinge(func(j *physics.Joint) { j.Limited, j.Max = true, 4 }), "-π and π"},
		{"swing", func(_ *scene, j *physics.Joint) { j.Kind, j.Limited, j.Swing = physics.JointBall, true, -1 }, "swing"},
		{"rope min", rope(func(j *physics.Joint) { j.Min = -1 }), "distance"},
		{"rope of nothing", rope(func(j *physics.Joint) { j.Max = 0 }), "distance"},
		{"length", rope(func(j *physics.Joint) { j.Length = nan }), "length"},
		{"frequency", rope(func(j *physics.Joint) { j.Frequency = -1 }), "frequency"},
		{"damping", hinge(func(j *physics.Joint) { j.Motor, j.Damping = physics.MotorSpeed, inf }), "damping"},
		{"target", hinge(func(j *physics.Joint) { j.Motor, j.Target = physics.MotorSpeed, nan }), "target"},
		{"force", hinge(func(j *physics.Joint) { j.Motor, j.MaxForce = physics.MotorSpeed, -1 }), "max_force"},
		{"break", func(_ *scene, j *physics.Joint) { j.BreakTorque = nan }, "break"},
	} {
		sc := newScene(t)
		e := sc.body(1, vec3{0, 5, 0}, ident(), cube(.5), nil)
		j := physics.DefaultJoint()
		c.set(sc, &j)
		*add[physics.Joint](sc, e, physics.JointComponentID) = j
		sc.tick(30)
		got := sc.sp.RefusedJoints()
		if len(got) != 1 || got[0].Joint != id(1) || got[0].Other != j.Other || !strings.Contains(got[0].Reason, c.want) {
			t.Errorf("%s: refused %v, want %q", c.name, got, c.want)
		}
		if y := sc.pos(e)[1]; !near(y, 5-9.81/8, .03) {
			t.Errorf("%s: at %v, want in free fall", c.name, y)
		}
	}
	// Neither end is a body: one was refused, the other is none.
	sc := newScene(t)
	e := sc.body(1, vec3{0, 5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = -1 })
	post := sc.entity(2, vec3{}, ident())
	sc.join(e, post, func(*physics.Joint) {})
	sc.tick(1)
	if got := sc.sp.RefusedJoints(); len(got) != 1 || !strings.Contains(got[0].Reason, "neither") {
		t.Errorf("refused %v", got)
	}
	sc.rigid(e).Mass = 1
	sc.tick(60)
	sc.noneRefused()
	if y := sc.pos(e)[1]; !near(y, 5, .001) {
		t.Errorf("mended: at %v", y)
	}
}

func FuzzJoint(f *testing.F) {
	f.Add(uint8(2), uint8(1), true, float32(0), float32(1), float32(0), float32(1), float32(0), float32(-1), float32(1), float32(.5), float32(3), float32(1))
	f.Add(uint8(3), uint8(2), false, float32(1e9), float32(1e-9), float32(0), float32(0), float32(1), float32(-1), float32(1), float32(1e30), float32(1e30), float32(1e30))
	f.Add(uint8(1), uint8(0), true, float32(9e3), float32(0), float32(0), float32(1e-13), float32(1e-11), float32(-3), float32(3), float32(0), float32(1e38), float32(0))
	f.Add(uint8(4), uint8(0), true, float32(math.NaN()), float32(0), float32(0), float32(1), float32(0), float32(0), float32(1e-30), float32(0), float32(1e38), float32(1e38))
	f.Fuzz(func(t *testing.T, kind, motor uint8, limited bool, ax, ay, az, ux, uy, lo, hi, swing, freq, force float32) {
		sc := newScene(t)
		sc.floor()
		a := sc.body(1, vec3{0, 2, 0}, ident(), cube(.3), nil)
		b := sc.body(2, vec3{.5, 3, 0}, ident(), capsule(.1, .5), nil)
		for _, e := range []world.Entity{a, b} {
			j := add[physics.Joint](sc, e, physics.JointComponentID)
			*j = physics.Joint{Kind: kind, Motor: motor, Limited: limited, Anchor: vec3{ax, ay, az}, Axis: vec3{ux, uy, 0},
				OtherAnchor: vec3{az, ax, 1}, Min: lo, Max: hi, Swing: swing, Length: swing, Frequency: freq, Damping: force, Target: hi,
				MaxForce: force, Rest: quat{W: ux, V: vec3{uy, lo, hi}}}
			if e == a {
				j.Other = id(2)
			}
		}
		// Out of reach of anything thrown.
		sc.solid(4, vec3{2000, -.5, 0}, ident(), cube(.5))
		by := sc.body(3, vec3{2000, .5, 0}, ident(), cube(.5), nil)
		sc.tick(40)
		for _, e := range []world.Entity{a, b, by} {
			p, r := sc.xf(e), sc.rigid(e)
			for _, x := range []float32{p.Position.Len(), p.Rotation.Len(), r.LinearVelocity.Len(), r.AngularVelocity.Len()} {
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					t.Fatalf("%+v %+v", p, r)
				}
			}
		}
		if y := sc.pos(by)[1]; !near(y, .5, .01) {
			t.Fatalf("a bystander went to %v", sc.pos(by))
		}
	})
}

// BenchmarkJoints is a tick of 100 ragdolls, 1100 bodies and 1000 joints:
// kept awake on a floor, and asleep.
func BenchmarkJoints(b *testing.B) {
	for _, sleep := range []bool{false, true} {
		name := "awake"
		if sleep {
			name = "asleep"
		}
		b.Run(name, func(b *testing.B) {
			sc := newScene(b)
			sc.floor()
			for i := range 100 {
				sc.ragdoll(1+11*i, vec3{float32(i%10) * 2, .1, float32(i/10) * 2}, inOrder, func(b *physics.RigidBody) { b.CanSleep = sleep })
			}
			sc.tick(900)
			awake := 0
			for i := range 1100 {
				if e, _ := sc.s.Lookup(id(1 + i)); !sc.rigid(e).Sleeping {
					awake++
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				sc.tick(1)
			}
			b.ReportMetric(float64(awake), "awake")
		})
	}
}

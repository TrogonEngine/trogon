package physics_test

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

type (
	vec3 = mgl32.Vec3
	quat = mgl32.Quat
)

const dt = float32(1) / core.DefaultTickRate

// scene is an App with the world store and physics, a paused clock and one
// play world.
type scene struct {
	t   testing.TB
	app *core.App
	w   *core.World
	s   world.Store
	sp  physics.Space
}

func newScene(t testing.TB, extra ...core.Plugin) *scene {
	t.Helper()
	app := core.NewApp(append([]core.Plugin{store.NewPlugin(), physicsplugin.NewPlugin()}, extra...)...)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	sp, ok := physics.SpaceOf(w)
	if !ok {
		t.Fatal("no physics.Space on the world")
	}
	return &scene{t: t, app: app, w: w, s: s, sp: sp}
}

func (sc *scene) tick(n int) {
	for range n {
		sc.app.Clock().RequestTicks(1)
		if err := sc.app.Frame(time.Millisecond); err != nil {
			sc.t.Fatal(err)
		}
	}
}

func id(n int) uuid.UUID {
	// The low bits first, so that ID order is not spawn order.
	return uuid.UUID{byte(n * 151), 6: 0x70, 8: 0x80, 14: byte(n >> 8), 15: byte(n)}
}

func (sc *scene) entity(n int, pos vec3, rot quat) world.Entity {
	sc.t.Helper()
	e, err := sc.s.Spawn(id(n))
	if err != nil {
		sc.t.Fatal(err)
	}
	*add[world.Transform](sc, e, world.TransformComponentID) = world.Transform{Position: pos, Rotation: rot, Scale: vec3{1, 1, 1}}
	return e
}

func add[T any](sc *scene, e world.Entity, c core.ComponentID) *T {
	sc.t.Helper()
	p, err := sc.s.Add(e, c)
	if err != nil {
		sc.t.Fatal(err)
	}
	return p.(*T)
}

func box(half vec3) physics.Collider {
	c := physics.DefaultCollider()
	c.HalfExtents = half
	return c
}

func cube(half float32) physics.Collider { return box(vec3{half, half, half}) }

func ball(r float32) physics.Collider {
	c := physics.DefaultCollider()
	c.Shape, c.Radius = physics.ShapeSphere, r
	return c
}

func capsule(r, h float32) physics.Collider {
	c := physics.DefaultCollider()
	c.Shape, c.Radius, c.Height = physics.ShapeCapsule, r, h
	return c
}

// solid adds an entity with a collider.
func (sc *scene) solid(n int, pos vec3, rot quat, c physics.Collider) world.Entity {
	sc.t.Helper()
	e := sc.entity(n, pos, rot)
	*add[physics.Collider](sc, e, physics.ColliderComponentID) = c
	return e
}

// body adds a dynamic body.
func (sc *scene) body(n int, pos vec3, rot quat, c physics.Collider, set func(*physics.RigidBody)) world.Entity {
	sc.t.Helper()
	e := sc.solid(n, pos, rot, c)
	b := add[physics.RigidBody](sc, e, physics.RigidBodyComponentID)
	if set != nil {
		set(b)
	}
	return e
}

func (sc *scene) floor() { sc.solid(9000, vec3{0, -0.5, 0}, ident(), box(vec3{50, 0.5, 50})) }

func (sc *scene) rigid(e world.Entity) *physics.RigidBody {
	return sc.s.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody)
}

func (sc *scene) xf(e world.Entity) *world.Transform {
	return sc.s.Get(e, world.TransformComponentID).(*world.Transform)
}

func (sc *scene) pos(e world.Entity) vec3 { return sc.xf(e).Position }

func ident() quat { return mgl32.QuatIdent() }

func near(a, b, tol float32) bool { return float32(math.Abs(float64(a-b))) <= tol }

func TestFreeFall(t *testing.T) {
	sc := newScene(t)
	g := float32(9.81)
	e := sc.body(1, vec3{0, 100, 0}, ident(), cube(.5), nil)
	half := sc.body(2, vec3{10, 100, 0}, ident(), ball(.5), func(b *physics.RigidBody) { b.GravityScale = .5 })
	up := sc.body(3, vec3{20, 0, 0}, ident(), capsule(.3, 1), func(b *physics.RigidBody) { b.LinearVelocity = vec3{3, 20, 0} })
	damped := sc.body(4, vec3{30, 100, 0}, ident(), ball(.5), func(b *physics.RigidBody) {
		b.GravityScale, b.LinearDamping, b.LinearVelocity = 0, 1, vec3{0, 0, 5}
	})
	sc.tick(120)
	// Two seconds; the substeps' error is g*t*h/2 with h = 1/240 s.
	for _, c := range []struct {
		name      string
		got, want float32
	}{
		{"fall", sc.pos(e)[1], 100 - g*2*2/2},
		{"speed", sc.rigid(e).LinearVelocity[1], -2 * g},
		{"half gravity", sc.pos(half)[1], 100 - g*2*2/4},
		{"thrown, height", sc.pos(up)[1], 20*2 - g*2*2/2},
		{"thrown, length", sc.pos(up)[0], 26},
		{"damped speed", sc.rigid(damped).LinearVelocity[2], 5 * float32(math.Exp(-2))},
		{"damped way", sc.pos(damped)[2], 5 * (1 - float32(math.Exp(-2)))},
	} {
		if !near(c.got, c.want, .05) {
			t.Errorf("%s: %v, want %v", c.name, c.got, c.want)
		}
	}
	if r := sc.xf(e).Rotation; r != ident() {
		t.Errorf("a falling box turned: %v", r)
	}
}

// sleepless keeps a body simulated, so that rest is the solver's work.
func sleepless(b *physics.RigidBody) { b.CanSleep = false }

func TestRestsWithoutDrift(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	type resting struct {
		name   string
		e      world.Entity
		height float32
		at     world.Transform
	}
	lying := mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1})
	list := []resting{
		{name: "cube", height: .5, e: sc.body(1, vec3{0, .6, 0}, ident(), cube(.5), sleepless)},
		{name: "ball", height: .5, e: sc.body(2, vec3{5, .6, 0}, ident(), ball(.5), sleepless)},
		{name: "lying capsule", height: .25, e: sc.body(3, vec3{10, .4, 0}, lying, capsule(.25, 1), sleepless)},
		{name: "plate", height: .1, e: sc.body(4, vec3{15, .2, 0}, ident(), box(vec3{2, .1, 1}), sleepless)},
		{name: "heavy cube", height: .5, e: sc.body(5, vec3{20, .6, 0}, ident(), cube(.5), func(b *physics.RigidBody) {
			b.CanSleep, b.Mass = false, 5000
		})},
		{name: "die", height: .01, e: sc.body(6, vec3{25, .02, 0}, ident(), cube(.01), sleepless)},
	}
	sc.tick(60)
	for i := range list {
		list[i].at = *sc.xf(list[i].e)
	}
	sc.tick(600) // 10 s
	for _, r := range list {
		now, b := sc.xf(r.e), sc.rigid(r.e)
		d := now.Position.Sub(r.at.Position)
		if d[0]*d[0]+d[2]*d[2] > 1e-3*1e-3 {
			t.Errorf("%s drifted by %v", r.name, d)
		}
		if y := now.Position[1]; y > r.height+1e-3 || y < r.height-.006 {
			t.Errorf("%s rests at %v, want %v less at most the slop", r.name, y, r.height)
		}
		if q := now.Rotation.Inverse().Mul(r.at.Rotation); math.Abs(float64(q.W)) < .99999 {
			t.Errorf("%s turned from %v to %v", r.name, r.at.Rotation, now.Rotation)
		}
		if v, w := b.LinearVelocity.Len(), b.AngularVelocity.Len(); v > 1e-3 || w > 1e-2 {
			t.Errorf("%s still moves: %v, %v", r.name, b.LinearVelocity, b.AngularVelocity)
		}
	}
}

func TestStackStandsAndSleeps(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	var es []world.Entity
	for i := range 10 {
		es = append(es, sc.body(1+i, vec3{0, .5 + float32(i), 0}, ident(), cube(.5), nil))
	}
	sc.tick(300)
	for i, e := range es {
		if p := sc.pos(e); !near(p[1], .5+float32(i), .1) || !near(p[0], 0, .03) || !near(p[2], 0, .03) {
			t.Errorf("box %d at %v", i, p)
		}
		if b := sc.rigid(e); !b.Sleeping || b.LinearVelocity != (vec3{}) || b.AngularVelocity != (vec3{}) {
			t.Errorf("box %d is not asleep: %+v", i, b)
		}
	}
	// The hash stands still with the pile.
	was := *sc.xf(es[9])
	sc.tick(60)
	if *sc.xf(es[9]) != was {
		t.Errorf("a sleeping box moved from %v to %v", was, *sc.xf(es[9]))
	}
	// Without the bottom box the others wake and come down.
	if err := sc.s.Destroy(es[0]); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	for i, e := range es[1:] {
		if sc.rigid(e).Sleeping {
			t.Errorf("box %d sleeps on nothing", i+1)
		}
	}
	sc.tick(300)
	if p := sc.pos(es[1]); !near(p[1], .5, .02) {
		t.Errorf("the second box is at %v, want on the floor", p)
	}
}

func TestSlope(t *testing.T) {
	run := func(deg, mu float32, c physics.Collider) (along float32) {
		sc := newScene(t)
		a := mgl32.DegToRad(deg)
		rot := mgl32.QuatRotate(-a, vec3{0, 0, 1}) // down towards +X
		sc.solid(1, vec3{}, rot, box(vec3{60, .5, 10}))
		e := sc.body(2, rot.Rotate(vec3{0, 1, 0}), rot, c, func(b *physics.RigidBody) {
			b.Friction, b.AngularDamping, b.CanSleep = mu, 0, false
		})
		sc.tick(120)
		return sc.pos(e).Dot(rot.Rotate(vec3{1, 0, 0}))
	}
	slide := func(deg, mu float32) float32 { // in 2 s
		a := float64(mgl32.DegToRad(deg))
		return 9.81 * (float32(math.Sin(a)) - mu*float32(math.Cos(a))) * 2
	}
	for _, c := range []struct{ deg, mu, want float32 }{
		{20, .5, 0},
		{26, .5, 0}, // atan(.5) is 26.6 degrees
		{28, .5, slide(28, .5)},
		{35, .5, slide(35, .5)},
		{40, 1, 0},
		{20, 0, slide(20, 0)},
	} {
		if x := run(c.deg, c.mu, cube(.5)); !near(x, c.want, .01+.03*c.want) {
			t.Errorf("a cube on %v degrees with friction %v went %v m, want %v", c.deg, c.mu, x, c.want)
		}
	}
	// A ball that rolls without slipping goes 5/7 as far as one that slides.
	if x, want := run(20, 1, ball(.5)), slide(20, 0)*5/7; !near(x, want, .03*want) {
		t.Errorf("a ball rolled %v m, want %v", x, want)
	}
}

func TestRestitution(t *testing.T) {
	for _, e := range []float32{0, .5, .8, 1} {
		sc := newScene(t)
		sc.floor()
		b := sc.body(1, vec3{0, 2.5, 0}, ident(), ball(.5), func(b *physics.RigidBody) { b.Restitution = e })
		c := sc.body(2, vec3{5, 2.5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Restitution = e })
		sc.tick(43) // down 2 m takes 0.64 s
		top := [2]float32{}
		for range 80 {
			sc.tick(1)
			for i, x := range []world.Entity{b, c} {
				if sc.rigid(x).LinearVelocity[1] <= 0 && top[i] == 0 {
					top[i] = sc.pos(x)[1] - .5
				}
			}
		}
		if want := 2 * e * e; !near(top[0], want, .04+.04*want) || !near(top[1], want, .04+.04*want) {
			t.Errorf("restitution %v: a ball and a cube dropped from 2 m came back to %v, want %v", e, top, want)
		}
	}
}

// momentum returns the total linear and angular momentum and the kinetic
// energy of balls and cubes of half size .5.
func (sc *scene) momentum(es []world.Entity) (p, l vec3, energy float32) {
	for _, e := range es {
		b := sc.rigid(e)
		i := b.Mass * .5 * .5 * 2 / 5
		if sc.s.Get(e, physics.ColliderComponentID).(*physics.Collider).Shape == physics.ShapeBox {
			i = b.Mass / 6
		}
		p = p.Add(b.LinearVelocity.Mul(b.Mass))
		l = l.Add(sc.pos(e).Cross(b.LinearVelocity.Mul(b.Mass))).Add(b.AngularVelocity.Mul(i))
		energy += b.Mass*b.LinearVelocity.LenSqr()/2 + i*b.AngularVelocity.LenSqr()/2
	}
	return p, l, energy
}

func TestMomentumIsConserved(t *testing.T) {
	sc := newScene(t)
	if err := sc.sp.SetGravity(vec3{}); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 2))
	var es []world.Entity
	for i := range 40 {
		c := ball(.5)
		if i%2 == 0 {
			c = cube(.5)
		}
		// All thrown at the middle.
		pos := vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5}.Normalize().Mul(4 + 4*r.Float32())
		es = append(es, sc.body(1+i, pos, mgl32.QuatRotate(r.Float32(), vec3{0, 1, 0}), c, func(b *physics.RigidBody) {
			b.Mass, b.AngularDamping, b.CanSleep = 1+4*r.Float32(), 0, false
			b.Restitution = .5
			b.LinearVelocity = pos.Mul(-1)
		}))
	}
	p0, l0, e0 := sc.momentum(es)
	hits := 0
	for range 240 {
		sc.tick(1)
		hits += len(sc.sp.Contacts())
	}
	p1, l1, e1 := sc.momentum(es)
	if hits == 0 {
		t.Fatal("nothing collided")
	}
	if d := p1.Sub(p0).Len(); d > .01 {
		t.Errorf("linear momentum went from %v to %v", p0, p1)
	}
	if d := l1.Sub(l0).Len(); d > .02*e0/5 {
		t.Errorf("angular momentum went from %v to %v", l0, l1)
	}
	if e1 > e0 {
		t.Errorf("collisions made energy: %v J to %v J", e0, e1)
	}
}

// A free body that tumbles keeps its angular momentum while its velocity
// changes.
func TestTumbling(t *testing.T) {
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	e := sc.body(1, vec3{}, ident(), box(vec3{.1, .5, 1}), func(b *physics.RigidBody) {
		b.AngularDamping, b.AngularVelocity = 0, vec3{.01, 5, .01}
	})
	i := vec3{.25 + 1, .01 + 1, .01 + .25}.Mul(1. / 3)
	momentum := func() vec3 {
		q, w := sc.xf(e).Rotation, sc.rigid(e).AngularVelocity
		l := q.Inverse().Rotate(w)
		return q.Rotate(vec3{l[0] * i[0], l[1] * i[1], l[2] * i[2]})
	}
	l0 := momentum()
	turned := false
	for range 1200 {
		sc.tick(1)
		turned = turned || sc.xf(e).Rotation.Rotate(vec3{0, 1, 0})[1] < -.5
	}
	if d := momentum().Sub(l0).Len(); d > .01*l0.Len() {
		t.Errorf("angular momentum went from %v to %v", l0, momentum())
	}
	if !turned {
		t.Error("a box spinning about its middle axis never flipped")
	}
}

func TestLockedRotation(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	upright := sc.body(1, vec3{0, 1, 0}, ident(), capsule(.3, 1), func(b *physics.RigidBody) {
		b.LockRotation = physics.LockX | physics.LockZ
		b.AngularVelocity = vec3{3, 2, 3}
	})
	if err := sc.sp.ApplyImpulse(id(1), vec3{3, 0, 0}, vec3{0, 1.6, .2}); err != nil {
		t.Fatal(err)
	}
	sc.tick(60)
	if up := sc.xf(upright).Rotation.Rotate(vec3{0, 1, 0}); !near(up[1], 1, 1e-5) {
		t.Errorf("a capsule with X and Z locked tipped over: up is %v", up)
	}
	if x := sc.pos(upright)[0]; x < .3 {
		t.Errorf("it did not slide: %v", sc.pos(upright))
	}
	if q := sc.xf(upright).Rotation; math.Abs(float64(q.V[1])) < .1 {
		t.Errorf("it did not turn about the free axis: %v", q)
	}
}

func TestNothingTunnels(t *testing.T) {
	const speed = 200
	wall := uuid.UUID{9}
	for _, c := range []struct {
		name string
		c    physics.Collider
	}{{"ball", ball(.05)}, {"cube", cube(.05)}, {"rod", box(vec3{.02, .02, .3})}, {"capsule", capsule(.03, .2)}} {
		for _, mesh := range []bool{false, true} {
			for k := range 12 { // at different places within a tick's 3.3 m
				var extra []core.Plugin
				if mesh {
					extra = append(extra, physicsplugin.NewMeshes(map[uuid.UUID]*assets.Mesh{wall: quad(5)}))
				}
				sc := newScene(t, extra...)
				_ = sc.sp.SetGravity(vec3{})
				if mesh {
					w := physics.DefaultCollider()
					w.Shape, w.Mesh = physics.ShapeMesh, wall
					// The quad lies in XZ: stand it up across X.
					sc.solid(1, vec3{10, 0, 0}, mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1}), w)
				} else {
					sc.solid(1, vec3{10, 0, 0}, ident(), box(vec3{.005, 5, 5}))
				}
				e := sc.body(2, vec3{float32(k) * .28, .1, .2}, mgl32.QuatRotate(float32(k), vec3{1, 2, 3}.Normalize()), c.c, func(b *physics.RigidBody) {
					b.LinearVelocity = vec3{speed, float32(k), 0}
				})
				sc.tick(30)
				if x := sc.pos(e)[0]; x > 10.01 {
					t.Errorf("%s from %v m (mesh %v): ended at %v, wall at 10", c.name, 10-float32(k)*.28, mesh, sc.pos(e))
				}
			}
		}
	}
}

// Nor does what comes in at a shallow angle, close to the floor for long.
func TestNothingTunnelsAtShallowAngles(t *testing.T) {
	for _, c := range []physics.Collider{ball(.05), capsule(.05, .2)} {
		for _, speed := range []float32{200, 400, 700, 900} {
			for _, deg := range []float64{1, 2, 3, 5, 8, 12, 20} {
				sc := newScene(t)
				_ = sc.sp.SetGravity(vec3{})
				sc.solid(1, vec3{0, -.1, 0}, ident(), box(vec3{400, .1, 400}))
				s, k := math.Sincos(deg * math.Pi / 180)
				e := sc.body(2, vec3{0, 1, 0}, ident(), c, func(b *physics.RigidBody) {
					b.LinearVelocity = vec3{speed * float32(k), -speed * float32(s), 0}
				})
				for range 25 { // over the floor
					sc.tick(1)
					if p := sc.pos(e); p[1] < 0 {
						t.Errorf("radius %v at %v m/s, %v degrees: ended at %v", c.Radius, speed, deg, p)
						break
					}
				}
			}
		}
	}
}

// quad is a square of the given half size in the XZ plane, of two
// triangles.
func quad(h float32) *assets.Mesh { return grid(h, 1) }

// grid is quad split into n by n squares.
func grid(h float32, n int) *assets.Mesh {
	m := &assets.Mesh{Layout: assets.AttrPosition, VertexCount: uint32((n + 1) * (n + 1)), IndexFormat: assets.Index32}
	for i := range n + 1 {
		for j := range n + 1 {
			for _, x := range []float32{h * (2*float32(i)/float32(n) - 1), 0, h * (2*float32(j)/float32(n) - 1)} {
				m.Vertices = binary.LittleEndian.AppendUint32(m.Vertices, math.Float32bits(x))
			}
		}
	}
	at := func(i, j int) uint32 { return uint32(i*(n+1) + j) }
	for i := range n {
		for j := range n {
			for _, k := range []uint32{at(i, j), at(i, j+1), at(i+1, j), at(i+1, j), at(i, j+1), at(i+1, j+1)} {
				m.Indices = binary.LittleEndian.AppendUint32(m.Indices, k)
			}
		}
	}
	return m
}

// Sliding and rolling over the seams of a flat mesh is like doing it on
// one box.
func TestFlatMeshHasNoSeams(t *testing.T) {
	g := uuid.UUID{7}
	run := func(mesh bool) []vec3 {
		sc := newScene(t, physicsplugin.NewMeshes(map[uuid.UUID]*assets.Mesh{g: grid(10, 25)}))
		if mesh {
			c := physics.DefaultCollider()
			c.Shape, c.Mesh = physics.ShapeMesh, g
			sc.solid(1, vec3{}, ident(), c)
		} else {
			sc.solid(1, vec3{0, -.5, 0}, ident(), box(vec3{10, .5, 10}))
		}
		var es []world.Entity
		for i, c := range []physics.Collider{cube(.3), ball(.3), capsule(.2, .6), box(vec3{.7, .1, .5})} {
			y := []float32{.3, .3, .2, .1}[i]
			rot := ident()
			if i == 2 {
				rot = mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1})
			}
			es = append(es, sc.body(2+i, vec3{-7, y, -6 + 3*float32(i)}, rot, c, func(b *physics.RigidBody) {
				b.LinearVelocity, b.Friction = vec3{6, 0, .7}, .2
			}))
		}
		var out []vec3
		for range 120 {
			sc.tick(1)
			for i, e := range es {
				if y := sc.pos(e)[1]; y > []float32{.3, .3, .2, .1}[i]+.01 {
					t.Fatalf("mesh %v: body %d hopped to %v", mesh, i, y)
				}
			}
		}
		for _, e := range es {
			out = append(out, sc.pos(e))
		}
		return out
	}
	flat, seams := run(false), run(true)
	for i := range flat {
		if d := flat[i].Sub(seams[i]).Len(); d > .1 {
			t.Errorf("body %d ended at %v on a box and at %v on a mesh", i, flat[i], seams[i])
		}
	}
}

// An awake body beside a sleeping one, with bounds that meet though the
// shapes do not, must not hide the contacts of the bodies after them.
func TestSleeperNearbyHidesNoContacts(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	// id(2) < id(4) < id(1) < id(3).
	sleeper := sc.body(2, vec3{0, .5, 0}, ident(), ball(.5), nil)
	sc.tick(60)
	if !sc.rigid(sleeper).Sleeping {
		t.Fatal("the first ball is awake")
	}
	sc.body(4, vec3{.75, .5, .75}, ident(), ball(.5), func(b *physics.RigidBody) { b.CanSleep = false })
	low := sc.body(1, vec3{10, .5, 0}, ident(), cube(.5), nil)
	high := sc.body(3, vec3{10, 1.6, 0}, ident(), cube(.5), nil)
	sc.tick(120)
	if !sc.rigid(sleeper).Sleeping {
		t.Fatal("the ball beside it woke the first one")
	}
	if a, b := sc.pos(low), sc.pos(high); !near(a[1], .5, .02) || !near(b[1], 1.5, .02) {
		t.Errorf("boxes at %v and %v, want one on the other", a, b)
	}
}

func (sc *scene) lookup(n int) world.Entity {
	sc.t.Helper()
	e, ok := sc.s.Lookup(id(n))
	if !ok {
		sc.t.Fatalf("no entity %d", n)
	}
	return e
}

// A body whose friction goes to 0 while it touches, as on ice, glides on at
// its speed, and slides off a slope it was resting on.
func TestFrictionTakenAway(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	e := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.LinearVelocity = vec3{5, 0, 0} })
	sc.tick(20)
	v := sc.rigid(e).LinearVelocity[0]
	sc.rigid(e).Friction = 0
	sc.tick(60)
	if got := sc.rigid(e).LinearVelocity[0]; !near(got, v, .01) {
		t.Errorf("glides at %v m/s, was at %v", got, v)
	}

	sc = newScene(t)
	tilt := mgl32.QuatRotate(.3, vec3{0, 0, 1})
	sc.solid(9000, tilt.Rotate(vec3{0, -.5, 0}), tilt, box(vec3{50, .5, 50}))
	e = sc.body(1, tilt.Rotate(vec3{0, .5, 0}), tilt, cube(.5), nil)
	sc.tick(20)
	at := sc.pos(e)
	sc.rigid(e).Friction = 0
	sc.tick(60)
	if d := sc.pos(e).Sub(at).Len(); d < 1 { // g sin(.3) / 2 is 1.45 m
		t.Errorf("slid %v m in a second", d)
	}
}

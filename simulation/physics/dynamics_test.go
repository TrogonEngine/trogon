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
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

func kinematic(c physics.Collider) physics.Collider {
	c.Motion = physics.MotionKinematic
	return c
}

func (sc *scene) character(n int, pos vec3) world.Entity {
	sc.t.Helper()
	e := sc.entity(n, pos, ident())
	add[physics.CharacterBody](sc, e, physics.CharacterBodyComponentID)
	return e
}

func (sc *scene) char(e world.Entity) *physics.CharacterBody {
	return sc.s.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
}

// walk runs n ticks with a character walking at v, under its own gravity.
func (sc *scene) walk(e world.Entity, v vec3, n int) {
	for range n {
		b := sc.char(e)
		b.Velocity[0], b.Velocity[2] = v[0], v[2]
		b.Velocity[1] -= 9.81 * dt
		sc.tick(1)
	}
}

func TestPlatformCarries(t *testing.T) {
	sc := newScene(t)
	p := sc.solid(1, vec3{0, 1, 0}, ident(), kinematic(box(vec3{2, .25, 2})))
	es := []world.Entity{
		sc.body(2, vec3{0, 1.75, 0}, ident(), cube(.5), nil),
		sc.body(3, vec3{-1.5, 1.5, -1.5}, ident(), cube(.25), nil),
	}
	sc.tick(90)
	if !sc.rigid(es[0]).Sleeping || !sc.rigid(es[1]).Sleeping {
		t.Fatal("boxes on a still platform do not sleep")
	}
	was := []vec3{sc.pos(es[0]), sc.pos(es[1])}
	var moved vec3
	carry := func(v vec3, n int) {
		for k := range n {
			// Gently enough for friction and gravity at both ends.
			step := v.Mul(dt * min(1, float32(k+1)/30, float32(n-k)/30))
			sc.xf(p).Position = sc.xf(p).Position.Add(step)
			moved = moved.Add(step)
			sc.tick(1)
		}
	}
	check := func(what string, slip float32) {
		t.Helper()
		for i, e := range es {
			if d := sc.pos(e).Sub(was[i]).Sub(moved).Len(); d > slip {
				t.Errorf("%s: box %d is %v m from its place on the platform", what, i, d)
			}
		}
	}
	carry(vec3{1.5, 0, .5}, 120)
	check("sideways", .03)
	carry(vec3{0, 2, 0}, 60)
	check("up", .04)
	carry(vec3{0, -2, 0}, 60)
	check("down", .05)
	// Turning carries round.
	sc.tick(90)
	for range 180 {
		x := sc.xf(p)
		x.Rotation = mgl32.QuatRotate(math.Pi/360, vec3{0, 1, 0}).Mul(x.Rotation)
		sc.tick(1)
	}
	arm := sc.pos(es[1]).Sub(sc.pos(p))
	if !near(arm[0], -1.5, .1) || !near(arm[2], 1.5, .1) {
		t.Errorf("after a quarter turn the corner box is at %v of the platform, want -1.5, 1.5", arm)
	}
	sc.tick(90)
	// A teleport leaves them behind, at rest, to fall.
	sc.xf(p).Position = vec3{100, 0, 0}
	sc.tick(1)
	for i, e := range es {
		if v := sc.rigid(e).LinearVelocity; sc.rigid(e).Sleeping || v.Len() > .5 {
			t.Errorf("box %d after its platform jumped away: %+v", i, sc.rigid(e))
		}
	}
}

func TestPusherPushes(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	door := sc.solid(1, vec3{-2, .5, 0}, ident(), kinematic(box(vec3{.1, .5, 1})))
	b := sc.body(2, vec3{0, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = 300 })
	sc.tick(60)
	for range 60 {
		sc.xf(door).Position[0] += 4 * dt
		sc.tick(1)
	}
	if x, face := sc.pos(b)[0], sc.pos(door)[0]+.1; x-.5 < face-.02 || !near(x-.5, face, .1) {
		t.Errorf("the box's face is at %v, the door's at %v", x-.5, face)
	}
	// A mesh door, turning: it keeps the box on its side.
	// (mesh colliders move as a run of triangles.)
	g := uuid.UUID{5}
	sc = newScene(t, meshes(g, grid(1, 2)))
	sc.floor()
	c := kinematic(physics.DefaultCollider())
	c.Shape, c.Mesh = physics.ShapeMesh, g
	wall := sc.solid(1, vec3{-1, 1, 0}, mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1}), c)
	b = sc.body(2, vec3{0, .25, 0}, ident(), cube(.25), nil)
	for range 60 {
		sc.xf(wall).Position[0] += 3 * dt
		sc.tick(1)
	}
	if x, face := sc.pos(b)[0], sc.pos(wall)[0]; x-.25 < face-.02 {
		t.Errorf("the box's face is at %v, the mesh's at %v", x-.25, face)
	}
}

func TestCharacterAndBodies(t *testing.T) {
	t.Run("pushes a crate at walking speed", func(t *testing.T) {
		sc := newScene(t)
		sc.floor()
		c := sc.character(1, vec3{})
		b := sc.body(2, vec3{1.5, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = 20 })
		sc.walk(c, vec3{2, 0, 0}, 180)
		if x := sc.pos(c)[0]; x < 4 || x > 6.01 {
			t.Errorf("the character walked %v m in 3 s, want nearly 6", x)
		}
		if gap := sc.pos(b)[0] - .5 - .3 - sc.pos(c)[0]; gap < 0 || gap > .1 {
			t.Errorf("the crate is %v m ahead of the character", gap)
		}
		if y := sc.pos(c)[1]; y > .02 || sc.rigid(b).LinearVelocity.Len() > 2.2 {
			t.Errorf("feet at %v, crate at %v m/s", y, sc.rigid(b).LinearVelocity)
		}
		if up := sc.xf(b).Rotation.Rotate(vec3{0, 1, 0}); up[1] < .999 {
			t.Errorf("the crate tipped: up is %v", up)
		}
	})
	t.Run("is stopped by a heavy one", func(t *testing.T) {
		sc := newScene(t)
		sc.floor()
		c := sc.character(1, vec3{})
		b := sc.body(2, vec3{1.5, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = 2000 })
		sc.walk(c, vec3{2, 0, 0}, 180)
		if x, at := sc.pos(c)[0], sc.pos(b)[0]; !near(at, 1.5, .02) || !near(x, at-.8, .02) {
			t.Errorf("character at %v, crate at %v", x, at)
		}
	})
	t.Run("holds its ground against a throw", func(t *testing.T) {
		sc := newScene(t)
		sc.floor()
		c := sc.character(1, vec3{})
		b := sc.body(2, vec3{6, 1, 0}, ident(), ball(.3), func(b *physics.RigidBody) {
			b.Mass, b.LinearVelocity = 100, vec3{-60, 0, 0}
		})
		for range 60 {
			sc.walk(c, vec3{}, 1)
			if p := sc.pos(c); p.Len() > .05 || sc.char(c).Velocity.Len() > .2 {
				t.Fatalf("the character was thrown to %v at %v", p, sc.char(c).Velocity)
			}
			if x := sc.pos(b)[0]; x < .5 {
				t.Fatalf("the ball went into the character: %v", sc.pos(b))
			}
		}
	})
	t.Run("stands on one, and rides it up", func(t *testing.T) {
		sc := newScene(t)
		lift := sc.solid(1, vec3{0, -.25, 0}, ident(), kinematic(box(vec3{3, .25, 3})))
		b := sc.body(2, vec3{0, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = 20 })
		c := sc.character(3, vec3{0, 1.01, 0})
		sc.walk(c, vec3{}, 60)
		if y := sc.pos(c)[1]; !near(y, 1, .01) || !sc.char(c).OnFloor {
			t.Errorf("standing on a crate: feet at %v, on floor %v", y, sc.char(c).OnFloor)
		}
		for range 120 {
			sc.xf(lift).Position[1] += dt
			sc.walk(c, vec3{}, 1)
		}
		if y, top := sc.pos(c)[1], sc.pos(b)[1]+.5; !near(top, 3, .03) || !near(y, top, .03) {
			t.Errorf("after a lift of 2 m: crate's top at %v, feet at %v", top, y)
		}
	})
	t.Run("walks from under one", func(t *testing.T) {
		sc := newScene(t)
		sc.floor()
		c := sc.character(1, vec3{})
		b := sc.body(2, vec3{0, 2.3, 0}, ident(), cube(.4), func(b *physics.RigidBody) { b.LockRotation = 7 })
		sc.walk(c, vec3{}, 90)
		if y := sc.pos(b)[1]; !near(y, 2.2, .03) || !sc.rigid(b).Sleeping || sc.pos(c).Len() > .02 {
			t.Fatalf("crate at %v on a head at 1.8, asleep %v; feet at %v", y, sc.rigid(b).Sleeping, sc.pos(c))
		}
		sc.walk(c, vec3{3, 0, 0}, 90)
		if y := sc.pos(b)[1]; !near(y, .4, .02) {
			t.Errorf("the crate stayed up at %v", y)
		}
	})
	t.Run("ignores bodies off its mask, and they it", func(t *testing.T) {
		sc := newScene(t)
		sc.floor()
		c := sc.character(1, vec3{})
		sc.char(c).Mask = 1
		ghost := cube(.5)
		ghost.Layer, ghost.Mask = 2, 1
		sc.s.Get(c, physics.CharacterBodyComponentID).(*physics.CharacterBody).Layer = 4
		b := sc.body(2, vec3{1.5, .5, 0}, ident(), ghost, nil)
		sc.walk(c, vec3{2, 0, 0}, 60)
		if x := sc.pos(c)[0]; !near(x, 2, .02) || !near(sc.pos(b)[0], 1.5, .001) {
			t.Errorf("character at %v, body at %v", x, sc.pos(b))
		}
	})
}

// pile is a busy scene: bodies of every shape tumbling on a floor, a ramp
// and a mesh, with a moving platform and a walking character. order is the
// order in which the entities are made.
func pile(t testing.TB, n int, order func(i int) int) (*scene, func(k int)) {
	g := uuid.UUID{3}
	sc := newScene(t, meshes(g, grid(8, 8)))
	var made []func()
	made = append(made,
		func() { sc.solid(9001, vec3{0, -1, 0}, ident(), box(vec3{30, .5, 30})) },
		func() {
			c := physics.DefaultCollider()
			c.Shape, c.Mesh = physics.ShapeMesh, g
			sc.solid(9002, vec3{}, ident(), c)
		},
		func() {
			sc.solid(9003, vec3{4, 0, 0}, mgl32.QuatRotate(.5, vec3{0, 0, 1}), box(vec3{3, .2, 3}))
		},
		func() { sc.solid(9004, vec3{-3, .3, 0}, ident(), kinematic(box(vec3{1, .2, 1}))) },
		func() { sc.character(9005, vec3{0, 0, 5}) },
	)
	for i := range n {
		made = append(made, func() {
			c := []physics.Collider{cube(.3), ball(.3), capsule(.2, .5), box(vec3{.5, .15, .3})}[i%4]
			pos := vec3{float32(i%5) - 2, 1 + .7*float32(i/5), .9*float32(i%3) - .9}
			sc.body(1+i, pos, mgl32.QuatRotate(float32(i), vec3{1, 1, 0}.Normalize()), c, func(b *physics.RigidBody) {
				b.Mass, b.Restitution = 1+float32(i%3), .3*float32(i%2)
			})
		})
	}
	for i := range made {
		made[order(i)]()
	}
	return sc, func(k int) {
		for range k {
			// By ID: a restored checkpoint has other handles.
			lift, _ := sc.s.Lookup(id(9004))
			walker, _ := sc.s.Lookup(id(9005))
			a := float64(sc.app.Clock().Tick()) / 40
			sc.xf(lift).Position = vec3{-3, .3 + .3*float32(math.Sin(a)), float32(math.Sin(a / 2))}
			sc.walk(walker, vec3{0, 0, 3 * float32(math.Cos(a/3))}, 1)
		}
	}
}

// A heap of everything, tipped into a pit with a mesh floor, comes to rest
// inside it.
func TestHeapSettles(t *testing.T) {
	g := uuid.UUID{3}
	for seed := range uint64(2) {
		sc := newScene(t, meshes(g, grid(2, 6)))
		c := physics.DefaultCollider()
		c.Shape, c.Mesh = physics.ShapeMesh, g
		sc.solid(9001, vec3{}, ident(), c)
		for i := range 4 {
			q := mgl32.QuatRotate(float32(i)*math.Pi/2, vec3{0, 1, 0})
			sc.solid(9002+i, q.Rotate(vec3{2.1, 5, 0}), q, box(vec3{.1, 5, 2.2}))
		}
		r := rand.New(rand.NewPCG(seed, 1))
		const n = 60
		for i := range n {
			c := []physics.Collider{cube(.3), ball(.3), capsule(.2, .5), box(vec3{.5, .1, .3})}[i%4]
			pos := vec3{r.Float32()*3 - 1.5, 1 + float32(i)*.15, r.Float32()*3 - 1.5}
			rot := mgl32.QuatRotate(r.Float32()*6, vec3{r.Float32(), 1, r.Float32()}.Normalize())
			sc.body(1+i, pos, rot, c, func(b *physics.RigidBody) { b.Mass = 1 + 9*r.Float32() })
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
				if p := sc.pos(e); p[1] < .08 || p[1] > 12 || max(p[0], -p[0], p[2], -p[2]) > 1.92 {
					t.Fatalf("seed %d: body %d left the pit: %v", seed, i, p)
				}
			}
		}
		if awake > 0 {
			t.Errorf("seed %d: %d bodies still awake after 25 s", seed, awake)
		}
	}
}

func inOrder(i int) int { return i }

func TestReplayIsBitEqual(t *testing.T) {
	const n, ticks = 40, 240
	run := func(order func(int) int) (hashes []uint64, end []world.Transform) {
		sc, step := pile(t, n, order)
		for range ticks {
			step(1)
			hashes = append(hashes, sc.w.StateHash())
		}
		for i := range n {
			e, _ := sc.s.Lookup(id(1 + i))
			end = append(end, *sc.xf(e))
		}
		return hashes, end
	}
	h0, e0 := run(inOrder)
	shuffled := rand.New(rand.NewPCG(5, 6)).Perm(n + 5)
	for name, order := range map[string]func(int) int{
		"again":    inOrder,
		"reversed": func(i int) int { return n + 4 - i },
		"shuffled": func(i int) int { return shuffled[i] },
	} {
		h, e := run(order)
		for i := range h {
			if h[i] != h0[i] {
				t.Errorf("%s: state hash differs from tick %d", name, i+1)
				break
			}
		}
		if !slices.Equal(e, e0) {
			t.Errorf("%s: transforms differ", name)
		}
	}
}

func TestCheckpointReplays(t *testing.T) {
	sc, step := pile(t, 30, inOrder)
	// Take it in full motion, then with an impulse waiting.
	for _, at := range []int{40, 100} {
		step(at)
		if err := sc.sp.ApplyImpulse(id(3), vec3{0, 4, 1}, vec3{}); err != nil {
			t.Fatal(err)
		}
		// The store's part of the checkpoint is the world plugin's; the
		// space's contacts, timers and queue are ours.
		saved, err := sc.w.CheckpointResources()
		if err != nil {
			t.Fatal(err)
		}
		tick, hash := sc.app.Clock().Tick(), sc.w.StateHash()
		run := func() []uint64 {
			var out []uint64
			for k := range 120 {
				if k == 30 {
					_ = sc.sp.SetGravity(vec3{0, -5, 1})
				}
				step(1)
				out = append(out, sc.w.StateHash())
			}
			return out
		}
		want := run()
		for range 2 {
			if err := sc.w.RestoreResources(saved); err != nil {
				t.Fatal(err)
			}
			sc.app.Clock().Restore(tick)
			if got := sc.w.StateHash(); got != hash {
				t.Fatalf("restored hash %x, want %x", got, hash)
			}
			if len(sc.sp.Contacts()) != 0 {
				t.Fatal("restoring made contact events")
			}
			if got := run(); !slices.Equal(got, want) {
				t.Fatal("the restored branch went another way")
			}
		}
	}
}

// A world file holds the components only: what slept in it still sleeps.
func TestSavedPileStaysAsleep(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	for i := range 4 {
		sc.body(1+i, vec3{0, .5 + float32(i), 0}, ident(), cube(.5), nil)
	}
	sc.tick(200)
	data := world.AppendWorld(nil, sc.s, core.SnapshotPersist)
	again := newScene(t)
	if err := world.LoadWorld(again.s, data, core.SnapshotPersist); err != nil {
		t.Fatal(err)
	}
	again.tick(60)
	for i := range 4 {
		a, _ := sc.s.Lookup(id(1 + i))
		b, _ := again.s.Lookup(id(1 + i))
		if !again.rigid(b).Sleeping || *again.xf(b) != *sc.xf(a) {
			t.Errorf("box %d: %+v at %v, was at %v", i, again.rigid(b), again.pos(b), sc.pos(a))
		}
	}
	// Knocking the top one wakes them all, with no contacts to go by.
	b, _ := again.s.Lookup(id(4))
	again.rigid(b).LinearVelocity = vec3{1, 0, 0}
	again.tick(1)
	for i := range 4 {
		e, _ := again.s.Lookup(id(1 + i))
		if again.rigid(e).Sleeping {
			t.Errorf("box %d slept through it", i)
		}
	}
}

func TestStepAllocatesNothing(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	for i := range 60 {
		sc.body(1+i, vec3{float32(i%6) * 1.1, .5 + float32(i/6), 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.CanSleep = i%6 != 0 })
	}
	sc.tick(240)
	if e, _ := sc.s.Lookup(id(2)); !sc.rigid(e).Sleeping {
		t.Fatal("the piles did not settle")
	}
	if e, _ := sc.s.Lookup(id(1)); sc.rigid(e).Sleeping {
		t.Fatal("a pile that may not sleep sleeps")
	}
	if n := testing.AllocsPerRun(100, func() { sc.tick(1) }); n != 0 {
		t.Errorf("a settled step allocates %v times", n)
	}
	busy, step := pile(t, 40, inOrder)
	step(300)
	if n := testing.AllocsPerRun(100, func() { step(1) }); n != 0 {
		t.Errorf("a busy step allocates %v times", n)
	}
	_ = busy
}

// Statics that stand still keep the tree; one that moves, goes or comes
// rebuilds it once.
func TestStillStaticsKeepTheTree(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	var walls []world.Entity
	for i := range 20 {
		walls = append(walls, sc.solid(100+i, vec3{float32(i) * 2, 1, 5}, ident(), cube(.5)))
	}
	sc.body(1, vec3{0, 3, 0}, ident(), cube(.5), nil)
	sc.tick(2)
	n := physicsplugin.Rebuilt(sc.sp)
	check := func(want uint64) {
		t.Helper()
		sc.tick(1)
		if got := physicsplugin.Rebuilt(sc.sp) - n; got != want {
			t.Fatalf("%d rebuilds, want %d", got, want)
		}
		sc.tick(5)
		if got := physicsplugin.Rebuilt(sc.sp) - n; got != want {
			t.Fatalf("%d rebuilds while still, want %d", got, want)
		}
	}
	check(0)
	sc.xf(walls[3]).Position[1] = 2
	check(1)
	if err := sc.s.Destroy(walls[5]); err != nil {
		t.Fatal(err)
	}
	sc.solid(200, vec3{-3, 1, 5}, ident(), cube(.5))
	check(2)
	sc.s.Get(walls[7], physics.ColliderComponentID).(*physics.Collider).HalfExtents[0] = 1
	check(3)
}

func TestRefused(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	mesh := physics.DefaultCollider()
	mesh.Shape, mesh.Mesh = physics.ShapeMesh, uuid.UUID{4}
	trigger := cube(.5)
	trigger.Trigger = true
	for _, c := range []struct {
		name string
		c    physics.Collider
		set  func(*physics.RigidBody)
		want string
	}{
		{"mesh", mesh, nil, "mesh collider"},
		{"trigger", trigger, nil, "trigger"},
		{"flat box", box(vec3{1, 0, 1}), nil, "no volume"},
		{"point", ball(0), nil, "no volume"},
		{"size NaN", ball(nan), nil, "not finite"},
		{"mass 0", cube(.5), func(b *physics.RigidBody) { b.Mass = 0 }, "mass"},
		{"mass NaN", cube(.5), func(b *physics.RigidBody) { b.Mass = nan }, "mass"},
		{"mass huge", cube(1e15), func(b *physics.RigidBody) { b.Mass = 1e30 }, "does not suit"},
		{"friction", cube(.5), func(b *physics.RigidBody) { b.Friction = -1 }, "friction"},
		{"restitution", cube(.5), func(b *physics.RigidBody) { b.Restitution = 1.5 }, "restitution"},
		{"damping", cube(.5), func(b *physics.RigidBody) { b.AngularDamping = inf }, "damping"},
		{"gravity scale", cube(.5), func(b *physics.RigidBody) { b.GravityScale = nan }, "gravity_scale"},
	} {
		sc := newScene(t)
		e := sc.body(1, vec3{0, 5, 0}, ident(), c.c, c.set)
		sc.body(2, vec3{50, 5, 0}, ident(), cube(.5), nil)
		sc.tick(2)
		got := sc.sp.Refused()
		if len(got) != 1 || got[0].Body != id(1) || !strings.Contains(got[0].Reason, c.want) {
			t.Errorf("%s: refused %v, want %q", c.name, got, c.want)
		}
		if p := sc.pos(e); p != (vec3{0, 5, 0}) {
			t.Errorf("%s: moved to %v", c.name, p)
		}
	}
	// Its collider still blocks; mended, it falls.
	sc := newScene(t)
	e := sc.body(1, vec3{0, 5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = -1 })
	lone := sc.entity(2, vec3{}, ident())
	add[physics.RigidBody](sc, lone, physics.RigidBodyComponentID)
	both := sc.body(3, vec3{9, 0, 0}, ident(), cube(.5), nil)
	add[physics.CharacterBody](sc, both, physics.CharacterBodyComponentID)
	sc.tick(1)
	var names []string
	for _, r := range sc.sp.Refused() {
		names = append(names, r.Reason)
	}
	if all := strings.Join(names, "; "); len(names) != 3 || !strings.Contains(all, "no physics.collider") || !strings.Contains(all, "character") {
		t.Errorf("refused: %v", names)
	}
	if h, ok := sc.sp.RayCast(vec3{0, 9, 0}, vec3{0, -1, 0}, 9, physics.AllLayers); !ok || h.Entity != id(1) {
		t.Errorf("a refused body does not block: %v %v", h, ok)
	}
	sc.rigid(e).Mass = 1
	sc.tick(30)
	if len(sc.sp.Refused()) != 2 || sc.pos(e)[1] > 4 {
		t.Errorf("mended: refused %v, at %v", sc.sp.Refused(), sc.pos(e))
	}
}

// Input that is not finite, from anywhere, never spreads.
func TestBadInput(t *testing.T) {
	nan := float32(math.NaN())
	sc := newScene(t)
	sc.floor()
	a := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.LinearVelocity = vec3{nan, 0, 0} })
	b := sc.body(2, vec3{0, 1.5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.AngularVelocity = vec3{0, float32(math.Inf(1)), 0} })
	c := sc.body(3, vec3{.3, 2.6, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.LinearVelocity = vec3{0, -1e30, 0} })
	for _, err := range []error{
		sc.sp.SetGravity(vec3{0, nan, 0}),
		sc.sp.ApplyImpulse(id(1), vec3{nan, 0, 0}, vec3{}),
		sc.sp.ApplyImpulse(id(1), vec3{}, vec3{0, 0, float32(math.Inf(-1))}),
	} {
		if core.CodeOf(err) != core.CodeInvalid {
			t.Errorf("accepted: %v", err)
		}
	}
	if err := sc.sp.ApplyImpulse(id(77), vec3{1, 0, 0}, vec3{}); err != nil { // nobody
		t.Error(err)
	}
	if g := sc.sp.Gravity(); g != physics.DefaultGravity() {
		t.Errorf("gravity is %v", g)
	}
	sc.tick(120)
	for _, e := range []world.Entity{a, b, c} {
		p, r := sc.pos(e), sc.rigid(e)
		for _, x := range []float32{p[0], p[1], p[2], r.LinearVelocity.Len(), r.AngularVelocity.Len()} {
			if math.IsNaN(float64(x)) || math.Abs(float64(x)) > 1e4 {
				t.Fatalf("%v %+v", p, r)
			}
		}
		if p[1] < .4 {
			t.Errorf("through the floor: %v", p)
		}
	}
}

func TestParentedBody(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	parent := sc.entity(1, vec3{3, 0, 2}, mgl32.QuatRotate(.8, vec3{0, 1, 0}))
	sc.xf(parent).Scale = vec3{2, 1, .5}
	child := func(n int, of world.Entity, pos vec3, c physics.Collider) world.Entity {
		e := sc.body(n, pos, ident(), c, nil)
		add[world.Parent](sc, e, world.ParentComponentID).Entity = sc.s.ID(of)
		return e
	}
	global := func(e world.Entity) vec3 {
		return sc.s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
	}
	// World size .5 each way, 3 m up.
	b := child(2, parent, vec3{0, 3, 0}, box(vec3{.25, .5, 1}))
	sc.tick(1)
	sc.rigid(b).LinearVelocity = vec3{2, 0, 0}
	sc.tick(30)
	if p := global(b); !near(p[0], 4, .02) || !near(p[2], 2, .002) || !near(p[1], 3-9.81/8, .02) {
		t.Errorf("after half a second in the air at 2 m/s: %v", p)
	}
	sc.tick(240)
	if p := global(b); !near(p[1], .5, .01) || !sc.rigid(b).Sleeping {
		t.Errorf("not at rest on the floor: %v %+v", p, sc.rigid(b))
	}
	// It rides its parent, and wakes for it.
	at := global(b)
	sc.xf(parent).Position[2]++
	sc.tick(1)
	if p := global(b); !near(p[2], at[2]+1, .01) || sc.rigid(b).Sleeping {
		t.Errorf("parent moved by 1: from %v to %v, asleep %v", at, p, sc.rigid(b).Sleeping)
	}
	// Under another body it falls for itself, not twice.
	top := sc.body(3, vec3{-5, 20, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.AngularVelocity = vec3{0, 2, 1} })
	under := child(4, top, vec3{3, 1, 0}, cube(.5))
	deep := child(5, under, vec3{3, 1, 0}, cube(.5))
	sc.tick(60)
	for i, e := range []world.Entity{top, under, deep} {
		if p, want := global(e), float32(20+i)-9.81/2; !near(p[1], want, .1) || !near(p[0], -5+3*float32(i), .01) {
			t.Errorf("body %d of a chain is at %v after a second", i, p)
		}
	}
	// A singular parent, or a missing one, freezes it.
	flat := sc.entity(6, vec3{0, 10, 20}, ident())
	frozen := child(7, flat, vec3{0, 1, 0}, cube(.5))
	lost := sc.body(8, vec3{0, 10, 30}, ident(), cube(.5), nil)
	add[world.Parent](sc, lost, world.ParentComponentID).Entity = id(999)
	sc.tick(1)
	sc.xf(flat).Scale = vec3{1, 1, 0}
	p0, p1 := sc.pos(frozen), sc.pos(lost)
	sc.tick(30)
	if sc.pos(frozen) != p0 || sc.pos(lost) != p1 {
		t.Errorf("frozen ones moved: %v to %v, %v to %v", p0, sc.pos(frozen), p1, sc.pos(lost))
	}
}

func TestContactEvents(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	e := sc.body(1, vec3{0, 1, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = 2 })
	var phases []physics.TriggerPhase
	var hit physics.ContactEvent
	for range 120 {
		sc.tick(1)
		for _, c := range sc.sp.Contacts() {
			if c.Body != id(1) || c.Other != id(9000) {
				t.Fatalf("event %+v", c)
			}
			if c.Phase == physics.TriggerEnter {
				hit = c
			}
			phases = append(phases, c.Phase)
			if c.Phase == physics.TriggerStay && len(phases) == 40 && !near(c.Impulse, 2*9.81*dt, .02) {
				t.Errorf("a resting 2 kg box presses with %v N·s a tick, want its weight, %v", c.Impulse, 2*9.81*dt)
			}
		}
	}
	// The impact of a fall of half a metre.
	if v := float32(math.Sqrt(2 * 9.81 * .5)); !near(hit.Impulse, 2*v, .6) || hit.Normal[1] < .999 || !near(hit.Point[1], 0, .02) {
		t.Errorf("impact %+v, want %v N·s upwards", hit, 2*v)
	}
	if !sc.rigid(e).Sleeping || slices.Contains(phases, physics.TriggerExit) || len(phases) > 80 {
		t.Errorf("asleep %v; phases %v", sc.rigid(e).Sleeping, phases)
	}
	// Asleep it reports nothing; leaving the floor, it does.
	sc.tick(1)
	if c := sc.sp.Contacts(); len(c) != 0 {
		t.Errorf("a sleeping body reports %v", c)
	}
	if err := sc.sp.ApplyImpulse(id(1), vec3{0, 10, 0}, sc.pos(e)); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	if v := sc.rigid(e).LinearVelocity[1]; !near(v, 5-9.81*dt, 1e-3) {
		t.Errorf("10 N·s on 2 kg gave %v m/s", v)
	}
	sc.tick(2)
	if c := sc.sp.Contacts(); len(c) != 0 {
		t.Errorf("in the air: %v", c)
	}
	// Two bodies: the lower ID is Body. Destroying one ends the contact.
	sc = newScene(t)
	sc.floor()
	a, b := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil), sc.body(2, vec3{0, 1.5, 0}, ident(), cube(.5), nil)
	lo, hi := id(1), id(2)
	if slices.Compare(lo[:], hi[:]) > 0 {
		lo, hi = hi, lo
	}
	sc.tick(120)
	if !sc.rigid(a).Sleeping || !sc.rigid(b).Sleeping {
		t.Fatal("awake")
	}
	if err := sc.s.Destroy(b); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	if c := sc.sp.Contacts(); !slices.Contains(c, physics.ContactEvent{Body: lo, Other: hi, Phase: physics.TriggerExit}) {
		t.Errorf("after one of a pair was destroyed: %v", c)
	}
	// And the last body's.
	if err := sc.s.Destroy(a); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	if c := sc.sp.Contacts(); len(c) != 1 || c[0].Phase != physics.TriggerExit || c[0].Other != id(9000) {
		t.Errorf("after the last body was destroyed: %v", c)
	}
	sc.tick(1)
	if c := sc.sp.Contacts(); len(c) != 0 {
		t.Errorf("events of nobody: %v", c)
	}
}

func TestQueriesAndTriggersSeeBodies(t *testing.T) {
	sc := newScene(t)
	zone := box(vec3{1, 1, 1})
	zone.Trigger = true
	sc.solid(1, vec3{0, 0, 0}, ident(), zone)
	e := sc.body(2, vec3{0, 5, 0}, ident(), ball(.5), nil)
	var phases []physics.TriggerPhase
	for range 90 {
		sc.tick(1)
		p := sc.pos(e)
		h, ok := sc.sp.RayCast(p.Add(vec3{3, 0, 0}), vec3{-1, 0, 0}, 5, physics.AllLayers)
		if !ok || h.Entity != id(2) || !near(h.Distance, 2.5, 1e-3) {
			t.Fatalf("a ray at a falling ball at %v: %v %v", p, h, ok)
		}
		if got := sc.sp.OverlapSphere(p, .1, physics.Filter{Mask: physics.AllLayers}, nil); !slices.Equal(got, []uuid.UUID{id(2)}) {
			t.Fatalf("overlap at %v: %v", p, got)
		}
		for _, ev := range sc.sp.Events() {
			if len(phases) == 0 || phases[len(phases)-1] != ev.Phase {
				phases = append(phases, ev.Phase)
			}
		}
	}
	if want := []physics.TriggerPhase{physics.TriggerEnter, physics.TriggerStay, physics.TriggerExit}; !slices.Equal(phases, want) {
		t.Errorf("falling through a trigger: %v", phases)
	}
}

func TestSettledPileLeavesStoreClean(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	e := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.LockRotation = 7 })
	sc.tick(90)
	if !sc.rigid(e).Sleeping {
		t.Fatal("body still active")
	}
	start := sc.s.Changes()
	sc.tick(12)
	if sc.s.Changes() != start {
		t.Fatal("sleeping body invalidated unchanged scene")
	}
	// Invalid and locked inputs must still be corrected when no body wakes.
	sc.rigid(e).AngularVelocity[0] = 5
	sc.rigid(e).LinearVelocity[1] = float32(math.NaN())
	sc.tick(1)
	b := sc.rigid(e)
	if b.AngularVelocity != (vec3{}) || b.LinearVelocity != (vec3{}) || sc.s.Changes() == start {
		t.Fatal("missed velocity correction", b)
	}
	sc.sp.Wake(id(1))
	sc.tick(1)
	if sc.rigid(e).Sleeping {
		t.Fatal("missed wake")
	}
}

func TestWaking(t *testing.T) {
	settle := func() (*scene, world.Entity) {
		sc := newScene(t)
		sc.floor()
		e := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil)
		sc.tick(60)
		if !sc.rigid(e).Sleeping {
			t.Fatal("did not settle")
		}
		return sc, e
	}
	for name, stir := range map[string]func(sc *scene, e world.Entity){
		"wake":     func(sc *scene, _ world.Entity) { sc.sp.Wake(id(1)) },
		"velocity": func(sc *scene, e world.Entity) { sc.rigid(e).LinearVelocity[0] = .01 },
		"impulse":  func(sc *scene, _ world.Entity) { _ = sc.sp.ApplyImpulse(id(1), vec3{0, .01, 0}, vec3{}) },
		"gravity":  func(sc *scene, _ world.Entity) { _ = sc.sp.SetGravity(vec3{1, 0, 0}) },
		"moved":    func(sc *scene, e world.Entity) { sc.xf(e).Position[0]++ },
		"mass":     func(sc *scene, e world.Entity) { sc.rigid(e).Mass = 3 },
		"size": func(sc *scene, e world.Entity) {
			sc.s.Get(e, physics.ColliderComponentID).(*physics.Collider).Radius = 2
		},
		"cannot sleep":  func(sc *scene, e world.Entity) { sc.rigid(e).CanSleep = false },
		"cleared":       func(sc *scene, e world.Entity) { sc.rigid(e).Sleeping = false },
		"new static":    func(sc *scene, _ world.Entity) { sc.solid(5, vec3{.9, .5, 0}, ident(), cube(.4)) },
		"new kinematic": func(sc *scene, _ world.Entity) { sc.solid(5, vec3{.9, .5, 0}, ident(), kinematic(cube(.4))) },
		"a ball": func(sc *scene, _ world.Entity) {
			sc.body(5, vec3{0, 1.6, 0}, ident(), ball(.6), func(b *physics.RigidBody) { b.LinearVelocity = vec3{0, -5, 0} })
		},
	} {
		sc, e := settle()
		stir(sc, e)
		sc.tick(1)
		if name == "size" { // a box has no radius: nothing changed
			if !sc.rigid(e).Sleeping {
				t.Errorf("woken by a change that changes nothing")
			}
			continue
		}
		if sc.rigid(e).Sleeping {
			t.Errorf("%s did not wake it", name)
		}
	}
	// What is far away does not.
	sc, e := settle()
	k := sc.solid(5, vec3{5, .5, 0}, ident(), kinematic(cube(.4)))
	sc.character(6, vec3{0, 0, 5})
	sc.body(7, vec3{0, 9, 5}, ident(), ball(.5), nil)
	sc.solid(8, vec3{0, 0, 9}, ident(), cube(1))
	for range 60 {
		sc.xf(k).Position[0] += .01
		sc.tick(1)
		if !sc.rigid(e).Sleeping {
			t.Fatal("woken from far away")
		}
	}
}

func TestLoadingHoldsBodies(t *testing.T) {
	g := uuid.UUID{8}
	m := meshes(g, quad(5))
	m.Hold(true)
	sc := newScene(t, m)
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, g
	sc.solid(1, vec3{}, ident(), c)
	e := sc.body(2, vec3{0, 1, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.LinearVelocity = vec3{1, 0, 0} })
	_ = sc.sp.ApplyImpulse(id(2), vec3{1, 0, 0}, vec3{0, 1, 0})
	sc.tick(20)
	if p, v := sc.pos(e), sc.rigid(e).LinearVelocity; sc.sp.Loading() != 1 || p != (vec3{0, 1, 0}) || v != (vec3{1, 0, 0}) {
		t.Fatalf("loading %d: at %v, velocity %v", sc.sp.Loading(), p, v)
	}
	m.Hold(false)
	sc.tick(1)
	if v := sc.rigid(e).LinearVelocity; !near(v[0], 2, 1e-3) {
		t.Errorf("the impulse was lost: %v", v)
	}
	sc.tick(60)
	if y := sc.pos(e)[1]; !near(y, .5, .01) {
		t.Errorf("at %v on a floor that loaded late", y)
	}
}

// A step that waits for a mesh has no contact events and no breaks: those
// of the step before it do not come again.
func TestLoadingRepeatsNoEvents(t *testing.T) {
	g := uuid.UUID{8}
	m := meshes(g, quad(5))
	m.Hold(true)
	sc := newScene(t, m)
	sc.floor()
	// It lands as the joint breaks.
	sc.body(2, vec3{0, .5, 0}, ident(), cube(.5), nil)
	e := sc.body(3, vec3{5, 5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Mass = 100 })
	sc.join(e, nobody, func(j *physics.Joint) { j.Kind, j.BreakForce = physics.JointBall, 1 })
	sc.tick(1)
	if c, b := sc.sp.Contacts(), sc.sp.Breaks(); len(c) != 1 || c[0].Phase != physics.TriggerEnter || len(b) != 1 {
		t.Fatalf("contacts %v, breaks %v", c, b)
	}
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, g
	sc.solid(7, vec3{500, 0, 0}, ident(), c)
	for range 3 {
		sc.tick(1)
		if c, b := sc.sp.Contacts(), sc.sp.Breaks(); sc.sp.Loading() != 1 || len(c) != 0 || len(b) != 0 {
			t.Fatalf("loading %d: contacts %v, breaks %v", sc.sp.Loading(), c, b)
		}
	}
	m.Hold(false)
	sc.tick(1)
	if c := sc.sp.Contacts(); len(c) != 1 || c[0].Phase != physics.TriggerStay {
		t.Errorf("loaded, the contacts are %v", c)
	}
}

// BenchmarkBodies is a tick of 500 bodies: a heap kept awake, the same one
// while it falls, and stacks asleep.
func BenchmarkBodies(b *testing.B) {
	build := func(b *testing.B, sleep bool) *scene {
		sc := newScene(b)
		sc.floor()
		for i := range 500 {
			c := []physics.Collider{cube(.4), ball(.4), capsule(.25, .5), box(vec3{.5, .25, .4})}[i%4]
			pos := vec3{float32(i%10) * 1.1, .6 + 1.1*float32(i/100), float32(i/10%10) * 1.1}
			if sleep {
				c, pos[1] = cube(.5), .5+float32(i/100)
			}
			sc.body(1+i, pos, ident(), c, func(b *physics.RigidBody) { b.CanSleep = sleep })
		}
		return sc
	}
	for _, c := range []struct {
		name  string
		sleep bool
	}{{"awake", false}, {"asleep", true}} {
		b.Run(c.name, func(b *testing.B) {
			sc := build(b, c.sleep)
			sc.tick(240)
			awake := 0
			for i := range 500 {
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
	b.Run("falling", func(b *testing.B) {
		n := 0
		for b.Loop() {
			b.StopTimer()
			sc := build(b, false)
			b.StartTimer()
			sc.tick(120)
			n += 120
		}
		b.ReportMetric(b.Elapsed().Seconds()*1000/float64(n), "ms/tick")
	})
}

func meshes(g uuid.UUID, m *assets.Mesh) *physicsplugin.MeshPlugin {
	return physicsplugin.NewMeshes(map[uuid.UUID]*assets.Mesh{g: m})
}

// Gameplay may put a body to sleep where it is, in the middle of a move, and
// those that a joint holds to it.
func TestPutToSleep(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	a := sc.body(1, vec3{0, 3, 0}, ident(), cube(.2), nil)
	b := sc.body(2, vec3{.4, 3, 0}, ident(), cube(.2), nil)
	j := add[physics.Joint](sc, b, physics.JointComponentID)
	*j = physics.DefaultJoint()
	j.Kind, j.Other, j.Anchor, j.OtherAnchor = physics.JointBall, id(1), vec3{-.2, 0, 0}, vec3{.2, 0, 0}
	sc.tick(20)
	at := [2]world.Transform{*sc.xf(a), *sc.xf(b)}
	for _, e := range []world.Entity{a, b} {
		r := sc.rigid(e)
		r.LinearVelocity, r.AngularVelocity, r.Sleeping = vec3{}, vec3{}, true
	}
	sc.tick(30)
	if got := [2]world.Transform{*sc.xf(a), *sc.xf(b)}; got != at {
		t.Errorf("at %v, want %v", got, at)
	}
	sc.sp.Wake(id(1))
	sc.tick(60)
	if y := sc.pos(b)[1]; y > 1 {
		t.Errorf("awake, the joined one is still at %v m", y)
	}
}

// What moves on no layer wakes nobody.
func TestNothingWakesNobody(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	e := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil)
	ghost := sc.character(2, vec3{3, 0, 0})
	sc.char(ghost).Layer, sc.char(ghost).Mask = 0, 0
	sc.tick(120)
	for k := range 60 {
		sc.xf(ghost).Position = vec3{1 - float32(k)*.03, 0, 0}
		if sc.tick(1); !sc.rigid(e).Sleeping {
			t.Fatalf("awake at step %d", k)
		}
	}
}

// What wakes a sleeping body while a mesh loads wakes it when the wait is
// over, with all that sleeps with it, and nothing else.
func TestLoadingKeepsWaking(t *testing.T) {
	g := uuid.UUID{8}
	for name, stir := range map[string]func(sc *scene, low, top world.Entity){
		"floor":   func(sc *scene, _, _ world.Entity) { _ = sc.s.Destroy(sc.lookup(9000)) },
		"crate":   func(sc *scene, low, _ world.Entity) { _ = sc.s.Destroy(low) },
		"moved":   func(sc *scene, _, top world.Entity) { sc.xf(top).Position = vec3{5, 5, 0} },
		"mass":    func(sc *scene, _, top world.Entity) { sc.rigid(top).GravityScale = -1 },
		"gravity": func(sc *scene, _, _ world.Entity) { _ = sc.sp.SetGravity(vec3{0, 5, 0}) },
		"ground":  func(sc *scene, _, _ world.Entity) { sc.sp.RemoveGround(groundID(0)) },
		"nothing": func(*scene, world.Entity, world.Entity) {},
	} {
		m := meshes(g, quad(5))
		m.Hold(true)
		sc := newScene(t, m)
		if name == "ground" {
			sc.ground(0, ground(-8, -8, 1, 17, 17, flat))
		} else {
			sc.floor()
		}
		low := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil)
		top := sc.body(2, vec3{0, 1.5, 0}, ident(), cube(.5), nil)
		far := sc.body(3, vec3{7, .5, 0}, ident(), cube(.5), nil)
		sc.tick(90)
		if !sc.rigid(top).Sleeping || !sc.rigid(far).Sleeping {
			t.Fatal("did not settle")
		}
		was := sc.pos(top)
		c := kinematic(physics.DefaultCollider())
		c.Shape, c.Mesh = physics.ShapeMesh, g
		sc.solid(7, vec3{500, 0, 0}, ident(), c)
		sc.tick(1)
		stir(sc, low, top)
		p := sc.pos(top)
		sc.tick(3)
		if sc.sp.Loading() != 1 || sc.pos(top) != p {
			t.Fatalf("%s: loading %d, at %v", name, sc.sp.Loading(), sc.pos(top))
		}
		m.Hold(false)
		sc.tick(1)
		if e, ok := sc.s.Lookup(id(1)); ok && name != "nothing" && sc.rigid(e).Sleeping {
			t.Errorf("%s: the crate below sleeps on", name)
		}
		sc.tick(29)
		if name == "nothing" {
			if sc.pos(top) != was || !sc.rigid(top).Sleeping || !sc.rigid(far).Sleeping {
				t.Error("woken by nothing")
			}
			continue
		}
		if d := sc.pos(top).Sub(p).Len(); d < .4 {
			t.Errorf("%s: moved %v m in half a second, sleeping %v", name, d, sc.rigid(top).Sleeping)
		}
		if name == "moved" && !sc.rigid(far).Sleeping {
			t.Error("woken from far away")
		}
	}
}

// A body that fell asleep and is no body for a while, as one that is a
// trigger while it is carried, is awake when it is one again.
func TestRefusedBodyWakes(t *testing.T) {
	for name, c := range map[string]struct {
		off, on func(sc *scene, e world.Entity)
	}{
		"trigger": {
			func(sc *scene, e world.Entity) {
				sc.s.Get(e, physics.ColliderComponentID).(*physics.Collider).Trigger = true
			},
			func(sc *scene, e world.Entity) {
				sc.s.Get(e, physics.ColliderComponentID).(*physics.Collider).Trigger = false
			},
		},
		"no mass": {
			func(sc *scene, e world.Entity) { sc.rigid(e).Mass = 0 },
			func(sc *scene, e world.Entity) { sc.rigid(e).Mass = 1 },
		},
		"no collider": {
			func(sc *scene, e world.Entity) { _ = sc.s.Remove(e, physics.ColliderComponentID) },
			func(sc *scene, e world.Entity) {
				*add[physics.Collider](sc, e, physics.ColliderComponentID) = cube(.5)
			},
		},
	} {
		sc := newScene(t)
		sc.floor()
		e := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil)
		sc.tick(60)
		if !sc.rigid(e).Sleeping {
			t.Fatal("did not settle")
		}
		c.off(sc, e)
		sc.tick(1)
		sc.xf(e).Position[1] = 3.5
		sc.tick(5)
		c.on(sc, e)
		sc.tick(120)
		if y := sc.pos(e)[1]; !near(y, .5, .01) {
			t.Errorf("%s: let go, it hangs at %v m", name, y)
		}
	}
}

// The contact of a sleeping body that is removed ends in the next step that
// simulates, also if another one that sleeps comes in its place.
func TestRemovedSleeperEndsContact(t *testing.T) {
	g := uuid.UUID{8}
	for _, c := range []struct{ swap, load bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		m := meshes(g, quad(5))
		sc := newScene(t, m)
		sc.floor()
		e := sc.body(2, vec3{0, .5, 0}, ident(), cube(.5), nil)
		sc.body(4, vec3{5, .5, 0}, ident(), cube(.5), nil)
		sc.tick(60)
		if !sc.rigid(e).Sleeping {
			t.Fatal("did not settle")
		}
		if c.load {
			m.Hold(true)
			k := kinematic(physics.DefaultCollider())
			k.Shape, k.Mesh = physics.ShapeMesh, g
			sc.solid(7, vec3{500, 0, 0}, ident(), k)
			sc.tick(1)
		}
		_ = sc.s.Destroy(e)
		if c.swap {
			sc.body(3, vec3{9, .5, 0}, ident(), cube(.5), func(b *physics.RigidBody) { b.Sleeping = true })
		}
		if c.load {
			sc.tick(2)
			m.Hold(false)
		}
		sc.tick(1)
		ends := 0
		for _, ev := range sc.sp.Contacts() {
			if ev.Body == id(2) && ev.Phase == physics.TriggerExit {
				ends++
			}
		}
		if ends != 1 {
			t.Errorf("%+v: the contacts are %v", c, sc.sp.Contacts())
		}
		if sc.tick(1); len(sc.sp.Contacts()) != 0 {
			t.Errorf("%+v: a step later they are %v", c, sc.sp.Contacts())
		}
	}
}

// A restored world that loses its last static collider before the next step
// is free of it.
func TestRestoredFloorRemoved(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil)
	sc.tick(60)
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	tick := sc.app.Clock().Tick()
	sc.tick(5)
	if err := sc.w.RestoreResources(saved); err != nil {
		t.Fatal(err)
	}
	sc.app.Clock().Restore(tick)
	if err := sc.s.Destroy(sc.lookup(9000)); err != nil {
		t.Fatal(err)
	}
	sc.tick(60)
	if h, ok := sc.sp.RayCast(vec3{3, 2, 3}, vec3{0, -1, 0}, 10, 1); ok {
		t.Errorf("a ray hits %v where the floor was", h.Entity)
	}
	if y := sc.pos(sc.lookup(1))[1]; y > -3 {
		t.Errorf("the box is at %v m with no floor", y)
	}
}

// A kinematic collider that jumps pushes nobody on the way, characters no
// more than bodies.
func TestTeleportedColliderPushesNobody(t *testing.T) {
	for _, c := range []struct {
		way  float32
		push bool
	}{{1.9, true}, {2.1, false}, {40, false}} {
		sc := newScene(t)
		sc.floor()
		e := sc.character(1, vec3{0, .005, 0})
		b := sc.body(3, vec3{0, .3, .7}, ident(), cube(.3), nil)
		k := sc.solid(2, vec3{-min(c.way/2, 1), 1, 0}, ident(), kinematic(box(vec3{.3, .8, 1})))
		if c.way > 3 {
			sc.xf(k).Position[0] = -c.way / 2
		}
		sc.tick(5)
		at, bodyAt := sc.pos(e), sc.pos(b)
		sc.xf(k).Position[0] += c.way
		sc.tick(1)
		if d, o := sc.pos(e).Sub(at).Len(), sc.pos(b).Sub(bodyAt).Len(); (d > .1) != c.push || !c.push && o > .1 {
			t.Errorf("a jump of %v m moved the character %v m and the body %v m", c.way, d, o)
		}
	}
}

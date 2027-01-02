package integration_test

import (
	"math"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// physicsWorld is an App with the world store and physics, a paused clock
// and one play world.
type physicsWorld struct {
	t   *testing.T
	app *core.App
	w   *core.World
	s   world.Store
	sp  physics.Space
	dt  float32
}

func startPhysics(t *testing.T) *physicsWorld {
	t.Helper()
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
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
	return &physicsWorld{t: t, app: app, w: w, s: s, sp: sp, dt: 1 / float32(app.Clock().TickRate())}
}

// tick runs one simulation tick.
func (pw *physicsWorld) tick() {
	pw.t.Helper()
	pw.app.Clock().RequestTicks(1)
	if err := pw.app.Frame(time.Millisecond); err != nil {
		pw.t.Fatal(err)
	}
}

func (pw *physicsWorld) entity(n int, pos mgl32.Vec3, rot mgl32.Quat, scl mgl32.Vec3) world.Entity {
	pw.t.Helper()
	e, err := pw.s.Spawn(id(n))
	if err != nil {
		pw.t.Fatal(err)
	}
	tr, err := pw.s.Add(e, world.TransformComponentID)
	if err != nil {
		pw.t.Fatal(err)
	}
	*tr.(*world.Transform) = world.Transform{Position: pos, Rotation: rot, Scale: scl}
	return e
}

// box adds a static box collider of the given half size centred at pos.
func (pw *physicsWorld) box(n int, pos, half mgl32.Vec3, rot mgl32.Quat) world.Entity {
	pw.t.Helper()
	e := pw.entity(n, pos, rot, mgl32.Vec3{1, 1, 1})
	c, _ := pw.s.Add(e, physics.ColliderComponentID)
	c.(*physics.Collider).HalfExtents = half
	return e
}

// character adds a default character body with its feet at pos.
func (pw *physicsWorld) character(n int, pos mgl32.Vec3) world.Entity {
	pw.t.Helper()
	e := pw.entity(n, pos, mgl32.QuatIdent(), mgl32.Vec3{1, 1, 1})
	if _, err := pw.s.Add(e, physics.CharacterBodyComponentID); err != nil {
		pw.t.Fatal(err)
	}
	return e
}

func (pw *physicsWorld) body(e world.Entity) *physics.CharacterBody {
	return pw.s.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
}

func (pw *physicsWorld) pos(e world.Entity) mgl32.Vec3 {
	return pw.s.Get(e, world.TransformComponentID).(*world.Transform).Position
}

// walk runs n ticks with the character walking at vel (horizontal) under
// gravity, as gameplay would drive it.
func (pw *physicsWorld) walk(e world.Entity, vel mgl32.Vec3, n int) {
	for range n {
		b := pw.body(e)
		b.Velocity[0], b.Velocity[2] = vel[0], vel[2]
		b.Velocity[1] -= 9.81 * pw.dt
		pw.tick()
	}
}

func approx(a, b, tol float32) bool { return float32(math.Abs(float64(a-b))) <= tol }

// floor adds a static 20 m by 20 m floor whose top is at y = 0.
func (pw *physicsWorld) floor(n int) world.Entity {
	return pw.box(n, mgl32.Vec3{0, -0.5, 0}, mgl32.Vec3{10, 0.5, 10}, mgl32.QuatIdent())
}

func TestPhysicsFallsAndStands(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	c := pw.character(2, mgl32.Vec3{0, 2, 0})
	pw.walk(c, mgl32.Vec3{}, 90)
	if p, b := pw.pos(c), pw.body(c); !approx(p[1], 0.005, 0.002) || !b.OnFloor || b.Velocity[1] != 0 || b.FloorNormal != (mgl32.Vec3{0, 1, 0}) {
		t.Errorf("after falling: feet at %v, on floor %v, velocity %v, floor normal %v", p, b.OnFloor, b.Velocity, b.FloorNormal)
	}
	// Standing still, it stays on the floor.
	pw.walk(c, mgl32.Vec3{}, 30)
	if p, b := pw.pos(c), pw.body(c); !approx(p[1], 0.005, 0.002) || !b.OnFloor {
		t.Errorf("standing: feet at %v, on floor %v", p, b.OnFloor)
	}
}

func TestPhysicsWallsStopAndSlide(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	pw.box(2, mgl32.Vec3{3, 1, 0}, mgl32.Vec3{0.5, 1, 5}, mgl32.QuatIdent()) // a wall, face at x = 2.5
	c := pw.character(3, mgl32.Vec3{0, 0, 0})
	pw.walk(c, mgl32.Vec3{4, 0, 0}, 60)
	if p := pw.pos(c); !approx(p[0], 2.5-0.3-0.005, 0.003) || !approx(p[2], 0, 1e-4) {
		t.Errorf("walking into the wall ended at %v; want x = 2.195", p)
	}
	if v := pw.body(c).Velocity; v[0] > 1e-4 {
		t.Errorf("velocity into the wall was kept: %v", v)
	}
	// Walking diagonally into it slides along it.
	pw.walk(c, mgl32.Vec3{2, 0, 2}, 30)
	if p := pw.pos(c); !approx(p[0], 2.195, 0.003) || !approx(p[2], 1, 0.02) {
		t.Errorf("sliding along the wall ended at %v; want x = 2.195, z = 1", p)
	}
}

func TestPhysicsStairs(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	// Five steps up along +X, 0.25 m rise and 0.4 m run, then a 0.5 m
	// ledge, too high to step.
	for i := range 5 {
		top := 0.25 * float32(i+1)
		pw.box(10+i, mgl32.Vec3{1.2 + 0.4*float32(i), top / 2, 0}, mgl32.Vec3{0.2, top / 2, 2}, mgl32.QuatIdent())
	}
	pw.box(20, mgl32.Vec3{4, 1.5, 0}, mgl32.Vec3{1, 0.25, 2}, mgl32.QuatIdent()) // top at 1.75, 0.5 above the last step
	c := pw.character(2, mgl32.Vec3{0, 0, 0})
	pw.walk(c, mgl32.Vec3{2, 0, 0}, 150)
	p, b := pw.pos(c), pw.body(c)
	if !approx(p[1], 1.25, 0.01) || !b.OnFloor {
		t.Errorf("after climbing: feet at %v, on floor %v; want the top step, y = 1.25", p, b.OnFloor)
	}
	if p[0] > 3.0-0.3+0.01 {
		t.Errorf("the 0.5 m ledge was climbed: feet at %v", p)
	}
}

func TestPhysicsSlopes(t *testing.T) {
	ramp := func(angle float32) float32 {
		pw := startPhysics(t)
		pw.floor(1)
		// A long thin box tilted up along +X, its upper face rising from
		// near x = 1.
		rot := mgl32.QuatRotate(angle, mgl32.Vec3{0, 0, 1})
		dir := rot.Rotate(mgl32.Vec3{1, 0, 0})
		up := rot.Rotate(mgl32.Vec3{0, 1, 0})
		center := mgl32.Vec3{1, 0, 0}.Add(dir.Mul(4)).Sub(up.Mul(0.25))
		pw.box(2, center, mgl32.Vec3{4, 0.25, 2}, rot)
		c := pw.character(3, mgl32.Vec3{0, 0, 0})
		pw.walk(c, mgl32.Vec3{2, 0, 0}, 120)
		return pw.pos(c)[1]
	}
	if y := ramp(mgl32.DegToRad(30)); y < 1.5 {
		t.Errorf("a 30 degree ramp was not climbed: feet at y = %v after 4 m of walking", y)
	}
	if y := ramp(mgl32.DegToRad(60)); y > 0.4 {
		t.Errorf("a 60 degree ramp was climbed: feet at y = %v", y)
	}
}

func TestPhysicsTriggers(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	tr := pw.box(2, mgl32.Vec3{2, 1, 0}, mgl32.Vec3{0.5, 1, 1}, mgl32.QuatIdent())
	pw.s.Get(tr, physics.ColliderComponentID).(*physics.Collider).Trigger = true
	c := pw.character(3, mgl32.Vec3{0, 0, 0})
	var phases []physics.TriggerPhase
	for range 120 {
		pw.walk(c, mgl32.Vec3{2, 0, 0}, 1)
		for _, ev := range pw.sp.Events() {
			if ev.Trigger != id(2) || ev.Other != id(3) {
				t.Fatalf("event %+v", ev)
			}
			if len(phases) == 0 || phases[len(phases)-1] != ev.Phase {
				phases = append(phases, ev.Phase)
			}
		}
	}
	if want := []physics.TriggerPhase{physics.TriggerEnter, physics.TriggerStay, physics.TriggerExit}; len(phases) != 3 || phases[0] != want[0] || phases[1] != want[1] || phases[2] != want[2] {
		t.Errorf("trigger phases %v, want enter, stay, exit", phases)
	}
	if p := pw.pos(c); p[0] < 3.5 {
		t.Errorf("the trigger blocked the character: feet at %v", p)
	}
	// A trigger whose mask leaves out the character's layer reports nothing.
	pw.s.Get(tr, physics.ColliderComponentID).(*physics.Collider).Mask = 1 << 5
	pw.walk(c, mgl32.Vec3{-2, 0, 0}, 120)
	for _, ev := range pw.sp.Events() {
		t.Errorf("masked-out trigger reported %+v", ev)
	}
}

func TestPhysicsCasts(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	wall := pw.box(2, mgl32.Vec3{5, 1, 0}, mgl32.Vec3{0.5, 1, 1}, mgl32.QuatIdent())
	pw.s.Get(wall, physics.ColliderComponentID).(*physics.Collider).Layer = 1 << 3
	c := pw.character(3, mgl32.Vec3{2, 0, 0})
	pw.tick()

	h, ok := pw.sp.RayCast(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{0, -1, 0}, 10, physics.AllLayers)
	if !ok || h.Entity != id(1) || !approx(h.Distance, 5, 1e-4) || h.Normal != (mgl32.Vec3{0, 1, 0}) {
		t.Errorf("ray down onto the floor: %+v %v", h, ok)
	}
	h, ok = pw.sp.RayCast(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{1, 0, 0}, 10, physics.AllLayers)
	if !ok || h.Entity != id(3) || !approx(h.Distance, 1.7, 1e-3) || !approx(h.Normal[0], -1, 1e-3) {
		t.Errorf("ray across hits the character first: %+v %v", h, ok)
	}
	h, ok = pw.sp.RayCast(mgl32.Vec3{0, 1.5, 3}, mgl32.Vec3{1, 0, -0.5}, 20, 1<<3)
	if !ok || h.Entity != id(2) {
		t.Errorf("ray on layer 3 only hits the wall: %+v %v", h, ok)
	}
	if _, ok = pw.sp.RayCast(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 1, 0}, 10, physics.AllLayers); ok {
		t.Error("ray up into the sky hit something")
	}
	h, ok = pw.sp.SphereCast(mgl32.Vec3{0, 3, 0}, 0.5, mgl32.Vec3{0, -1, 0}, 10, physics.AllLayers)
	if !ok || h.Entity != id(1) || !approx(h.Distance, 2.5-0.005, 2e-3) {
		t.Errorf("sphere cast down: %+v %v", h, ok)
	}
	_ = c
}

func TestPhysicsKinematicPushesOut(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	c := pw.character(2, mgl32.Vec3{0, 0, 0})
	door := pw.box(3, mgl32.Vec3{2, 1, 0}, mgl32.Vec3{0.1, 1, 1}, mgl32.QuatIdent())
	pw.s.Get(door, physics.ColliderComponentID).(*physics.Collider).Motion = physics.MotionKinematic
	pw.walk(c, mgl32.Vec3{}, 10)
	// The door slides into the character: it is pushed out, to -X.
	for range 20 {
		pw.s.Get(door, world.TransformComponentID).(*world.Transform).Position[0] -= 0.1
		pw.walk(c, mgl32.Vec3{}, 1)
	}
	doorX := pw.pos(door)[0]
	if p := pw.pos(c); p[0] > doorX-0.1-0.3+0.01 || !approx(p[1], 0.005, 0.01) {
		t.Errorf("character at %v, door face at %v", p, doorX-0.1)
	}
}

// TestPhysicsDeterministic runs the same scene twice in two Apps: every
// position and the world state hash must match bit for bit.
func TestPhysicsDeterministic(t *testing.T) {
	run := func() ([]mgl32.Vec3, uint64) {
		pw := startPhysics(t)
		pw.floor(1)
		for i := range 5 {
			top := 0.25 * float32(i+1)
			pw.box(10+i, mgl32.Vec3{1.2 + 0.4*float32(i), top / 2, 0.3 * float32(i)}, mgl32.Vec3{0.2, top / 2, 2},
				mgl32.QuatRotate(0.1*float32(i), mgl32.Vec3{0, 1, 0}))
		}
		a, b := pw.character(2, mgl32.Vec3{0, 0, 0.2}), pw.character(3, mgl32.Vec3{0.2, 0, -0.9})
		var trace []mgl32.Vec3
		for i := range 200 {
			pw.walk(a, mgl32.Vec3{2, 0, 0.3 * float32(math.Sin(float64(i)/20))}, 1)
			pw.body(b).Velocity[0] = 1.5
			trace = append(trace, pw.pos(a), pw.pos(b))
		}
		return trace, pw.w.StateHash()
	}
	t1, h1 := run()
	t2, h2 := run()
	if h1 != h2 {
		t.Errorf("state hashes differ: %x and %x", h1, h2)
	}
	for i := range t1 {
		if t1[i] != t2[i] {
			t.Fatalf("positions differ at step %d: %v and %v", i/2, t1[i], t2[i])
		}
	}
}

func TestPhysicsStepAllocatesNothing(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	for i := range 20 {
		pw.box(10+i, mgl32.Vec3{float32(i%5) * 2, 0.5, float32(i/5) * 2}, mgl32.Vec3{0.3, 0.5, 0.3}, mgl32.QuatIdent())
	}
	c := pw.character(2, mgl32.Vec3{-3, 0, -3})
	pw.walk(c, mgl32.Vec3{1, 0, 1}, 30) // warm up
	allocs := testing.AllocsPerRun(50, func() { pw.walk(c, mgl32.Vec3{1, 0, 1}, 1) })
	// The App's frame itself allocates nothing either (M0 gate), so any
	// allocation here is physics'.
	if allocs != 0 {
		t.Errorf("a tick allocates %v times", allocs)
	}
}

var _ = uuid.UUID{}

func TestParentedCharacter(t *testing.T) {
	pw := startPhysics(t)
	pw.floor(1)
	parent := pw.entity(2, mgl32.Vec3{3, 0, 2}, mgl32.QuatRotate(.8, mgl32.Vec3{0, 1, 0}), mgl32.Vec3{-2, 1, .5})
	child := pw.character(3, mgl32.Vec3{})
	link, err := pw.s.Add(child, world.ParentComponentID)
	if err != nil {
		t.Fatal(err)
	}
	link.(*world.Parent).Entity = pw.s.ID(parent)
	pw.walk(child, mgl32.Vec3{1, 0, 0}, 60)
	pos := pw.s.Get(child, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
	if !pw.body(child).OnFloor || !approx(pos[0], 4, .002) || !approx(pos[2], 2, .002) {
		t.Fatal(pos, pw.pos(child))
	}
	pw.s.Get(parent, world.TransformComponentID).(*world.Transform).Position[2] += 1
	pw.walk(child, mgl32.Vec3{}, 1)
	if !approx(pw.s.Get(child, world.GlobalTransformComponentID).(*world.GlobalTransform).Position[2], 3, .002) {
		t.Fatal("did not follow parent")
	}
}

func TestInteractableTie(t *testing.T) {
	pw := startPhysics(t)
	for _, i := range []int{7, 3, 4} {
		z := float32(-2)
		if i == 4 {
			z = -3
		}
		e := pw.box(i, mgl32.Vec3{0, 1, z}, mgl32.Vec3{.25, .25, .25}, mgl32.QuatIdent())
		c := pw.s.Get(e, physics.ColliderComponentID).(*physics.Collider)
		c.Layer = 4
		if i == 3 {
			c.Motion = physics.MotionKinematic
		}
	}
	pw.box(2, mgl32.Vec3{0, 1, -.75}, mgl32.Vec3{.25, .25, .25}, mgl32.QuatIdent())
	pw.tick()
	h, ok := pw.sp.SphereCast(mgl32.Vec3{0, 1, 0}, .2, mgl32.Vec3{0, 0, -1}, 5, 4)
	if !ok || h.Entity != id(3) {
		t.Fatal(h)
	}
}

func TestKinematicPushAndCrush(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		pw := startPhysics(t)
		door := pw.box(1, mgl32.Vec3{-.95, 1, 0}, mgl32.Vec3{.1, 1, 1}, mgl32.QuatIdent())
		pw.s.Get(door, physics.ColliderComponentID).(*physics.Collider).Motion = physics.MotionKinematic
		ch := pw.character(2, mgl32.Vec3{})
		if blocked {
			pw.box(3, mgl32.Vec3{1, 1, 0}, mgl32.Vec3{.1, 1, 1}, mgl32.QuatIdent())
		}
		pw.tick()
		// A fast door passes through the whole original capsule in one tick.
		// One that moved more than 2 m would have jumped, and pushes nobody.
		pw.s.Get(door, world.TransformComponentID).(*world.Transform).Position[0] = .95
		pw.tick()
		ev := pw.sp.Crushed()
		if blocked {
			if len(ev) != 1 || ev[0] != (physics.Crushed{Character: id(2), Pusher: id(1), Obstacle: id(3)}) || pw.pos(ch)[0] > .601 {
				t.Fatal("blocked", ev, pw.pos(ch))
			}
		} else if len(ev) != 0 || pw.pos(ch)[0] < 1.35 {
			t.Fatal("missed push", ev, pw.pos(ch))
		}
		pw.tick()
		if len(pw.sp.Crushed()) != 0 {
			t.Fatal("stale event")
		}
	}
}

func TestPhysicsStationaryStore(t *testing.T) {
	pw := startPhysics(t)
	half := mgl32.Vec3{.25, .25, .25}
	for i := 1; i <= 128; i++ {
		pw.box(i, mgl32.Vec3{float32(i), 0, 0}, half, mgl32.QuatIdent())
	}
	pw.tick()
	pw.tick()
	before := pw.s.Changes()
	pw.tick()
	if pw.s.Changes() != before {
		t.Fatal("a stationary collider scan invalidated the scene")
	}
	cast := func(want int) {
		t.Helper()
		hit, ok := pw.sp.RayCast(mgl32.Vec3{}, mgl32.Vec3{1, 0, 0}, 200, 1)
		if !ok || hit.Entity != id(want) {
			t.Fatal("stale collision result", hit, want)
		}
	}
	cast(1)
	e, _ := pw.s.Lookup(id(1))
	pw.s.Get(e, world.TransformComponentID).(*world.Transform).Position[1] = 10
	pw.s.Touch()
	pw.tick()
	cast(2)
	if err := pw.s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	pw.box(129, mgl32.Vec3{1, 0, 0}, half, mgl32.QuatIdent())
	pw.tick()
	cast(129)
}

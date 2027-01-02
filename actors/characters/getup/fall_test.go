package getup_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/characters/getup"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// faller is a character whose ragdoll has bodies: two bones, one on the
// other, moved by the graph of the package comment.
type faller struct {
	core.BasePlugin
	t      testing.TB
	app    *core.App
	s      world.Store
	dolls  *ragdoll.Dolls
	joints []uuid.UUID
	p      getup.Params
	l      anim.Layer
}

var (
	guard = uuid.UUID{1}
	bones = []string{"hips", "chest"}
)

func (*faller) ID() string                  { return "test.animator" }
func (*faller) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (f *faller) Build(app *core.App) error {
	systems, _ := app.Resource[world.Systems]()
	pose, lying := make(anim.Pose, len(lay)), make(anim.Pose, len(lay))
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name: "test.animate", Before: []string{"world.propagate"},
			Reads:  core.Types(core.T[ragdoll.Ragdoll](), core.T[ragdoll.Link]()),
			Writes: core.Types(core.T[world.Transform]()),
		},
		Run: func(ctx *core.SystemCtx, _ *core.World, s world.Store) {
			var w getup.Watch
			w.Begin(ctx, s)
			defer w.End()
			joints := f.find(nil)
			w.Step(f.at(guard), joints, f.p, &f.l, lying)
			f.l.Graph.Advance(f.l.State, uint32(anim.One), nil)
			f.l.Apply(pose)
			w.Write(joints, pose)
		},
	})
}

func (f *faller) at(id uuid.UUID) world.Entity {
	e, ok := f.s.Lookup(id)
	if !ok {
		f.t.Fatalf("no entity %s", id)
	}
	return e
}

func (f *faller) find(dst []world.Entity) []world.Entity {
	for _, id := range f.joints {
		e, _ := f.s.Lookup(id)
		dst = append(dst, e)
	}
	return dst
}

func newFaller(t testing.TB) *faller {
	t.Helper()
	d := ragdoll.DefaultDoll()
	parts := []ragdoll.Bone{
		ragdoll.Capsule(mgl32.Vec3{0, .3, 0}, mgl32.Vec3{0, 1.45, 0}, .15),
		ragdoll.Capsule(mgl32.Vec3{0, 1.5, 0}, mgl32.Vec3{0, 1.9, 0}, .12),
	}
	for i, l := range poses["stand"] {
		d.Joints = append(d.Joints, ragdoll.Joint{Name: bones[i], Parent: i - 1, Rest: world.Transform{Position: l.Position, Rotation: l.Rotation, Scale: l.Scale}, Bone: &parts[i]})
	}
	g := graph(t)
	params, err := getup.Find(g, "down", "up_back", "up_face")
	if err != nil {
		t.Fatal(err)
	}
	state := g.Start()
	f := &faller{t: t, p: params, l: anim.Layer{Graph: g, State: &state, Weight: 1, Inertia: &anim.Inertia{}}}
	f.app = core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin(), f, ragdoll.NewPlugin(ragdoll.Config{
		Dolls:  map[string]ragdoll.Doll{"guard": d},
		Joints: func(_ *core.World, _ uuid.UUID, dst []world.Entity) []world.Entity { return f.find(dst) },
		After:  []string{"test.animate"},
	}))
	if err := f.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	f.app.Clock().SetPaused(true)
	w, err := f.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	f.s, _ = world.StoreOf(w)
	f.dolls, _ = ragdoll.Of(w)
	spawn := func(id uuid.UUID, at mgl32.Vec3) world.Entity {
		e, err := f.s.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		x := give[world.Transform](f, e, world.TransformComponentID)
		*x = world.IdentityTransform()
		x.Position = at
		return e
	}
	floor := give[physics.Collider](f, spawn(uuid.UUID{9}, mgl32.Vec3{0, -.5, 0}), physics.ColliderComponentID)
	*floor = physics.DefaultCollider()
	floor.Shape, floor.HalfExtents = physics.ShapeBox, mgl32.Vec3{50, .5, 50}
	give[ragdoll.Ragdoll](f, spawn(guard, mgl32.Vec3{}), ragdoll.RagdollComponentID).Doll = core.MustText("guard")
	up := guard
	for i, l := range poses["stand"] {
		id := uuid.UUID{byte(2 + i)}
		give[world.Parent](f, spawn(id, l.Position), world.ParentComponentID).Entity = up
		f.joints, up = append(f.joints, id), id
	}
	f.tick(5)
	return f
}

func give[T any](f *faller, e world.Entity, id core.ComponentID) *T {
	f.t.Helper()
	c, err := f.s.Add(e, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return c.(any).(*T)
}

func (f *faller) tick(n int) {
	f.t.Helper()
	for range n {
		f.app.Clock().RequestTicks(1)
		if err := f.app.Frame(time.Millisecond); err != nil {
			f.t.Fatal(err)
		}
	}
}

// hit lets it fall without a push, which no joint may jump for, nor a body
// be thrown.
func (f *faller) hit(when string) {
	f.t.Helper()
	was := f.places()
	if err := f.dolls.Fall(guard, ragdoll.Blow{}); err != nil {
		f.t.Fatal(err)
	}
	f.tick(1)
	for i, at := range f.places() {
		if d := at.Sub(was[i]).Len(); d > .02 {
			f.t.Errorf("%s: the %s jumps %.2f m as it falls", when, bones[i], d)
		}
		b := f.s.Get(f.at(ragdoll.BodyID(guard, bones[i])), physics.RigidBodyComponentID).(*physics.RigidBody)
		if v := b.LinearVelocity.Len(); v > 1 {
			f.t.Errorf("%s: the %s leaves at %.1f m/s", when, bones[i], v)
		}
	}
}

func (f *faller) places() (at []mgl32.Vec3) {
	for _, id := range f.joints {
		g, _ := world.WorldTransform(f.s, f.at(id))
		at = append(at, g.Position)
	}
	return at
}

func (f *faller) plays(want, when string) {
	f.t.Helper()
	if got := f.l.Graph.Current(f.l.State); got != want {
		f.t.Errorf("%s it plays %q, want %q", when, got, want)
	}
}

// lie pushes it over and waits until it is at rest.
func (f *faller) lie() {
	f.t.Helper()
	if err := f.dolls.Fall(guard, ragdoll.Blow{Impulse: mgl32.Vec3{0, 0, -40}, Point: mgl32.Vec3{0, 1.6, 0}}); err != nil {
		f.t.Fatal(err)
	}
	for range 1200 {
		if f.tick(1); f.dolls.Asleep(guard) {
			f.plays("lie", "at rest")
			return
		}
	}
	f.t.Fatal("it is still awake")
}

// The bodies start where it stood, also when it cuts to how it lies.
func TestFallStartsWhereItStood(t *testing.T) {
	f := newFaller(t)
	f.hit("standing")
	f.tick(1)
	f.plays("lie", "with bodies")
}

// One that is hit as it gets up falls again from where it is. Between these
// ticks the clip moves it fast, and it falls with that speed.
func TestFallWhileGettingUp(t *testing.T) {
	for _, after := range []int{0, 1, 60} {
		f := newFaller(t)
		f.lie()
		if _, err := f.dolls.Rise(guard, 0); err != nil {
			t.Fatal(err)
		}
		f.tick(after)
		f.hit(fmt.Sprintf("%d ticks after Rise", after))
		f.tick(1)
		f.plays("lie", "down again")
	}
}

// One that is up without getting up does not go on lying.
func TestUpWithoutGettingUp(t *testing.T) {
	for name, end := range map[string]func(*faller) error{
		"put":       func(f *faller) error { return f.dolls.Put(guard, mgl32.Vec3{5, 0, 0}, mgl32.QuatIdent()) },
		"body gone": func(f *faller) error { return f.s.Destroy(f.at(ragdoll.BodyID(guard, "chest"))) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFaller(t)
			f.lie()
			if err := end(f); err != nil {
				t.Fatal(err)
			}
			f.tick(3)
			f.plays("stand", "up again")
			f.hit("up again")
		})
	}
	t.Run("put and let go", func(t *testing.T) {
		f := newFaller(t)
		f.lie()
		if err := f.dolls.Put(guard, mgl32.Vec3{5, 0, 0}, mgl32.QuatIdent()); err != nil {
			t.Fatal(err)
		}
		f.tick(1)
		if err := f.dolls.Fall(guard, ragdoll.Blow{}); err != nil {
			t.Fatal(err)
		}
		f.tick(1)
		if at := f.places(); at[1][1] < 1.4 {
			t.Errorf("it falls from %v, not from standing", at)
		}
	})
}

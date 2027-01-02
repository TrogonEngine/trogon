package getup_test

import (
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/characters/getup"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

const fade = 8

// components defines what a ragdoll keeps, without the physics behind it.
type components struct{ core.BasePlugin }

func (components) ID() string                  { return "test.ragdoll" }
func (components) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (components) Build(app *core.App) error {
	return world.Register(app, world.Define[ragdoll.Ragdoll](ragdoll.Ragdoll{Heading: mgl32.QuatIdent()}), world.Define[ragdoll.Link](ragdoll.Link{}))
}

func local(x, y, z, angle float32) anim.Local {
	return anim.Local{Position: mgl32.Vec3{x, y, z}, Rotation: mgl32.QuatRotate(angle, mgl32.Vec3{1, 0, 0}), Scale: mgl32.Vec3{1, 1, 1}}
}

// The poses that the clips hold, and the one that the bodies lie in.
var (
	poses = map[string]anim.Pose{
		"stand": {local(0, 1, 0, 0), local(0, .5, 0, 0)},
		"lie":   {local(0, .1, 0, 1.5), local(0, .5, 0, .1)},
		"back":  {local(0, .2, .1, 1.2), local(0, .5, 0, .3)},
		"face":  {local(0, .2, -.1, -1.2), local(0, .5, 0, -.3)},
	}
	lay = anim.Pose{local(.3, .15, .2, 1.4), local(.02, .5, .01, -.4)}
)

func graph(t testing.TB) *anim.Graph {
	t.Helper()
	r := &anim.Rig{Joints: []anim.Joint{{Parent: -1, Bind: poses["stand"][0], InverseBind: mgl32.Ident4()}, {Parent: 0, Bind: poses["stand"][1], InverseBind: mgl32.Ident4()}}}
	spec := anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "down", Kind: anim.BoolParam}, {Name: "up_back", Kind: anim.TriggerParam}, {Name: "up_face", Kind: anim.TriggerParam}},
		Transitions: []anim.Transition{
			{To: "lie", When: []anim.Condition{{Param: "down", Op: anim.Set}}},
			{From: "lie", To: "back", Fade: fade, Blend: anim.Inertialize, When: []anim.Condition{{Param: "up_back", Op: anim.Set}}},
			{From: "lie", To: "face", Fade: fade, Blend: anim.Inertialize, When: []anim.Condition{{Param: "up_face", Op: anim.Set}}},
			{From: "lie", To: "stand", When: []anim.Condition{{Param: "down", Op: anim.Unset}}},
		},
		Entry: "stand",
	}
	for _, name := range []string{"stand", "lie", "back", "face"} {
		tracks := make([]anim.Track, len(r.Joints))
		for i, l := range poses[name] {
			tracks[i] = anim.Track{Position: []anim.Key[mgl32.Vec3]{{Value: l.Position}}, Rotation: []anim.Key[mgl32.Quat]{{Value: l.Rotation}}, Scale: []anim.Key[mgl32.Vec3]{{Value: l.Scale}}}
		}
		r.Clips, r.Tracks = append(r.Clips, anim.Clip{Name: name, Duration: 60, Loop: true}), append(r.Tracks, tracks)
		spec.States = append(spec.States, anim.State{Name: name, Clip: name})
	}
	g, err := spec.Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// body is a character with a ragdoll that the test moves by hand.
type body struct {
	t      testing.TB
	s      world.Store
	root   world.Entity
	joints []world.Entity
	p      getup.Params
	l      anim.Layer
	pose   anim.Pose
	lying  anim.Pose
	watch  getup.Watch
}

func newBody(t testing.TB, inertia *anim.Inertia) *body {
	t.Helper()
	app := core.NewApp(store.NewPlugin(), components{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	b := &body{t: t, pose: make(anim.Pose, len(lay)), lying: make(anim.Pose, len(lay))}
	b.s, _ = world.StoreOf(w)
	spawn := func(n byte, parts ...core.ComponentID) world.Entity {
		e, err := b.s.Spawn(uuid.UUID{n})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range parts {
			if _, err := b.s.Add(e, id); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	b.root = spawn(1, world.TransformComponentID, ragdoll.RagdollComponentID)
	for i := range lay {
		b.joints = append(b.joints, spawn(byte(2+i), world.TransformComponentID, ragdoll.LinkComponentID))
	}
	g := graph(t)
	if b.p, err = getup.Find(g, "down", "up_back", "up_face"); err != nil {
		t.Fatal(err)
	}
	state := g.Start()
	b.l = anim.Layer{Graph: g, State: &state, Weight: 1, Inertia: inertia}
	b.tick() // the first tick plays the entry state
	return b
}

func (b *body) doll() *ragdoll.Ragdoll {
	return b.s.Get(b.root, ragdoll.RagdollComponentID).(*ragdoll.Ragdoll)
}

func (b *body) at(i int) *world.Transform {
	return b.s.Get(b.joints[i], world.TransformComponentID).(*world.Transform)
}

func (b *body) remember(p anim.Pose) {
	for i, l := range p {
		link := b.s.Get(b.joints[i], ragdoll.LinkComponentID).(*ragdoll.Link)
		link.FromAt, link.FromTurn = l.Position, l.Rotation
	}
}

// tick does what a game's system does, and reports whether it got up.
func (b *body) tick() bool {
	b.watch.Begin(nil, b.s)
	defer b.watch.End()
	up := b.watch.Step(b.root, b.joints, b.p, &b.l, b.lying)
	b.l.Graph.Advance(b.l.State, uint32(anim.One), nil)
	b.l.Apply(b.pose)
	b.watch.Write(b.joints, b.pose)
	return up
}

// rise lets it lie for a while and hands its pose over.
func (b *body) rise(lie ragdoll.Lie, length uint32) {
	b.t.Helper()
	for _, state := range []uint8{ragdoll.Down, ragdoll.Called} {
		b.doll().State = state
		if b.tick() {
			b.t.Fatalf("got up in state %d", state)
		}
		if got := b.l.Graph.Current(b.l.State); got != "lie" {
			b.t.Fatalf("plays %q in state %d", got, state)
		}
	}
	b.remember(lay)
	rd := b.doll()
	rd.State, rd.Lie, rd.Ticks, rd.Length = ragdoll.Rising, lie, 0, length
	if !b.tick() {
		b.t.Fatal("did not get up")
	}
}

func (b *body) far(p anim.Pose) float32 {
	var most float32
	for i, l := range p {
		tr := b.at(i)
		most = max(most, tr.Position.Sub(l.Position).Len(), 1-mgl32.Abs(tr.Rotation.Dot(l.Rotation)), tr.Scale.Sub(l.Scale).Len())
	}
	return most
}

// The clip starts from how the bodies lay, by the way they lay, and is the
// clip's own at the end of the fade.
func TestGetUp(t *testing.T) {
	for lie, clip := range map[ragdoll.Lie]string{ragdoll.OnBack: "back", ragdoll.OnFace: "face"} {
		b := newBody(t, &anim.Inertia{})
		if d := b.far(poses["stand"]); d > 1e-6 {
			t.Fatalf("%v from standing", d)
		}
		b.rise(lie, 1)
		if got := b.l.Graph.Current(b.l.State); got != clip {
			t.Fatalf("on its %v it plays %q", lie, got)
		}
		if d := b.far(lay); d > 1e-5 {
			t.Fatalf("%v from how it lay in the tick of the hand-over", d)
		}
		b.doll().State = ragdoll.Up
		was := [2]world.Transform{*b.at(0), *b.at(1)}
		for tick := 2; tick <= fade; tick++ {
			if b.tick() {
				t.Fatal("got up twice")
			}
			for i := range was {
				if d := b.at(i).Position.Sub(was[i].Position).Len(); d > .15 {
					t.Errorf("joint %d jumps %v m in tick %d", i, d, tick)
				}
				was[i] = *b.at(i)
			}
		}
		for i, l := range poses[clip] {
			if tr := b.at(i); tr.Position != l.Position || tr.Rotation != l.Rotation || tr.Scale != l.Scale {
				t.Errorf("joint %d ends at %v, want %v", i, *tr, l)
			}
		}
	}
}

// With a time of its own the ragdoll blends, and without an Inertia or a
// remembered pose nothing can: Step then only fires the trigger.
func TestGetUpCuts(t *testing.T) {
	for name, c := range map[string]struct {
		inertia *anim.Inertia
		length  uint32
	}{"ragdoll blends": {&anim.Inertia{}, 20}, "no inertia": {nil, 1}} {
		b := newBody(t, c.inertia)
		b.rise(ragdoll.OnBack, c.length)
		if got := b.l.Graph.Current(b.l.State); got != "back" {
			t.Errorf("%s: plays %q", name, got)
		}
		if d := b.far(lay); d < .1 {
			t.Errorf("%s: it starts from how it lay", name)
		}
	}
}

func TestLying(t *testing.T) {
	b := newBody(t, nil)
	b.at(1).Scale = mgl32.Vec3{2, 2, 2}
	b.watch.Begin(nil, b.s)
	defer b.watch.End()
	dst := make(anim.Pose, len(lay))
	if b.watch.Lying(b.joints, dst) {
		t.Error("a pose before there was one")
	}
	b.remember(lay)
	if b.watch.Lying(b.joints, dst[:1]) {
		t.Error("a pose in a buffer that is too short")
	}
	if !b.watch.Lying(b.joints, dst) {
		t.Fatal("no pose")
	}
	if dst[1].Position != lay[1].Position || dst[1].Rotation != lay[1].Rotation || dst[1].Scale != (mgl32.Vec3{2, 2, 2}) {
		t.Errorf("lies at %v", dst[1])
	}
}

// A root that lost its ragdoll is up.
func TestNoRagdoll(t *testing.T) {
	b := newBody(t, nil)
	b.doll().State = ragdoll.Down
	b.tick()
	b.watch.Begin(nil, b.s)
	defer b.watch.End()
	if b.watch.Step(b.joints[0], b.joints, b.p, &b.l, b.lying) || b.l.State.Flags&(1<<b.p.Down) != 0 {
		t.Error("a root without a ragdoll is down")
	}
}

func TestFind(t *testing.T) {
	g := graph(t)
	for _, names := range [][3]string{{"up_back", "up_back", "up_face"}, {"down", "none", "up_face"}, {"down", "up_back", "down"}} {
		if _, err := getup.Find(g, names[0], names[1], names[2]); err == nil {
			t.Errorf("%v accepted", names)
		}
	}
}

func TestEase(t *testing.T) {
	m := anim.Motion{Translation: mgl32.Vec3{1, 0, 2}, Rotation: mgl32.QuatRotate(1, mgl32.Vec3{0, 1, 0})}
	for _, done := range []uint16{0, fade, fade + 1} {
		if getup.Ease(m, done, fade) != m {
			t.Errorf("tick %d of %d is not the clip's", done, fade)
		}
	}
	if got := getup.Ease(m, 1, fade); got.Translation != (mgl32.Vec3{}) || got.Rotation != mgl32.QuatIdent() {
		t.Errorf("moves by %v in the tick of the transition", got)
	}
	last := float32(0)
	for done := uint16(2); done < fade; done++ {
		got := getup.Ease(m, done, fade)
		if x := got.Translation[0]; !(x > last && x < 1) {
			t.Errorf("tick %d moves %v after %v", done, x, last)
		}
		if n := got.Rotation.Len(); math.Abs(float64(n)-1) > 1e-6 {
			t.Errorf("tick %d turns by a quaternion of length %v", done, n)
		}
		last = got.Translation[0]
	}
	// The same turn written the long way round eases the same.
	long := m
	long.Rotation = mgl32.Quat{W: -m.Rotation.W, V: m.Rotation.V.Mul(-1)}
	if getup.Ease(long, 4, fade) != getup.Ease(m, 4, fade) {
		t.Error("the long way round differs")
	}
}

func TestTickAllocatesNothing(t *testing.T) {
	b := newBody(t, &anim.Inertia{})
	b.rise(ragdoll.OnBack, 1)
	if n := testing.AllocsPerRun(100, func() {
		rd := b.doll()
		rd.State = ragdoll.Down
		b.tick()
		rd.State, rd.Ticks, rd.Length = ragdoll.Rising, 0, 1
		b.tick()
	}); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

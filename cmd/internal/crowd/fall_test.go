package crowd_test

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// stage is a floor with one of the people on it, who can fall: characters
// and ragdolls in one App, which know nothing of each other.
type stage struct {
	testing.TB
	game
	cast  *presence.Cast
	dolls *ragdoll.Dolls
	names []string
}

var victim = uuid.UUID{0xaa}

func newStage(t testing.TB, people *person.People, device core.Plugin, width, height uint32, more ...core.Plugin) *stage {
	t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range append(shapes.Assets(), people.Assets...) {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	// The joints that presence has are those that fall.
	bones := make([]ragdoll.Joint, len(people.Rig.Joints))
	st := &stage{TB: t, game: game{TB: t}}
	for i, j := range people.Rig.Joints {
		bones[i] = ragdoll.Joint{Name: j.Name, Parent: j.Parent, Rest: j.Rest}
		st.names = append(st.names, j.Name)
	}
	doll, err := ragdoll.Humanoid(bones)
	if err != nil {
		t.Fatal(err)
	}
	chars := people.Config()
	chars.World = "play"
	if len(more) > 0 {
		chars.AnimateAfter = []string{terrain.SystemGround}
		chars.DrawAfter = append(chars.DrawAfter, terrain.SystemDraw)
	}
	st.app = core.NewApp(append(more, device, render.NewPlugin(render.Config{}), store.NewPlugin(), physicsplugin.NewPlugin(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{World: "play", Width: width, Height: height}),
		presence.NewPlugin(chars), ragdoll.NewPlugin(ragdoll.Config{
			Dolls: map[string]ragdoll.Doll{"person": doll},
			Joints: func(w *core.World, root uuid.UUID, dst []world.Entity) []world.Entity {
				cast, _ := presence.Of(w)
				return cast.Joints(root, dst)
			},
			After: []string{presence.SystemPerform},
		}))...)
	if err := st.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := st.app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	st.app.Clock().SetPaused(true)
	if st.w, err = st.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay}); err != nil {
		t.Fatal(err)
	}
	st.s, _ = world.StoreOf(st.w)
	st.cast, _ = presence.Of(st.w)
	st.dolls, _ = ragdoll.Of(st.w)

	floor := st.spawn(uuid.UUID{1}, mgl32.Vec3{0, -.5, 0})
	add[physics.Collider](st, floor, physics.ColliderComponentID).HalfExtents = mgl32.Vec3{20, .5, 20}
	if err := tour.Daylight(st.s, uuid.UUID{2}); err != nil {
		t.Fatal(err)
	}
	root := st.spawn(victim, mgl32.Vec3{})
	body := add[physics.CharacterBody](st, root, physics.CharacterBodyComponentID)
	*body = physics.DefaultCharacterBody()
	add[ragdoll.Ragdoll](st, root, ragdoll.RagdollComponentID).Doll = core.MustText("person")
	ch := add[presence.Character](st, root, presence.CharacterComponentID)
	ch.Preset = core.MustText("ana")
	return st
}

func (st *stage) spawn(id uuid.UUID, at mgl32.Vec3) world.Entity {
	st.Helper()
	e, err := st.s.Spawn(id)
	if err != nil {
		st.Fatal(err)
	}
	x := add[world.Transform](st, e, world.TransformComponentID)
	*x = world.IdentityTransform()
	x.Position = at
	return e
}

func add[T any](st *stage, e world.Entity, id core.ComponentID) *T {
	st.Helper()
	c, err := st.s.Add(e, id)
	if err != nil {
		st.Fatal(err)
	}
	return c.(any).(*T)
}

// joint is where a joint is in the world, as it is drawn.
func (st *stage) joint(name string) world.GlobalTransform {
	st.Helper()
	for i, e := range st.cast.Joints(victim, nil) {
		if st.names[i] == name {
			g, ok := st.s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
			if !ok {
				st.Fatalf("joint %s is nowhere", name)
			}
			return *g
		}
	}
	st.Fatalf("no joint %s", name)
	return world.GlobalTransform{}
}

// A character of presence falls over, lies still and stands up again as it
// was.
func TestSomebodyFalls(t *testing.T) {
	people, err := everyone()
	if err != nil {
		t.Fatal(err)
	}
	var device core.Plugin = null.NewPlugin(null.Config{})
	out := os.Getenv("TROGON_CROWD_OUT") != ""
	if out {
		device = wgpu.NewPlugin(wgpu.Config{})
	}
	st := newStage(t, people, device, 960, 540)
	eye := mgl32.Vec3{2.6, 1.5, 2.6}
	cam := st.spawn(uuid.UUID{3}, eye)
	st.s.Get(cam, world.TransformComponentID).(*world.Transform).Rotation = testscene.LookRotation(eye, mgl32.Vec3{0, .6, -.4})
	*add[gfx.Camera](st, cam, gfx.CameraComponentID) = gfx.Camera{FovY: .8, Near: .1, Clear: mgl32.Vec4{.45, .62, .8, 1}}
	if out { // something to fall on
		e := st.spawn(uuid.UUID{4}, mgl32.Vec3{0, -.05, 0})
		st.s.Get(e, world.TransformComponentID).(*world.Transform).Scale = mgl32.Vec3{8, .1, 8}
		*add[gfx.MeshInstance](st, e, gfx.MeshInstanceComponentID) = gfx.MeshInstance{Mesh: uuid.UUID(shapes.MeshGUID(shapes.Cube)), Color: mgl32.Vec4{.35, .5, .3, 1}}
		for range 60 {
			st.tick()
			time.Sleep(10 * time.Millisecond)
		}
	}
	for range 5 {
		st.tick()
	}
	if err := st.dolls.Err(victim); err != nil {
		t.Fatal(err)
	}
	stood := map[string]world.GlobalTransform{}
	for _, n := range st.names {
		stood[n] = st.joint(n)
	}
	if err := st.dolls.Fall(victim, ragdoll.Blow{Impulse: mgl32.Vec3{0, 0, -70}, Point: mgl32.Vec3{0, 1.3, .1}}); err != nil {
		t.Fatal(err)
	}
	down := 0
	for ; !st.dolls.Asleep(victim); down++ {
		if st.tick(); out && down%12 == 0 {
			st.picture(fmt.Sprintf("fall%02d", down/12), 960, 540)
		}
		if down > 600 {
			t.Fatal("it does not come to rest")
		}
	}
	for _, n := range []string{"head", "chest", "hips", "hand.l", "hand.r"} {
		if y := st.joint(n).Position[1]; y < -.02 || y > .5 {
			t.Errorf("%s is at %.2f m after the fall", n, y)
		}
	}
	// Bones keep their length: what is drawn is a person still.
	for _, pair := range [][2]string{{"arm.l", "forearm.l"}, {"forearm.r", "hand.r"}, {"thigh.l", "shin.l"}, {"shin.r", "foot.r"}, {"neck", "head"}} {
		was := stood[pair[0]].Position.Sub(stood[pair[1]].Position).Len()
		is := st.joint(pair[0]).Position.Sub(st.joint(pair[1]).Position).Len()
		if d := is - was; d > .015 || d < -.015 {
			t.Errorf("%s to %s is %.3f m, was %.3f", pair[0], pair[1], is, was)
		}
	}
	lie, err := st.dolls.Rise(victim, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for k := range 70 {
		if st.tick(); out && k%12 == 0 {
			st.picture(fmt.Sprintf("rise%02d", k/12), 960, 540)
		}
	}
	root := st.s.Get(must(st.s.Lookup(victim)), world.TransformComponentID).(*world.Transform)
	for _, n := range st.names {
		want := world.Compose(world.GlobalTransform{Position: root.Position, Rotation: root.Rotation, Scale: mgl32.Vec3{1, 1, 1}},
			world.Transform{Position: stood[n].Position, Rotation: stood[n].Rotation, Scale: mgl32.Vec3{1, 1, 1}})
		if d := st.joint(n).Position.Sub(want.Position).Len(); d > .002 {
			t.Errorf("%s is %.3f m from where it stands", n, d)
		}
	}
	t.Logf("still after %d ticks, on its %s; stands at %.2f", down, lie, root.Position)
}

// One whose joints presence animates falls as well, and gets up into the
// pose of its clip without a jump. What is attached to a joint goes along.
// The ground of a world is made in the same part of the tick.
func TestAnimatedFalls(t *testing.T) {
	all, err := everyone()
	if err != nil {
		t.Fatal(err)
	}
	people := *all
	people.Rig.Slots = slices.Clone(people.Rig.Slots)
	for i := range people.Rig.Slots {
		if s := &people.Rig.Slots[i]; s.ID == "hair" {
			s.Attach = "head"
		}
	}
	people.Parts = slices.Clone(people.Parts)
	for i := range people.Parts {
		if p := &people.Parts[i]; p.Slot == "hair" {
			p.Skin = uuid.UUID{} // stiff, like a hat
		}
	}
	idle := &anim.Rig{Clips: []anim.Clip{{Name: "idle", Duration: 60, Loop: true}}, Tracks: [][]anim.Track{make([]anim.Track, len(people.Rig.Joints))}}
	for _, j := range people.Rig.Joints {
		l := anim.Local{Position: j.Rest.Position, Rotation: j.Rest.Rotation, Scale: j.Rest.Scale}
		if j.Name == "arm.l" {
			l.Rotation = l.Rotation.Mul(mgl32.QuatRotate(1, mgl32.Vec3{0, 0, 1}))
		}
		idle.Joints = append(idle.Joints, anim.Joint{Parent: j.Parent, Bind: l, InverseBind: j.InverseBind})
	}
	people.Rig.Motion = idle
	st := newStage(t, &people, null.NewPlugin(null.Config{}), 960, 540, terrain.NewPlugin(terrain.DefaultConfig()))
	for range 5 {
		st.tick()
	}
	where := func() []mgl32.Vec3 {
		var at []mgl32.Vec3
		for _, n := range st.names {
			at = append(at, st.joint(n).Position)
		}
		return at
	}
	stood := where()
	last := stood
	// step is a tick in which no joint may go further than most.
	step := func(most float32) {
		t.Helper()
		st.tick()
		now := where()
		for i := range now {
			if d := now[i].Sub(last[i]).Len(); d > most {
				t.Errorf("%s goes %.2f m in a tick", st.names[i], d)
			}
		}
		last = now
	}
	if err := st.dolls.Fall(victim, ragdoll.Blow{Impulse: mgl32.Vec3{0, 0, -70}, Point: mgl32.Vec3{0, 1.3, .1}}); err != nil {
		t.Fatal(err)
	}
	for k := 0; !st.dolls.Asleep(victim); k++ {
		if step(.2); k > 600 {
			t.Fatal("it does not come to rest")
		}
	}
	head := st.joint("head").Position
	if head[1] > .5 {
		t.Errorf("the head is at %.2f m after the fall", head[1])
	}
	hair, _ := st.s.Get(must(st.s.Lookup(presence.PartID(victim, person.RigID, "hair.ana"))), world.GlobalTransformComponentID).(*world.GlobalTransform)
	if d := hair.Position.Sub(head).Len(); d > .01 {
		t.Errorf("the hair is %.2f m from the head", d)
	}
	if _, err := st.dolls.Rise(victim, time.Second); err != nil {
		t.Fatal(err)
	}
	for range 70 {
		step(.1)
	}
	root := st.s.Get(must(st.s.Lookup(victim)), world.GlobalTransformComponentID).(*world.GlobalTransform)
	for i, n := range st.names {
		want := root.Position.Add(root.Rotation.Rotate(stood[i]))
		if d := last[i].Sub(want).Len(); d > .002 {
			t.Errorf("%s is %.3f m from where its clip has it", n, d)
		}
	}
	// And at once, in no time.
	if err := st.dolls.Fall(victim, ragdoll.Blow{}); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		step(.2)
	}
	if _, err := st.dolls.Rise(victim, 0); err != nil {
		t.Fatal(err)
	}
	st.tick()
	st.tick()
	if y := st.joint("head").Position[1]; y < stood[slices.Index(st.names, "head")][1]-.05 {
		t.Errorf("the head is at %.2f m once it is up", y)
	}
}

func must[T any](v T, ok bool) T {
	if !ok {
		panic("not there")
	}
	return v
}

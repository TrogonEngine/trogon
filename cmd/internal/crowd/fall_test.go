package crowd_test

import (
	"fmt"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	worldplugin "github.com/trogonengine/trogon/core/world"
	physicsplugin "github.com/trogonengine/trogon/physics"
	"github.com/trogonengine/trogon/physics/ragdoll"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/null"
	"github.com/trogonengine/trogon/render/scenerender"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/trogon/render/wgpu"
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

func newStage(t testing.TB, people *person.People, device core.Plugin, width, height uint32) *stage {
	t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range append(testscene.Assets(), people.Assets...) {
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
	st.app = core.NewApp(device, render.NewPlugin(render.Config{}), worldplugin.New(), physicsplugin.New(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.New(scenerender.Config{World: "play", Width: width, Height: height}),
		presence.New(chars), ragdoll.New(ragdoll.Config{
			Dolls: map[string]ragdoll.Doll{"person": doll},
			Joints: func(w *core.World, root uuid.UUID, dst []world.Entity) []world.Entity {
				cast, _ := presence.Of(w)
				return cast.Joints(root, dst)
			},
			After: []string{presence.SystemPerform},
		}))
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
		*add[gfx.MeshInstance](st, e, gfx.MeshInstanceComponentID) = gfx.MeshInstance{Mesh: uuid.UUID(testscene.MeshGUID(testscene.ShapeCube)), Color: mgl32.Vec4{.35, .5, .3, 1}}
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

func must[T any](v T, ok bool) T {
	if !ok {
		panic("not there")
	}
	return v
}

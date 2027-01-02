package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// startMeshPhysics is startPhysics with an asset registry serving src.
func startMeshPhysics(t *testing.T, src *assetsplugin.MemSource) *physicsWorld {
	t.Helper()
	app := core.NewApp(store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), physicsplugin.NewPlugin())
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
	sp, _ := physics.SpaceOf(w)
	return &physicsWorld{t: t, app: app, w: w, s: s, sp: sp, dt: 1 / float32(app.Clock().TickRate())}
}

// meshCollider makes e a static mesh collider of mesh g.
func (pw *physicsWorld) meshCollider(e world.Entity, g assets.GUID) {
	pw.t.Helper()
	c, err := pw.s.Add(e, physics.ColliderComponentID)
	if err != nil {
		pw.t.Fatal(err)
	}
	c.(*physics.Collider).Shape = physics.ShapeMesh
	c.(*physics.Collider).Mesh = g.UUID()
}

// waitLoaded ticks until no mesh collider is loading.
func (pw *physicsWorld) waitLoaded() {
	pw.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for pw.tick(); pw.sp.Loading() > 0; pw.tick() {
		if time.Now().After(deadline) {
			pw.t.Fatalf("%d mesh colliders still loading", pw.sp.Loading())
		}
		time.Sleep(time.Millisecond)
	}
}

// TestPhysicsMeshColliders stands a character on the test scene's floor
// quad and sphere as mesh colliders, the meshes the renderer draws.
func TestPhysicsMeshColliders(t *testing.T) {
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	pw := startMeshPhysics(t, src)
	floor := pw.entity(1, mgl32.Vec3{}, mgl32.QuatIdent(), mgl32.Vec3{9, 1, 7})
	pw.meshCollider(floor, shapes.MeshGUID(shapes.Floor))
	ball := pw.entity(2, mgl32.Vec3{3, 1, 0}, mgl32.QuatIdent(), mgl32.Vec3{1, 1, 1}) // radius 1, top at y = 2
	pw.meshCollider(ball, shapes.MeshGUID(shapes.Sphere))
	c := pw.character(3, mgl32.Vec3{0, 1, 0})
	d := pw.character(4, mgl32.Vec3{3, 4, 0})

	// While the meshes load, characters hold still.
	pw.tick()
	if pw.sp.Loading() > 0 && (pw.pos(c) != mgl32.Vec3{0, 1, 0}) {
		t.Errorf("a character moved while its level loaded: %v", pw.pos(c))
	}
	pw.waitLoaded()

	pw.walk(c, mgl32.Vec3{}, 60)
	pw.walk(d, mgl32.Vec3{}, 90)
	if p, b := pw.pos(c), pw.body(c); !approx(p[1], 0.005, 0.002) || !b.OnFloor || !approx(b.FloorNormal[1], 1, 1e-4) {
		t.Errorf("on the floor quad: feet at %v, on floor %v, normal %v", p, b.OnFloor, b.FloorNormal)
	}
	// The sphere's mesh is a polyhedron: its top is a little below 2.
	if p, b := pw.pos(d), pw.body(d); p[1] < 1.95 || p[1] > 2.01 || !b.OnFloor {
		t.Errorf("on top of the sphere: feet at %v, on floor %v", p, b.OnFloor)
	}
	if h, ok := pw.sp.RayCast(mgl32.Vec3{-2, 1, 0}, mgl32.Vec3{1, 0, 0}, 10, physics.AllLayers); !ok || h.Entity != id(3) {
		t.Errorf("a ray across hits the character first: %+v %v", h, ok)
	}
	if h, ok := pw.sp.RayCast(mgl32.Vec3{3, 1, -5}, mgl32.Vec3{0, 0, 1}, 10, physics.AllLayers); !ok || h.Entity != id(2) || !approx(h.Distance, 4, 0.02) {
		t.Errorf("a ray into the sphere's side: %+v %v", h, ok)
	}
}

// TestPhysicsBlenderLevel walks three characters through a level made in
// Blender (testdata/blender-level.py), baked, its nodes placed as entities
// with mesh colliders: a 30 degree ramp is climbed, a 60 degree one is not,
// stairs are climbed, and a one-sided wall stops all who reach it.
func TestPhysicsBlenderLevel(t *testing.T) {
	glb, err := os.ReadFile("testdata/blender-level.glb")
	if err != nil {
		t.Fatal(err)
	}
	in := bake.NewImportContext("levels/blender-level.glb", assets.NewGUID(), glb, nil, assets.Limits{},
		func(string) ([]byte, error) { return nil, os.ErrNotExist })
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	src := assetsplugin.NewMemSource()
	var model *assets.Model
	for _, o := range in.Outputs() {
		if err := src.Put(o.Data); err != nil {
			t.Fatal(err)
		}
		if o.Kind == assets.KindModel {
			_, a, err := assets.Decode(o.Data, assets.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			model = a.(*assets.Model)
		}
	}
	pw := startMeshPhysics(t, src)
	meshes := 0
	for i, n := range model.Nodes {
		rot := mgl32.Quat{W: n.Rotation[3], V: mgl32.Vec3{n.Rotation[0], n.Rotation[1], n.Rotation[2]}}
		e := pw.entity(100+i, n.Translation, rot, n.Scale)
		if n.Parent >= 0 {
			if _, err := pw.s.Add(e, world.ParentComponentID); err != nil {
				t.Fatal(err)
			}
			pw.s.Get(e, world.ParentComponentID).(*world.Parent).Entity = id(100 + int(n.Parent))
		}
		if !n.Mesh.IsZero() {
			pw.meshCollider(e, n.Mesh)
			meshes++
		}
	}
	if meshes != 5 {
		t.Fatalf("the level has %d meshes, want 5 (ground, two ramps, stairs, wall)", meshes)
	}
	lanes := [3]world.Entity{
		pw.character(1, mgl32.Vec3{0, 0.05, -2}), // the 30 degree ramp
		pw.character(2, mgl32.Vec3{0, 0.05, 0}),  // the stairs
		pw.character(3, mgl32.Vec3{0, 0.05, 2}),  // the 60 degree ramp
	}
	pw.waitLoaded()
	var top [3]float32
	for range 330 {
		for _, c := range lanes {
			b := pw.body(c)
			b.Velocity[0], b.Velocity[2] = 2, 0
			b.Velocity[1] -= 9.81 * pw.dt
		}
		pw.tick()
		for i, c := range lanes {
			top[i] = max(top[i], pw.pos(c)[1])
		}
	}
	const wallStop = 7 - 0.3 - 0.005
	ramp, stairs, steep := pw.pos(lanes[0]), pw.pos(lanes[1]), pw.pos(lanes[2])
	if top[0] < 2.2 || !approx(ramp[0], wallStop, 0.01) || !approx(ramp[1], 0.005, 0.01) {
		t.Errorf("30 degree lane: highest feet %v (want 2.3, the ramp's top), ended at %v (want the wall's foot, x = %v)", top[0], ramp, wallStop)
	}
	if !approx(top[1], 1.255, 0.01) || !approx(stairs[0], wallStop, 0.01) {
		t.Errorf("stairs lane: highest feet %v (want 1.25, the platform), ended at %v (want x = %v)", top[1], stairs, wallStop)
	}
	if top[2] > 0.06 || steep[0] > 2 {
		t.Errorf("60 degree lane: highest feet %v, ended at %v: the steep ramp was climbed", top[2], steep)
	}
	for i, c := range lanes {
		if !approx(pw.pos(c)[2], [3]float32{-2, 0, 2}[i], 0.05) {
			t.Errorf("lane %d drifted sideways: %v", i, pw.pos(c))
		}
	}
	// Walking on a mesh level allocates nothing either.
	if raceDetector {
		return
	}
	allocs := testing.AllocsPerRun(50, func() { pw.walk(lanes[0], mgl32.Vec3{-1, 0, 0}, 1) })
	if allocs != 0 {
		t.Errorf("a tick on the mesh level allocates %v times", allocs)
	}
}

func TestKinematicMesh(t *testing.T) {
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	pw := startMeshPhysics(t, src)
	floor := pw.entity(1, mgl32.Vec3{}, mgl32.QuatIdent(), mgl32.Vec3{4, 1, 4})
	pw.meshCollider(floor, shapes.MeshGUID(shapes.Floor))
	pw.s.Get(floor, physics.ColliderComponentID).(*physics.Collider).Motion = physics.MotionKinematic
	sensor := pw.box(2, mgl32.Vec3{0, .5, 0}, mgl32.Vec3{1, .2, 1}, mgl32.QuatIdent())
	pw.s.Get(sensor, physics.ColliderComponentID).(*physics.Collider).Trigger = true
	pw.waitLoaded()
	tr := pw.s.Get(floor, world.TransformComponentID).(*world.Transform)
	for i, phase := range []physics.TriggerPhase{physics.TriggerEnter, physics.TriggerStay, physics.TriggerExit} {
		tr.Position[1] = []float32{.45, .55, 1}[i]
		pw.tick()
		h, ok := pw.sp.SphereCast(mgl32.Vec3{0, 3, 0}, .25, mgl32.Vec3{0, -1, 0}, 5, 1)
		if !ok || h.Entity != id(1) || !approx(h.Distance, 2.75-tr.Position[1], .006) || !approx(h.Point[1], tr.Position[1], 1e-5) {
			t.Fatal(i, h)
		}
		if ev := pw.sp.Events(); len(ev) != 1 || ev[0].Phase != phase {
			t.Fatal("one event per mesh", ev)
		}
	}
}

// TestPhysicsReleasesMeshes destroys the only world with a mesh collider:
// the registry unloads the mesh.
func TestPhysicsReleasesMeshes(t *testing.T) {
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	pw := startMeshPhysics(t, src)
	reg, _ := pw.app.Resource[assets.Registry]()
	g := shapes.MeshGUID(shapes.Floor)
	pw.meshCollider(pw.entity(1, mgl32.Vec3{}, mgl32.QuatIdent(), mgl32.Vec3{1, 1, 1}), g)
	pw.waitLoaded()
	if _, ok := reg.Lookup(g); !ok {
		t.Fatal("the mesh is not loaded")
	}
	if err := pw.app.DestroyWorld(pw.w); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup(g); ok {
		t.Error("the mesh is still held")
	}
}

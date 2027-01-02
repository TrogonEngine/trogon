package physics_test

import (
	"fmt"
	"log"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// A frictionless crate slides downhill on the sloping face of a wedge.
func ExampleSetCompound() {
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
	defer app.Shutdown()
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		log.Fatal(err)
	}
	store, _ := world.StoreOf(w)
	space, _ := physics.SpaceOf(w)
	spawn := func(id uuid.UUID, pos, half mgl32.Vec3) world.Entity {
		e, err := store.Spawn(id)
		if err != nil {
			log.Fatal(err)
		}
		x, err := store.Add(e, world.TransformComponentID)
		if err != nil {
			log.Fatal(err)
		}
		x.(*world.Transform).Position = pos
		c, err := store.Add(e, physics.ColliderComponentID)
		if err != nil {
			log.Fatal(err)
		}
		c.(*physics.Collider).HalfExtents = half
		return e
	}
	wedge, err := physicsplugin.NewConvexHull([]mgl32.Vec3{
		{-2, -1, -1}, {2, -1, -1}, {2, 1, -1},
		{-2, -1, 1}, {2, -1, 1}, {2, 1, 1},
	})
	if err != nil {
		log.Fatal(err)
	}
	ramp := uuid.UUID{1}
	half, err := physicsplugin.SetCompound(space, ramp, physicsplugin.Compound{{Hull: wedge}})
	if err != nil {
		log.Fatal(err)
	}
	spawn(ramp, mgl32.Vec3{}, half)
	crate := spawn(uuid.UUID{2}, mgl32.Vec3{0, .5, 0}, mgl32.Vec3{.2, .2, .2})
	component, err := store.Add(crate, physics.RigidBodyComponentID)
	if err != nil {
		log.Fatal(err)
	}
	b := component.(*physics.RigidBody)
	b.Friction, b.LockRotation = 0, physics.LockX|physics.LockY|physics.LockZ
	for range 36 {
		app.Clock().RequestTicks(1)
		if err := app.Frame(time.Millisecond); err != nil {
			log.Fatal(err)
		}
	}
	p := store.Get(crate, world.TransformComponentID).(*world.Transform).Position
	fmt.Println("slid downhill", p[0] < -.3)
	// Output: slid downhill true
}

// Check where a pair of wedge-shaped runners can be placed on terrain.
func ExampleCompound_Overlap() {
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
	defer app.Shutdown()
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		log.Fatal(err)
	}
	space, _ := physics.SpaceOf(w)
	err = space.SetGround(uuid.UUID{1}, physics.Ground{
		Origin: mgl32.Vec3{-2, 0, -2}, Spacing: 4, Width: 2, Depth: 2,
		Heights: []float32{0, 0, 0, 0}, Layer: 1,
	})
	if err != nil {
		log.Fatal(err)
	}

	runner, err := physicsplugin.NewConvexHull([]mgl32.Vec3{
		{-.1, 0, -1}, {-.1, 0, 1}, {-.1, .3, 1},
		{.1, 0, -1}, {.1, 0, 1}, {.1, .3, 1},
	})
	if err != nil {
		log.Fatal(err)
	}
	sled := physicsplugin.Compound{
		{Hull: runner, Position: mgl32.Vec3{-.6, 0, 0}},
		{Hull: runner, Position: mgl32.Vec3{.6, 0, 0}},
	}
	for _, height := range []float32{0, -.1} {
		hits, err := sled.Overlap(space, mgl32.Vec3{0, height, 0}, mgl32.QuatIdent(), physics.Filter{Mask: 1}, nil)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(len(hits))
	}
	// Output:
	// 0
	// 1
}

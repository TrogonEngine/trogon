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

// A crate, an entity with a Collider and a RigidBody, falls on a floor.
func Example() {
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
	defer app.Shutdown()
	app.Clock().SetPaused(true) // this example asks for its ticks
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		log.Fatal(err)
	}
	store, _ := world.StoreOf(w)
	space, _ := physics.SpaceOf(w)

	solid := func(id uuid.UUID, pos, half mgl32.Vec3) world.Entity {
		e, err := store.Spawn(id)
		if err != nil {
			log.Fatal(err)
		}
		x, _ := store.Add(e, world.TransformComponentID)
		*x.(*world.Transform) = world.Transform{Position: pos, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
		c, _ := store.Add(e, physics.ColliderComponentID)
		c.(*physics.Collider).HalfExtents = half
		return e
	}
	solid(uuid.UUID{1}, mgl32.Vec3{0, -0.5, 0}, mgl32.Vec3{10, 0.5, 10})
	crate := solid(uuid.UUID{2}, mgl32.Vec3{0, 3, 0}, mgl32.Vec3{0.5, 0.5, 0.5})
	b, _ := store.Add(crate, physics.RigidBodyComponentID)
	b.(*physics.RigidBody).Mass = 20

	for range 180 {
		app.Clock().RequestTicks(1)
		if err := app.Frame(time.Millisecond); err != nil {
			log.Fatal(err)
		}
		for _, c := range space.Contacts() {
			if c.Phase == physics.TriggerEnter {
				fmt.Println("landed")
			}
		}
	}
	x := store.Get(crate, world.TransformComponentID).(*world.Transform)
	fmt.Printf("%.1f m up, asleep: %v\n", x.Position[1], store.Get(crate, physics.RigidBodyComponentID).(*physics.RigidBody).Sleeping)
	// Output:
	// landed
	// 0.5 m up, asleep: true
}

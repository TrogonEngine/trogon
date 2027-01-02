package physics_test

import (
	"fmt"
	"log"
	"math"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// A motor opens a door to its stop, and a lamp hangs from a chain until it
// gets too heavy.
func Example_joints() {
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

	// body makes a box, joined to the entity other, or to the world, where
	// the two are now.
	body := func(id uuid.UUID, pos, half mgl32.Vec3, mass float32, other uuid.UUID, j physics.Joint) world.Entity {
		e, err := store.Spawn(id)
		if err != nil {
			log.Fatal(err)
		}
		x, _ := store.Add(e, world.TransformComponentID)
		*x.(*world.Transform) = world.Transform{Position: pos, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
		c, _ := store.Add(e, physics.ColliderComponentID)
		c.(*physics.Collider).HalfExtents = half
		b, _ := store.Add(e, physics.RigidBodyComponentID)
		b.(*physics.RigidBody).Mass = mass
		to := world.IdentityGlobal()
		if o, ok := store.Lookup(other); ok {
			to, _ = world.WorldTransform(store, o)
		}
		self, _ := world.WorldTransform(store, e)
		j.Other = other
		if err := j.Attach(self, to); err != nil {
			log.Fatal(err)
		}
		at, _ := store.Add(e, physics.JointComponentID)
		*at.(*physics.Joint) = j
		return e
	}
	run := func(ticks int) {
		for range ticks {
			app.Clock().RequestTicks(1)
			if err := app.Frame(time.Millisecond); err != nil {
				log.Fatal(err)
			}
			for _, b := range space.Breaks() {
				fmt.Printf("link %d broke\n", b.Joint[0])
			}
		}
	}

	hinge := physics.DefaultJoint()
	hinge.Kind, hinge.Anchor, hinge.Axis = physics.JointHinge, mgl32.Vec3{-0.5, 0, 0}, mgl32.Vec3{0, 1, 0}
	hinge.Limited, hinge.Min, hinge.Max = true, 0, mgl32.DegToRad(90)
	hinge.Motor, hinge.Target, hinge.MaxForce = physics.MotorSpeed, 1.5, 40 // rad/s, N·m
	door := body(uuid.UUID{1}, mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0.5, 1, 0.03}, 25, uuid.UUID{}, hinge)

	link := physics.DefaultJoint()
	link.Kind, link.Anchor = physics.JointBall, mgl32.Vec3{0, 0.1, 0}
	link.BreakForce = 80 // N, the hook in the ceiling; the links hold anything
	var above uuid.UUID
	for i := range 5 {
		id := uuid.UUID{byte(10 + i)}
		body(id, mgl32.Vec3{3, 2.9 - 0.2*float32(i), 0}, mgl32.Vec3{0.02, 0.1, 0.02}, 0.2, above, link)
		above, link.BreakForce = id, 0
	}
	lamp := body(uuid.UUID{20}, mgl32.Vec3{3, 1.9, 0}, mgl32.Vec3{0.1, 0.1, 0.1}, 3, above, link)

	run(180)
	q := store.Get(door, world.TransformComponentID).(*world.Transform).Rotation
	fmt.Printf("door open by %.0f degrees\n", mgl32.RadToDeg(2*float32(math.Atan2(float64(q.V[1]), float64(q.W)))))
	fmt.Printf("lamp at %.1f m\n", store.Get(lamp, world.TransformComponentID).(*world.Transform).Position[1])
	store.Get(lamp, physics.RigidBodyComponentID).(*physics.RigidBody).Mass = 10
	run(60)
	// Output:
	// door open by 90 degrees
	// lamp at 1.9 m
	// link 10 broke
}

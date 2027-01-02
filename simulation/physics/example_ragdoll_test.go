package physics_test

import (
	"errors"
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
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// A guard is hit, falls over, and gets up again.
func Example_ragdoll() {
	// The skeleton as it is at rest, parents first.
	var joints []ragdoll.Joint
	joint := func(name string, parent int, x, y float32) {
		joints = append(joints, ragdoll.Joint{Name: name, Parent: parent,
			Rest: world.Transform{Position: mgl32.Vec3{x, y, 0}, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}})
	}
	joint("Hips", -1, 0, 0.95)
	joint("Spine", 0, 0, 0.12)
	joint("Chest", 1, 0, 0.2)
	joint("Head", 2, 0, 0.3)
	for i, side := range []string{"Left", "Right"} {
		out, at := float32(1-2*i), len(joints)
		joint(side+"Arm", 2, out*0.2, 0.15)
		joint(side+"ForeArm", at, out*0.28, 0)
		joint(side+"UpLeg", 0, out*0.1, -0.05)
		joint(side+"Leg", at+2, 0, -0.42)
		joint(side+"Foot", at+3, 0, -0.4)
	}
	person, err := ragdoll.Humanoid(joints)
	if err != nil {
		log.Fatal(err)
	}

	// The joints of a character, here by IDs that go on from its own.
	jointID := func(root uuid.UUID, i int) uuid.UUID { root[15] = byte(i + 1); return root }
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin(), ragdoll.NewPlugin(ragdoll.Config{
		Dolls: map[string]ragdoll.Doll{"person": person},
		Joints: func(w *core.World, root uuid.UUID, dst []world.Entity) []world.Entity {
			store, _ := world.StoreOf(w)
			for i := range joints {
				e, _ := store.Lookup(jointID(root, i))
				dst = append(dst, e)
			}
			return dst
		},
	}))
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
	spawn := func(id uuid.UUID, at world.Transform) world.Entity {
		e, err := store.Spawn(id)
		if err != nil {
			log.Fatal(err)
		}
		x, _ := store.Add(e, world.TransformComponentID)
		*x.(*world.Transform) = at
		return e
	}
	place := world.Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}

	place.Position = mgl32.Vec3{0, -0.5, 0}
	floor, _ := store.Add(spawn(uuid.UUID{1}, place), physics.ColliderComponentID)
	floor.(*physics.Collider).HalfExtents = mgl32.Vec3{20, 0.5, 20}

	guard := uuid.UUID{2}
	place.Position = mgl32.Vec3{}
	root := spawn(guard, place)
	_, _ = store.Add(root, physics.CharacterBodyComponentID)
	doll, _ := store.Add(root, ragdoll.RagdollComponentID)
	doll.(*ragdoll.Ragdoll).Doll = core.MustText("person")
	for i, j := range joints {
		up, _ := store.Add(spawn(jointID(guard, i), j.Rest), world.ParentComponentID)
		if up.(*world.Parent).Entity = guard; j.Parent >= 0 {
			up.(*world.Parent).Entity = jointID(guard, j.Parent)
		}
	}
	run := func(ticks int) {
		for range ticks {
			app.Clock().RequestTicks(1)
			if err := app.Frame(time.Millisecond); err != nil {
				log.Fatal(err)
			}
		}
	}
	run(2)

	dolls, _ := ragdoll.Of(w)
	if err := dolls.Fall(guard, ragdoll.Blow{Impulse: mgl32.Vec3{0, 0, -60}, Point: mgl32.Vec3{0, 1.3, 0.1}}); err != nil {
		log.Fatal(err)
	}
	for !dolls.Asleep(guard) {
		run(1)
	}
	head, _ := store.Lookup(jointID(guard, 3))
	at, _ := world.WorldTransform(store, head)
	fmt.Println("head on the floor:", at.Position[1] < 0.3)

	lie, err := dolls.Rise(guard, time.Second/2)
	if errors.Is(err, ragdoll.ErrNoRoom) {
		fmt.Println("it stays down") // ask again later
	} else if err != nil {
		log.Fatal(err)
	}
	fmt.Println("gets up from its", lie)
	run(32)
	at, _ = world.WorldTransform(store, head)
	fmt.Printf("head at %.1f m\n", at.Position[1])
	// Output:
	// head on the floor: true
	// gets up from its back
	// head at 1.6 m
}

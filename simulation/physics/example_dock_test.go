package physics_test

import (
	"fmt"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/simulation/physics/rigid"
)

// A cart hits a breakable load near the end of a pier. Apply controls
// before each tick, then consume the contacts before the next tick.
func Example_dock() {
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	must(app.Start())
	defer app.Shutdown()
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "dock", Mode: core.WorldPlay})
	must(err)
	store, _ := world.StoreOf(w)
	space, _ := physics.SpaceOf(w)
	box := func(key byte, pos, half mgl32.Vec3, mass float32) world.Entity {
		e, err := store.Spawn(uuid.UUID{key})
		must(err)
		x, err := store.Add(e, world.TransformComponentID)
		must(err)
		*x.(*world.Transform) = world.Transform{Position: pos, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
		c, err := store.Add(e, physics.ColliderComponentID)
		must(err)
		collider := c.(*physics.Collider)
		collider.HalfExtents = half
		collider.Layer = 1 // wheel ray mask
		if mass > 0 {
			collider.Layer = 2
			b, err := store.Add(e, physics.RigidBodyComponentID)
			must(err)
			b.(*physics.RigidBody).Mass = mass
		}
		return e
	}
	box(1, mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{4, .5, 12}, 0)
	cart := box(2, mgl32.Vec3{0, .8, 0}, mgl32.Vec3{.85, .2, 1.5}, 920)
	load := box(3, mgl32.Vec3{0, .5, -10}, mgl32.Vec3{.9, .5, .48}, 60)
	var wheels []rigid.Wheel
	for _, x := range []float32{-.75, .75} {
		for _, z := range []float32{-1.1, 1.1} {
			wheels = append(wheels, rigid.Wheel{Mount: mgl32.Vec3{x, 0, z}, Radius: .31, Travel: .44, Spring: 26000, Damper: 3500, Grip: .93, Steer: z < 0, Powered: true})
		}
	}
	contacts := make([]rigid.WheelContact, len(wheels))
	pieces := []uuid.UUID{{4}, {5}, {6}}
	water := func(x, z float32) (float32, bool) { return -1, z < -12 }
	floats := []rigid.Pontoon{{Center: mgl32.Vec3{0, -.18, 0}, Height: .6, Volume: .055}}
	broken := false
	wet := false
	for range 360 {
		body, err := rigid.Read(store, cart)
		must(err)
		controls := rigid.Controls{Drive: 870}
		if broken {
			controls = rigid.Controls{Brake: 2400}
			for _, id := range pieces {
				part, _ := store.Lookup(id)
				debris, err := rigid.Read(store, part)
				must(err)
				p := debris.Transform.Position
				if h, ok := water(p[0], p[2]); ok && p[1] < h {
					wet = true
				}
				must(debris.Float(space, floats, water, mgl32.Vec3{.2, 0, 0}, 1000, 110))
			}
		}
		must(body.Drive(space, wheels, controls, 1, 1.0/60, contacts))
		app.Clock().RequestTicks(1)
		must(app.Frame(time.Millisecond))
		if !broken {
			broken, err = rigid.BreakBox(store, load, space.Contacts(), 75, 0, pieces)
			must(err)
		}
	}
	fmt.Println("Load broke", broken)
	fmt.Println("Debris reached water", wet)
	// Output:
	// Load broke true
	// Debris reached water true
}

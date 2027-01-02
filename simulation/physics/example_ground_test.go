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

// Two grounds side by side make a slope, and a character walks up it from
// one to the other.
func Example_terrain() {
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

	// Level up to x = 4, then a quarter of a metre up for each along.
	for chunk := range 2 {
		g := physics.Ground{Origin: mgl32.Vec3{float32(chunk) * 8, 0, -4}, Spacing: 1, Width: 9, Depth: 9, Layer: 2}
		for range g.Depth {
			for i := range g.Width {
				g.Heights = append(g.Heights, max(0, g.Origin[0]+float32(i)-4)/4)
			}
		}
		if err := space.SetGround(uuid.UUID{0xc0, byte(chunk)}, g); err != nil {
			log.Fatal(err)
		}
	}

	hero, err := store.Spawn(uuid.UUID{1})
	if err != nil {
		log.Fatal(err)
	}
	x, _ := store.Add(hero, world.TransformComponentID)
	*x.(*world.Transform) = world.Transform{Position: mgl32.Vec3{2, 0.1, 0}, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
	if _, err := store.Add(hero, physics.CharacterBodyComponentID); err != nil {
		log.Fatal(err)
	}
	for range 180 { // 3 s at 60 ticks a second
		b := store.Get(hero, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		b.Velocity = mgl32.Vec3{3, b.Velocity[1] - 9.81/60, 0}
		app.Clock().RequestTicks(1)
		if err := app.Frame(time.Millisecond); err != nil {
			log.Fatal(err)
		}
	}
	b := store.Get(hero, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	at := store.Get(hero, world.TransformComponentID).(*world.Transform).Position
	below, _ := space.RayCast(at.Add(mgl32.Vec3{0, 1, 0}), mgl32.Vec3{0, -1, 0}, 2, 2) // not the hero, on layer 1
	fmt.Printf("at %.1f m along, %.2f m up, on a slope of %.0f degrees\n", at[0], below.Point[1], mgl32.RadToDeg(float32(math.Acos(float64(b.FloorNormal[1])))))
	// Output:
	// at 11.0 m along, 1.75 m up, on a slope of 14 degrees
}

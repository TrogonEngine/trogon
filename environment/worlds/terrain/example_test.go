package terrain_test

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A game asks for a terrain with one component and puts its player at the
// hub of the roads. This one is headless; with physics and a renderer in
// the App the same code has ground to stand on and to see.
func Example() {
	app := core.NewApp(store.NewPlugin(), terrain.NewPlugin(terrain.DefaultConfig()))
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		panic(err)
	}
	s, _ := world.StoreOf(w)
	land, err := s.Spawn(uuid.UUID{1})
	if err != nil {
		panic(err)
	}
	if _, err := s.Add(land, terrain.TerrainComponentID); err != nil { // the default terrain
		panic(err)
	}

	m, _ := terrain.Of(w)
	roads, ok := m.Network()
	if !ok {
		panic(m.Err())
	}
	for _, l := range roads.Landmarks {
		if l.Name == worlds.HubName {
			x, z := float32(l.Cell.X), float32(l.Cell.Z)
			h, _ := m.Height(x, z)
			b, _ := m.Biome(x, z)
			fmt.Printf("the player starts at %v, %.2f, %v on a %s\n", x, h, z, b)
		}
	}
	// Output: the player starts at 18, 2.18, -38 on a path
}

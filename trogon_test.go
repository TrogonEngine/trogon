package trogon_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/navigation"
	"github.com/trogonengine/trogon/testing/playtest"
)

func TestSimulationHost(t *testing.T) {
	app := trogon.NewSimulation()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if !app.HasCapability(world.Capability) {
		t.Error("world unavailable")
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

// A walk animation's end marker must agree with the navigation route.
func ExampleNewSimulation() {
	app := trogon.NewSimulation()
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()
	grid, err := nav.Bake(5, 1, 0, nil)
	if err != nil {
		panic(err)
	}
	route := grid.Find(nav.Cell{}, nav.Cell{X: 4})
	steps := route.Cells[len(route.Cells)-1].X - route.Cells[0].X
	clips := []anim.Clip{{Name: "walk", Duration: 4, Events: []anim.Marker{{Tick: 4, ID: 1}}}}
	var clock anim.Clock
	result := playtest.Case{Name: "walk", Failure: "missing arrival marker"}
	for i := range steps {
		result.Tick++
		result.Step = i + 1
		clock.Advance(clips, 0, uint32(anim.One), func(id uint16) {
			if id == 1 && i+1 == steps {
				result.Failure = ""
				result.Action = "arrived"
			}
		})
	}
	fmt.Println(result.Evidence())
	// Output: {"name":"walk","seed":0,"tick":4,"step":4,"action":"arrived"}
}

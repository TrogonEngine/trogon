package main

import (
	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/cmd/newgame/template/game"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"testing"
)

// Build the real view schedule alongside physics without creating a GPU device.
type scheduleView struct{ *view }

func (*scheduleView) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (*scheduleView) Init(*core.App) error        { return nil }

func TestViewAndPhysicsOrder(t *testing.T) {
	g := new(game.Game)
	app := trogon.NewSimulation(g, &scheduleView{&view{game: g}})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

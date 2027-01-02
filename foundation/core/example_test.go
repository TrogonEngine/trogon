package core_test

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
)

type counter struct {
	core.BasePlugin
	ticks int
}

func (*counter) ID() string { return "example.counter" }

func (c *counter) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "example.count",
		Run:  func(*core.SystemCtx) { c.ticks++ },
	})
}

func ExampleClock_RequestTicks() {
	c := new(counter)
	app := core.NewApp(c)
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()

	clock := app.Clock()
	clock.SetPaused(true)
	clock.RequestTicks(6)
	for clock.RequestedTicks() > 0 {
		if err := app.Frame(0); err != nil {
			panic(err)
		}
		fmt.Println(c.ticks, "ticks run,", clock.RequestedTicks(), "pending")
	}
	// Output:
	// 4 ticks run, 2 pending
	// 6 ticks run, 0 pending
}

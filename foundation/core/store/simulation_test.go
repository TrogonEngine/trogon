package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestSimulationRegistry(t *testing.T) {
	var play core.SchemaRegistry
	for _, ct := range cw.EngineTypes() {
		if ct.ID() != cw.SiblingOrderComponentID {
			if err := play.Register(*ct.Schema()); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, simulation := range []bool{true, false} {
		p := store.NewPlugin()
		if simulation {
			p = store.NewSimulation()
		}
		app := core.NewApp(p)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		types := app.MustResource[*cw.Types]()
		_, column := types.ByID(cw.SiblingOrderComponentID)
		_, registered := app.Schemas().Component(cw.SiblingOrderComponentID)
		if column == simulation || column != registered || (app.Schemas().Hash() == play.Hash()) != simulation {
			t.Fatalf("simulation=%t column=%t registered=%t schema=%016x", simulation, column, registered, app.Schemas().Hash())
		}
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}
}

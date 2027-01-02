package headless

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

func TestOnDemand(t *testing.T) {
	src := assets.NewMemSource()
	for _, mesh := range shapes.Assets() {
		if err := src.Put(mesh); err != nil {
			t.Fatal(err)
		}
	}
	scene := scenerender.NewPlugin(scenerender.Config{OnDemand: true, Width: 320, Height: 180})
	app := core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{NoBackgroundPrewarm: true}), store.NewPlugin(), assets.NewPlugin(assets.Config{Source: src}), scene)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:test", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := world.StoreOf(w)
	if err := testscene.Spawn(store); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	if scene.Extractions() != 0 || app.MustResource[gfx.Renderer]().Stats().Frames != 0 {
		t.Fatal("drew without a request")
	}
	var packet gfx.FramePacket
	pending, err := scene.ExtractWorld(w, &packet)
	if err != nil || pending+len(packet.Instances) == 0 {
		t.Fatal("explicit extraction failed", pending, err)
	}
}

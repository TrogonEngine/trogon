package headless

import (
	"fmt"
	"slices"
	"time"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

func memorySource(meshes [][]byte) (assets.Source, error) {
	src := assets.NewMemSource()
	for _, b := range meshes {
		if err := src.Put(b); err != nil {
			return nil, err
		}
	}
	return src, nil
}

// WorldPlugins returns the plugins the world scene adds to the App: the
// world store, an asset registry serving the test scene's meshes, and the
// scene renderer that extracts the world into frame packets.
func WorldPlugins(o Options) ([]core.Plugin, error) {
	meshes := o.WorldAssets
	if meshes == nil {
		meshes = shapes.Assets()
	}
	src, err := memorySource(meshes)
	if err != nil {
		return nil, err
	}
	return []core.Plugin{
		store.NewPlugin(),
		assets.NewPlugin(assets.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{Width: uint32(o.Width), Height: uint32(o.Height)}),
	}, nil
}

// worldScene spawns the test scene into an edit world and runs frames
// until the scene renderer has extracted every object, with its mesh
// loaded and uploaded, and the camera and sun. It returns a copy of that
// packet: the view, the sun and the instances all come from the world.
func worldScene(app *core.App, _ *render.Renderer, _, _ uint32) (*gfx.FramePacket, error) {
	wd, err := app.CreateWorld(core.WorldConfig{Name: "edit:testscene", Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	s, ok := world.StoreOf(wd)
	if !ok {
		return nil, fmt.Errorf("world %q has no store", wd.Name())
	}
	if err := testscene.Spawn(s); err != nil {
		return nil, err
	}
	want := len(testscene.Placements())
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err := app.Frame(time.Second / 60); err != nil {
			return nil, err
		}
		if pk, ok := app.MustResource[*gfx.Packets]().Front(); ok && len(pk.Instances) == want && len(pk.Views) == 1 {
			return &gfx.FramePacket{
				Frame:     1,
				Sun:       pk.Sun,
				Instances: slices.Clone(pk.Instances),
				Views:     slices.Clone(pk.Views),
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the scene renderer did not draw all %d objects in time", want)
		}
		time.Sleep(time.Millisecond) // the meshes load in the background
	}
}

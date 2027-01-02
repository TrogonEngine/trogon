package main

import (
	"context"
	"fmt"
	"time"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/window"
)

const windowTitle = "Trogon platforms"

// runWindow runs the same world and plugins as the PNG, live: the window
// plugin drives the frames, the clock ticks the play world 60 times a
// second, and the scene renderer draws it into the window, blending each
// platform between its last two ticks. Call it on the main goroutine,
// locked to the main OS thread.
func runWindow(limit time.Duration) error {
	src := assets.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			return err
		}
	}
	win := window.NewPlugin(window.Config{Title: windowTitle, Width: 960, Height: 540})
	stops, plugins := gameplay()
	st := &stage{stops: stops}
	app := core.NewApp(append([]core.Plugin{
		win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{AntiAliasing: render.AAAuto}),
		store.NewPlugin(), assets.NewPlugin(assets.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{Surface: true, World: worldName}), st,
	}, plugins...)...)
	if limit > 0 {
		time.AfterFunc(limit, app.RequestQuit)
	}
	// Drive starts the App once the window has a GPU device, and shuts it
	// down when the window closes.
	err := win.Drive(context.Background(), app)
	s := win.Stats()
	fmt.Printf("window closed after %d ticks and %d frames drawn: %d platforms, %d arrivals\n",
		app.Clock().Tick(), s.Images, len(tracks()), stops.Total())
	if fb := win.FellBack(); fb != nil {
		fmt.Println("drew on the CPU:", fb)
	}
	return err
}

// stage is the window's side of the example: it spawns the scene when the
// App starts and reports arrivals in the title bar and on standard output.
type stage struct {
	core.BasePlugin
	stops *Stops
	seen  int // arrivals already reported
}

func (*stage) ID() string { return "example.platforms.stage" }

func (*stage) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer, platform.CapWindow, world.Capability, CapPlatforms}
}

func (s *stage) Build(app *core.App) error {
	return app.AddSystem(core.Update, core.System{
		Name:     "example.platforms.report",
		ReadsRes: core.Types(core.T[platform.Window]()),
		Run: func(ctx *core.SystemCtx) {
			if n := s.stops.Total(); n != s.seen {
				s.seen = n
				fmt.Printf("tick %d: %d arrivals\n", ctx.Time().Tick, n)
				ctx.MustResource[platform.Window]().SetTitle(fmt.Sprintf("%s: %d arrivals", windowTitle, n))
			}
		},
	})
}

// Init spawns the scene. The play world has no global transforms before its
// first tick, so the first frame or two draw an empty sky; the loop ticks it
// from then on. The pipelines are built here so those frames compile nothing.
func (s *stage) Init(app *core.App) error {
	if err := spawn(app); err != nil {
		return err
	}
	dev, ok := app.MustResource[gfx.Device]().(gfx.SurfaceDevice)
	if !ok {
		return fmt.Errorf("the device cannot draw into a window")
	}
	if r, ok := app.MustResource[gfx.Renderer]().(*render.Renderer); ok {
		return r.PrewarmBuiltins(dev.SurfaceFormat())
	}
	return nil
}

// Command platforms runs two Go plugins inside the engine and renders the
// result. One plugin moves platforms on the fixed tick, the other reacts to
// their events. Run it with -ticks 1 and again without to see the change,
// or with -window to watch it live. With -listen it reports what a scenario
// sounds like, and "platforms host" serves that to agents.
package main

import (
	"flag"
	"fmt"
	"image/png"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	"github.com/trogonengine/trogon/testing/headless"
)

func main() {
	// The window's loop needs the main OS thread; macOS requires it. Only
	// cmd/ may declare func init, so lock here, before anything else runs.
	runtime.LockOSThread()
	if len(os.Args) > 1 && os.Args[1] == "host" {
		if err := host(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	scenario := flag.String("listen", "", "run this scenario file without a window or sound card and print what could be heard, as JSON")
	out := flag.String("out", "platforms.png", "output PNG path")
	ticks := flag.Int("ticks", 90, "simulation ticks to run before the frame, at least 1")
	backend := flag.String("backend", string(gfx.BackendSoftware), "software, vulkan, dx12, metal or gles")
	window := flag.Bool("window", false, "open a window and run the scene live instead of writing a PNG; -out, -ticks and -backend do not apply")
	seconds := flag.Float64("seconds", 0, "with -window: quit after this many seconds (0: run until the window is closed)")
	flag.Parse()
	var err error
	if *scenario != "" {
		err = printReport(*scenario, os.Stdout)
	} else if *window {
		err = runWindow(time.Duration(*seconds * float64(time.Second)))
	} else {
		err = run(*out, max(*ticks, 1), gfx.Backend(*backend))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// tracks lifts the sphere and slides the nearest row of cubes outward.
func tracks() []Track {
	var out []Track
	for i, p := range testscene.Placements() {
		switch {
		case p.Shape == shapes.Sphere:
			out = append(out, Track{Entity: testscene.EntityID(i), From: p.Position, To: p.Position.Add(mgl32.Vec3{0, 3, 0}), Ticks: 30})
		case p.Shape == shapes.Cube && p.Position[2] > 3:
			out = append(out, Track{Entity: testscene.EntityID(i), From: p.Position, To: p.Position.Add(mgl32.Vec3{0, 0, 2.5}), Ticks: 90})
		}
	}
	return out
}

// worldName is the play world both the PNG and the window run.
const worldName = "play:platforms"

// gameplay returns the two plugins of the example, the same for the PNG and
// for the window.
func gameplay() (*Stops, []core.Plugin) {
	stops := &Stops{}
	return stops, []core.Plugin{&Platforms{Tracks: tracks()}, stops}
}

// spawn creates the play world, where gameplay systems run, and puts the
// test scene in it.
func spawn(app *core.App) error {
	w, err := app.CreateWorld(core.WorldConfig{Name: worldName, Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	s, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("world %q has no store", w.Name())
	}
	return testscene.Spawn(s)
}

func run(out string, ticks int, backend gfx.Backend) error {
	stops, plugins := gameplay()
	res, err := headless.RenderScene(headless.Options{
		Backend: backend, Width: 480, Height: 270,
		WorldAssets: shapes.Assets(),
		Plugins:     plugins,
		Build:       scene(ticks),
	})
	if err != nil {
		return err
	}
	if res.Shutdown != nil {
		return res.Shutdown
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := png.Encode(f, res.Image); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Printf("wrote %s after %d ticks: %d platforms, %d arrivals\n", out, ticks, len(tracks()), stops.Total())
	return nil
}

// scene spawns the test scene, steps it and returns what the scene renderer
// extracted.
func scene(ticks int) headless.Scene {
	return func(app *core.App, _ *render.Renderer, _, _ uint32) (*gfx.FramePacket, error) {
		if err := spawn(app); err != nil {
			return nil, err
		}
		// A play world has no global transforms before its first tick, and
		// meshes load in the background. Tick once, then draw without
		// ticking until every object is in the packet.
		packets := app.MustResource[*gfx.Packets]()
		want := len(testscene.Placements())
		// The update half alone ticks and extracts. Skipping the draw half
		// matters on the software backend, where a frame takes seconds.
		tick := func() error {
			app.Clock().RequestTicks(1)
			return app.FrameUpdate(0)
		}
		if err := tick(); err != nil {
			return nil, err
		}
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
			if pk, ok := packets.Front(); ok && len(pk.Instances) == want && len(pk.Views) == 1 {
				break
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("the scene renderer did not draw all %d objects in time", want)
			}
			if err := app.FrameUpdate(0); err != nil {
				return nil, err
			}
		}
		for range ticks - 1 {
			if err := tick(); err != nil {
				return nil, err
			}
		}
		pk, _ := packets.Front()
		return &gfx.FramePacket{Frame: 1, Sun: pk.Sun, Instances: slices.Clone(pk.Instances), Views: slices.Clone(pk.Views)}, nil
	}
}

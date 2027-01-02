// Command window opens a resizable window and draws the engine's test scene
// in it, with one cube orbiting the sphere. The scene lives in a world
// store, its meshes come from the asset registry, and plugins/scenerender
// draws it. The cube moves in FixedUpdate,
// once per tick, and is drawn interpolated between its last two poses by
// the clock's alpha, so its motion is smooth at any frame rate.
//
//	window              run until the window is closed
//	window -walk        play: walk a character round the scene (see
//	                    cmd/internal/walk for the controls)
//	window -tour        watch a character walk over generated terrain from
//	                    the hub of the roads to every landmark (see
//	                    cmd/internal/tour); -seed picks the world. With -ci
//	                    it quits at the last one and prints the state hash,
//	                    the same as that of every other run of the seed
//	window -crowd       watch a hundred people walk the roads of that
//	                    terrain, one of whom stops after ten seconds, turns
//	                    to the camera and speaks in a close-up, with sound
//	                    where there is a device (see cmd/internal/crowd).
//	                    -crowd-size 200 doubles the population, if the
//	                    roads of this seed have room for that many.
//	                    -seed picks the world. With -ci it quits some
//	                    seconds after the close-up and prints the state
//	                    hash, the same as that of every other run of the seed
//	window -seconds 10  quit after 10 seconds
//	window -ci          run a scripted check and print evidence: resize,
//	                    a renderer rebuild, minimize and restore, then quit
//	window -vram-mib 256
//	                    draw within a 256 MiB VRAM budget, to see how a
//	                    game behaves on a small card (with any mode above);
//	                    -no-occlusion turns occlusion culling off, as in
//	                    headless
//
// Use it to check by hand what CI cannot: drag the window between monitors
// of different DPI, minimize it from the title bar, resize it by dragging.
//
// The frame loop is the M1 single loop (§3): gogpu's update callback runs
// the update half (FixedUpdate, extraction of the frame packet in
// PostUpdate), and its draw callback runs the draw half (the renderer draws
// the packet into the window's swapchain image).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/cmd/internal/walk"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/store"
	diag "github.com/trogonengine/trogon/foundation/diagnostics"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/touchpad"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/internal/renderflags"
	"github.com/trogonengine/trogon/simulation/physics"
)

// soundLatency is the 100 ms that audio/mixer/gogpu opens the device with, less
// about two frames until a picture is on the screen. Recorded from the window
// and a virtual device, the lips came about 40 ms after the sound; a real
// device and a screen have delays of their own, which nobody has measured.
const soundLatency = 70 * time.Millisecond

// gogpu runs its loop on the main OS thread; macOS requires it.
func init() { runtime.LockOSThread() }

func main() {
	aa := render.AAAuto
	renderflags.AntiAliasing(flag.CommandLine, &aa)
	var vram uint64
	renderflags.VRAMBudget(flag.CommandLine, &vram)
	var noOcc bool
	renderflags.NoOcclusion(flag.CommandLine, &noOcc)
	seconds := flag.Float64("seconds", 0, "quit after this many seconds (0: run until closed)")
	ci := flag.Bool("ci", false, "run the scripted check and print evidence")
	touch := flag.Bool("touch", false, "with -walk: show a controller for a touch screen")
	play := flag.Bool("walk", false, "walk a character round the scene: WASD, Space, Shift, mouse, or a controller")
	walkTour := flag.Bool("tour", false, "watch a character walk over generated terrain to every landmark")
	crossing := flag.Bool("tour-crossing", false, "walk over a roof and bridge and through the passage below with -tour")
	tourEdits := flag.String("tour-edits", "", "JSON file of saved landmark and tree edits for -tour")
	walkCrowd := flag.Bool("crowd", false, "watch a hundred people on the roads of generated terrain, one of whom speaks")
	count := flag.Int("crowd-size", crowd.People, "number of walkers with -crowd, limited by the roads in the chosen world")
	seed := flag.Uint64("seed", 42, "the world of -tour and -crowd")
	width := flag.Int("width", 960, "window width in logical units")
	height := flag.Int("height", 540, "window height in logical units")
	verbose := flag.Bool("v", false, "log at debug level")
	noVSync := flag.Bool("novsync", false, "turn vertical sync off")
	maxFPS := flag.Int("maxfps", 0, "cap the frame rate (frame limiter); 0 for no cap")
	block := flag.String("block", "", "treat adapters whose name contains this as blocklisted (to check the software fallback by hand)")
	noDialog := flag.Bool("nodialog", false, "print a failure only, without an error dialog")
	workers := flag.Int("system-workers", 0, "systems run at the same time: 0 for $"+trogon.SystemWorkersEnv+" or one per spare core, 1 for one after another (to debug)")
	loseDevice := flag.Float64("losedevice", 0, "simulate a lost GPU device after this many seconds, to check the relaunch (0: never; only in the first process)")
	flag.Parse()

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	// Secrets never reach the log (§10): the redactor sees every record first.
	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	if *play && *ci {
		fmt.Println("window: -walk and -ci do not go together")
		os.Exit(2)
	}
	if *play && *walkTour || *play && *walkCrowd || *walkTour && *walkCrowd {
		fmt.Println("window: only one of -walk, -tour and -crowd at a time")
		os.Exit(2)
	}
	if *count < 1 || !*walkCrowd && *count != crowd.People {
		fmt.Fprintln(os.Stderr, "window: -crowd-size requires -crowd and a positive number of walkers")
		os.Exit(2)
	}
	tourTerrain := tour.Terrain()
	if *crossing {
		if !*walkTour || *tourEdits != "" {
			fmt.Fprintln(os.Stderr, "window: -tour-crossing requires -tour without -tour-edits")
			os.Exit(2)
		}
		tourTerrain = tour.CrossingTerrain()
	}
	if *tourEdits != "" {
		if !*walkTour {
			fmt.Fprintln(os.Stderr, "window: -tour-edits requires -tour")
			os.Exit(2)
		}
		data, err := os.ReadFile(*tourEdits)
		if err == nil {
			tourTerrain.Edits, err = worlds.DecodeEdits(data)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "window: tour edits:", err)
			os.Exit(2)
		}
		for _, e := range tourTerrain.Edits {
			if e.Action == worlds.Add && e.Asset != "tree" {
				fmt.Fprintf(os.Stderr, "window: tour has no prop %q for %q\n", e.Asset, e.ID)
				os.Exit(2)
			}
		}
	}
	title := "god3"
	if *play {
		title = "god3: walk (WASD, Space, Shift, drag to look, R to restart)"
	}
	if *walkTour {
		title = fmt.Sprintf("god3: tour of seed %d", *seed)
	}
	if *walkCrowd {
		title = fmt.Sprintf("god3: %d people on the roads of seed %d", *count, *seed)
	}
	wc := window.Config{Title: title, Width: *width, Height: *height, Logger: log, NoVSync: *noVSync, MaxFPS: *maxFPS}
	if *block != "" {
		wc.Blocklist = []gfx.DriverRule{{Adapter: *block, Reason: "blocked with -block"}}
	}
	var onScreen *touchpad.Pad
	if *play && *touch {
		onScreen = touchpad.New(touchpad.Default())
		wc.TouchPad = onScreen
	}
	win := window.NewPlugin(wc)
	rp := render.NewPlugin(render.Config{Logger: log, AntiAliasing: aa, VRAMBudget: vram, NoOcclusionCulling: noOcc})
	src := assets.NewMemSource()
	baked := tour.Assets()
	var people *person.People
	if *walkCrowd {
		var err error
		if people, err = person.Make(); err != nil {
			fmt.Println("window: error:", err)
			os.Exit(1)
		}
		baked = append(baked, people.Assets...)
	}
	for _, b := range baked {
		if err := src.Put(b); err != nil {
			fmt.Println("window: error:", err)
			os.Exit(1)
		}
	}
	// The window draws continuously, so time spent outside the frame (a
	// present that never returns) is a stall worth a report.
	dg := diag.NewPlugin(diag.Config{StallLimit: 2 * time.Second})
	var sc *scene
	var trip *tour.Plugin
	var many *crowd.Plugin
	var speaks *crowd.Sound
	var drew gfx.RenderStats // at the end of the tour or the scene
	var app *core.App
	done := func(core.StateHashRecord) {
		if r, ok := app.Resource[gfx.Renderer](); ok {
			drew = r.Stats()
		}
		if *ci {
			app.RequestQuit()
		}
	}
	plugins := []core.Plugin{win, wgpu.NewPlugin(wgpu.Config{}), rp, store.NewPlugin(),
		assets.NewPlugin(assets.Config{Source: src, Log: log}), dg}
	switch {
	case *play:
		plugins = append(plugins, scenerender.NewPlugin(scenerender.Config{Surface: true, World: walk.WorldName, Log: log}),
			physics.NewPlugin(), walk.NewPlugin(), prewarm{})
		if onScreen != nil {
			plugins = append(plugins, touchScreen{win: win, pad: onScreen})
		}
	case *walkTour:
		trip = tour.NewPlugin(tour.Config{Seed: *seed, Done: done, Crossing: *crossing})
		plugins = append(plugins, scenerender.NewPlugin(scenerender.Config{Surface: true, World: tour.WorldName, Log: log}),
			physics.NewPlugin(), terrain.NewPlugin(tourTerrain), trip, prewarm{})
	case *walkCrowd:
		lanes := *workers
		if lanes == 0 {
			lanes = trogon.SystemWorkers()
		}
		many = crowd.NewPlugin(crowd.Config{Seed: *seed, Count: *count, Workers: lanes, People: people, Done: done})
		speaks = crowd.NewSound(crowd.SoundConfig{Device: speakers(), Latency: soundLatency})
		plugins = append(plugins, scenerender.NewPlugin(scenerender.Config{Surface: true, World: crowd.WorldName, Log: log}),
			terrain.NewPlugin(crowd.Terrain()), presence.NewPlugin(crowd.Characters(people)), many, speaks, prewarm{})
	default:
		sc = newScene(win, rp, *ci)
		plugins = append(plugins, scenerender.NewPlugin(scenerender.Config{Surface: true, Log: log}), sc)
	}
	app = core.NewApp(plugins...)
	if err := trogon.ParallelSystems(app, *workers); err != nil {
		fmt.Fprintln(os.Stderr, "window:", err)
		os.Exit(2)
	}

	limit := time.Duration(*seconds * float64(time.Second))
	if *ci && limit == 0 {
		if limit = 20 * time.Second; *walkTour || *walkCrowd {
			limit = 5 * time.Minute
		}
	}
	if limit > 0 {
		time.AfterFunc(limit, app.RequestQuit)
		// A window that never gets a frame (no display, a blocked loop)
		// would hang a CI job: report and give up.
		time.AfterFunc(limit+40*time.Second, func() {
			fmt.Printf("window-ci: TIMEOUT: the loop did not end; window stats %+v\n", win.Stats())
			os.Exit(2)
		})
	}

	if *loseDevice > 0 && window.Relaunches() == 0 {
		time.AfterFunc(time.Duration(*loseDevice*float64(time.Second)), win.SimulateDeviceLoss)
	}
	if n := window.Relaunches(); n > 0 {
		fmt.Printf("window: relaunched (%d of at most %d) after a lost GPU device\n", n, window.MaxRelaunches)
	}

	start := time.Now()
	err := win.Drive(context.Background(), app)
	s := win.Stats()
	fmt.Printf("window: ran %v: %d updates, %d draws, %d with a swapchain image, %d without, %d sleeps, %d surface losses\n",
		time.Since(start).Round(time.Millisecond), s.Updates, s.Draws, s.Images, s.NoImage, s.Sleeps, s.SurfaceLosses)
	fmt.Printf("window: last swapchain image %dx%d at scale %.2f\n", s.SurfaceW, s.SurfaceH, s.Scale)
	fmt.Printf("window: state changes into active %d, unfocused %d, occluded %d, suspended %d\n",
		s.States[core.AppActive], s.States[core.AppUnfocused], s.States[core.AppOccluded], s.States[core.AppSuspended])
	fmt.Printf("window: simulation ran %d ticks; render failures %d\n", app.Clock().Tick(), rp.Failures())
	fmt.Printf("window: window events on the update callback's thread %d, on another thread %d; input dropped %d\n",
		s.EventsOnUpdateThread, s.EventsOffUpdateThread, app.Input().Dropped())
	fmt.Printf("window: clock: %d of %d frames snapped to the tick period (tolerance %v)\n", app.Clock().Snapped(), s.Updates, app.Clock().Snap())
	ds := dg.Stats()
	fmt.Printf("window: diag: %d hitches, %d hangs, %d stalls (reports in %s)\n", ds.Hitches, ds.Hangs, ds.Stalls, dg.Config().Dir)
	if fb := win.FellBack(); fb != nil {
		fmt.Println("window: drew with the software driver:", fb)
	}
	if err != nil && errors.Is(err, gfx.ErrDeviceLost) {
		// The window's device is gone and gogpu cannot go on (decision
		// 0020): write a crash report, then start again, a bounded number
		// of times.
		fmt.Println("window: GPU device lost:", err)
		if _, rerr := dg.ReportError("device-lost", err); rerr != nil {
			fmt.Println("window: no crash report:", rerr)
		}
		if window.CanRelaunch() {
			fmt.Printf("window: relaunching (%d of at most %d)\n", window.Relaunches()+1, window.MaxRelaunches)
			code, rerr := window.Relaunch()
			if rerr == nil {
				os.Exit(code)
			}
			fmt.Println("window: relaunch failed:", rerr)
		}
	}
	if err != nil {
		fmt.Println("window: error:", err)
		// A failure before the first frame leaves nothing on screen: say
		// so in a dialog, not only on a console the player may not see.
		if !*ci && !*noDialog {
			if derr := window.ShowError("god3", "god3 could not run.\n\n"+err.Error()); derr != nil {
				fmt.Println("window: no error dialog:", derr)
			}
		}
		os.Exit(1)
	}
	if many != nil {
		r, ok := many.Result()
		if ok {
			fmt.Printf("window: crowd of seed %d: %d people, %d ticks, state hash %016x\n", *seed, *count, r.Tick, r.Hash)
			n := max(drew.Frames, 1)
			fmt.Printf("window: crowd drew %d frames of %d by %d: on average %d draws and %d instances each; GPU memory %d MiB\n",
				drew.Frames, drew.OutputWidth, drew.OutputHeight, drew.Draws/n, drew.Instances/n, drew.Device.HeapUsage>>20)
		}
		fmt.Printf("window: sound: %+v\n", speaks.Stats())
		if *ci && !ok {
			fmt.Println("window-ci: FAIL: the scene did not end")
			os.Exit(1)
		}
		return
	}
	if trip != nil {
		r, ok := trip.Result()
		if ok {
			fmt.Printf("window: tour of seed %d: %d landmarks in %d ticks, state hash %016x\n", *seed, len(trip.Landmarks()), r.Tick, r.Hash)
			n := max(drew.Frames, 1)
			fmt.Printf("window: tour drew %d frames of %d by %d: on average %d draws and %d instances each; GPU memory %d MiB, %d MiB of it vertices and indices\n",
				drew.Frames, drew.OutputWidth, drew.OutputHeight, drew.Draws/n, drew.Instances/n, drew.Device.HeapUsage>>20, drew.Device.Memory[gfx.MemMesh]>>20)
		}
		if *ci && !ok {
			fmt.Println("window-ci: FAIL: the tour did not end")
			os.Exit(1)
		}
		return
	}
	if *ci {
		if !sc.report() {
			fmt.Println("window-ci: FAIL")
			os.Exit(1)
		}
		fmt.Println("window-ci: PASS")
	}
}

// touchScreen draws the controller for a touch screen over the game.
type touchScreen struct {
	core.BasePlugin
	win *window.Plugin
	pad *touchpad.Pad
}

func (touchScreen) ID() string { return "example.touch" }

func (t touchScreen) Build(app *core.App) error {
	return app.AddSystem(core.Render, core.System{Name: "example.touch.draw", After: []string{render.SystemDraw}, Run: func(*core.SystemCtx) {
		w, h := t.win.FramebufferSize()
		if err := t.win.DrawOverlay(t.pad.Image(w, h, float32(t.win.ScaleFactor()))); err != nil {
			slog.Warn("touch controls", "err", err)
		}
	}})
}

// prewarm builds every built-in pipeline for the window's format before
// the first frame, so the first frames compile nothing.
type prewarm struct{ core.BasePlugin }

func (prewarm) ID() string                  { return "example.prewarm" }
func (prewarm) Requires() []core.Capability { return []core.Capability{gfx.CapRenderer} }

func (prewarm) Init(app *core.App) error {
	dev, ok := app.MustResource[gfx.Device]().(gfx.SurfaceDevice)
	if !ok {
		return fmt.Errorf("example: the device cannot draw into a window")
	}
	if rr, ok := app.MustResource[gfx.Renderer]().(*render.Renderer); ok {
		return rr.PrewarmBuiltins(dev.SurfaceFormat())
	}
	return nil
}

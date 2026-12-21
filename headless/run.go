// Package headless hosts offscreen rendering and, with the agentapi build
// tag, an agent API server. The nullbackend tag removes the GPU backends.
package headless

import (
	"flag"
	"fmt"
	"image/png"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/internal/renderflags"
)

// Run executes the standard headless command without any project extensions.
func Run(args []string) error { return Command{}.Run(args) }

// Command lets a project extend the standard headless command.
type Command struct {
	// Scenes adds named scene builders to -scene.
	Scenes map[string]Scene
	// AddFlags binds project flags. Its callback runs after parsing and can
	// configure the render or return true if it handled the command itself.
	AddFlags func(*flag.FlagSet) func(*Options) (bool, error)
}

// Run parses args and serves the agent API or writes a PNG.
func (cmd Command) Run(args []string) error {
	fs := flag.NewFlagSet("headless", flag.ContinueOnError)
	backend := fs.String("backend", string(defaultBackend()), backendNames)
	out := fs.String("out", "headless.png", "output PNG path")
	width := fs.Int("width", 480, "image width in pixels")
	height := fs.Int("height", 270, "image height in pixels")
	debug := fs.Bool("debug", false, "turn on the backend's validation")
	frames := fs.Int("frames", 0, "draw this many more frames back to back once settled and report their mean time")
	cpuProfile := fs.String("cpuprofile", "", "write a CPU profile of the -frames frames to this file")
	noOcc := fs.Bool("no-occlusion", false, "turn off occlusion culling (frustum and cone culling stay)")
	budget := fs.Uint("vram-mib", 0, "VRAM budget in MiB (zero uses the device limit)")
	workers := fs.Int("system-workers", 0, "systems run at the same time: 0 for $"+trogon.SystemWorkersEnv+" or one per spare core, 1 for one after another (to debug)")
	names := append(sceneNames(), slices.Sorted(maps.Keys(cmd.Scenes))...)
	sceneName := fs.String("scene", "cubes", "scene: "+strings.Join(names, ", "))
	agentHost := addAgentFlags(fs)
	var prepare func(*Options) (bool, error)
	if cmd.AddFlags != nil {
		prepare = cmd.AddFlags(fs)
	}
	// Leave each sampling flag to the project if it already registered it.
	var aa render.AntiAliasing
	if fs.Lookup("aa") == nil {
		renderflags.AntiAliasing(fs, &aa)
	}
	var supersample bool
	if fs.Lookup("supersample") == nil {
		fs.BoolVar(&supersample, "supersample", false, "shade a 2x2 grid per output pixel for stills (four times the scene pixels)")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	o := Options{VRAMBudget: uint64(*budget) << 20, Build: cmd.Scenes[*sceneName], Backend: gfx.Backend(*backend), Width: *width, Height: *height,
		AntiAliasing: aa, Debug: *debug, Scene: *sceneName, Frames: *frames, NoOcclusion: *noOcc, SystemWorkers: *workers}
	if supersample {
		// A still has a fixed output size. Avoid rounding both doubled
		// dimensions up to a resize bucket before allocating the targets.
		o.ResolutionScale = 2
		o.TargetBucket = 1
	}
	if prepare != nil {
		if handled, err := prepare(&o); handled || err != nil {
			return err
		}
	}
	if err := checkBackend(o.Backend); err != nil {
		return err
	}
	if o.Width <= 0 || o.Height <= 0 {
		return fmt.Errorf("bad size %dx%d", o.Width, o.Height)
	}
	// Secrets are masked before anything is written (blueprint §15.9);
	// the agent host adds its tokens to what its own plugin masks.
	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if *budget > 1<<20 {
		return fmt.Errorf("invalid VRAM budget")
	}
	o.Logger = log
	if agentHost.enabled() {
		return agentHost.serve(o)
	}
	if *cpuProfile != "" {
		f, err := os.Create(*cpuProfile)
		if err != nil {
			return err
		}
		defer f.Close()
		o.CPUProfile = f
	}
	res, err := RenderScene(o)
	if err != nil {
		return err
	}
	fmt.Println(res.Describe())
	if res.Shutdown != nil {
		return res.Shutdown
	}
	f, err := os.Create(*out)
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
	fmt.Printf("wrote %s (%dx%d)\n", *out, o.Width, o.Height)
	return nil
}

package headless

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log/slog"
	"runtime/pprof"
	"slices"
	"time"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Options select what to render.
type Options struct {
	// AntiAliasing selects the scene filter before prewarming. The zero
	// value keeps the render module's original sampling for captures.
	AntiAliasing render.AntiAliasing
	// ResolutionScale controls scene shading independently of the PNG size.
	// Zero uses the renderer default. Use 2 for four samples per output pixel.
	ResolutionScale float32
	VRAMBudget      uint64
	// Build overrides the named scene, for project-specific content.
	Build Scene
	// WorldAssets enables the world plugins with these baked assets.
	// A nil slice uses the built-in assets for the world scene.
	WorldAssets [][]byte
	// LocalBounds, if set, boxes an entity in its own space for the agent
	// host's viewport.describe (agentapi.Config.LocalBounds). Where it
	// answers ok false, the entity's mesh bounds are used.
	LocalBounds func(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool)
	// Screen, if set, draws the project's UI screen files over the agent
	// host's captures (agentapi.Config.Screen): the file name of project,
	// which is the tree of -agent-asset-root and follows no link out of it.
	// Without that flag the host draws no screens.
	Screen func(ctx context.Context, project fs.FS, name string, width, height int) (*image.RGBA, error)
	// ScenarioDir and RunScenario, if both set, serve the agent host's
	// test.run and test.save (agentapi.Config.Scenarios).
	ScenarioDir string
	RunScenario func(ctx context.Context, name string, data []byte, fault bool) (playtest.Case, *playtest.Fault, error)
	// ListenScenario, if set, serves the agent host's audio.listen, with
	// saved scenarios from ScenarioDir (agentapi.Audio.Listen).
	ListenScenario func(ctx context.Context, name string, data []byte) (playtest.Case, *audioscan.Recording, error)
	// RunFarm, if set, serves the agent host's sim.farm, with saved
	// scenarios from ScenarioDir (agentapi.Config.Farm).
	RunFarm func(ctx context.Context, name string, data []byte, seeds []uint64, workers int) (playtest.FarmReport, error)
	// FarmTicks estimates one seed's ticks for sim.farm's tick quota
	// (agentapi.Farm.Ticks); nil charges max_step_ticks per seed.
	FarmTicks func(ctx context.Context, name string, data []byte) (int64, error)
	// Plugins are started alongside the device, renderer and optional world,
	// and by the agent host, where one takes the place of a plugin of the host
	// with the same ID.
	Plugins       []core.Plugin
	Backend       gfx.Backend
	Width, Height int
	Debug         bool         // backend validation (Vulkan layers when installed)
	Logger        *slog.Logger // receives the library's messages with Debug
	Scene         string       // see sceneNames; "" is the cubes
	// Render, when set, is called after setup instead of drawing the scene
	// once settled; tests use it to draw several frames.
	Render func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error
	// Frames, when above 0, draws that many more frames once settled and
	// reports their mean time: rendered back to back, the last read back.
	Frames int
	// NoOcclusion turns off the renderer's occlusion culling.
	NoOcclusion bool
	// TargetBucket is the renderer's Config.TargetBucket: 0 is the
	// default size bucket of render targets, 1 targets of the view's
	// exact size.
	TargetBucket uint32
	// ShadowSize is the renderer's Config.ShadowSize: the side of each
	// shadow map in texels, 0 for the default.
	ShadowSize uint32
	// CPUProfile, when set with Frames, receives a CPU profile of those
	// frames.
	CPUProfile io.Writer
	// SystemWorkers is how many systems the App runs at the same time,
	// as trogon.ParallelSystems takes it: 0 for the environment's choice,
	// else core.DefaultWorkers; 1 for one after another.
	SystemWorkers int
}

// Result is one rendered image and what was learned while making it.
type Result struct {
	Image                    *image.NRGBA
	Caps                     gfx.Caps
	Stats                    gfx.RenderStats
	Setup                    time.Duration // app start, meshes, pipeline prewarm
	Frame                    time.Duration // render, submit and readback
	SubmitP99                time.Duration
	MeanDraws, MeanInstances float64
	Steady                   time.Duration // the mean of Options.Frames more frames, back to back
	Shutdown                 error         // non-nil if GPU handles leaked
}

// RenderScene starts an App with a device plugin and the renderer, draws
// the test scene once into an offscreen view, reads it back and shuts the
// App down. It returns an error wrapping gfx.ErrNoAdapter when the backend
// has no adapter on this machine.
func RenderScene(o Options) (*Result, error) {
	// Captures are RGBA8. Bound both axes before converting to uint32 or
	// invoking a scene builder, even for a backend without real textures.
	limit := gfx.BaselineLimits().MaxTextureDimension2D
	if o.Width <= 0 || o.Height <= 0 || uint64(o.Width) > limit || uint64(o.Height) > limit {
		return nil, fmt.Errorf("bad size %dx%d (capture limit %d per axis)", o.Width, o.Height, limit)
	}
	if o.Frames < 0 || o.Frames > 1_000_000 {
		return nil, fmt.Errorf("invalid frame count %d", o.Frames)
	}
	start := time.Now()
	sc := o.Build
	if sc == nil {
		var err error
		sc, err = sceneByName(o.Scene)
		if err != nil {
			return nil, err
		}
	}
	cfg := render.Config{
		AntiAliasing: o.AntiAliasing, ResolutionScale: o.ResolutionScale,
		VRAMBudget: o.VRAMBudget, Logger: o.Logger, NoOcclusionCulling: o.NoOcclusion,
		TargetBucket: o.TargetBucket, ShadowSize: o.ShadowSize,
	}
	plugins := []core.Plugin{DevicePlugin(o), render.NewPlugin(cfg)}
	if o.Scene == "world" || o.WorldAssets != nil {
		more, err := WorldPlugins(o)
		if err != nil {
			return nil, err
		}
		plugins = append(plugins, more...)
	}
	plugins = append(plugins, o.Plugins...)
	app := core.NewApp(plugins...)
	if err := trogon.ParallelSystems(app, o.SystemWorkers); err != nil {
		return nil, err
	}
	if err := app.Start(); err != nil {
		return nil, err
	}
	res, err := drawOnce(app, o, sc, start)
	shutdownErr := app.Shutdown()
	if err != nil {
		return nil, errors.Join(err, shutdownErr)
	}
	res.Shutdown = shutdownErr
	return res, nil
}

func drawOnce(app *core.App, o Options, sc Scene, start time.Time) (*Result, error) {
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	if limit := r.Caps().Limits.MaxTextureDimension2D; limit != 0 && (uint64(o.Width) > limit || uint64(o.Height) > limit) {
		return nil, fmt.Errorf("capture %dx%d exceeds device limit %d", o.Width, o.Height, limit)
	}
	// Build the pipelines before the frame: a compile inside the frame is a
	// hitch (about 50 ms on Metal) and is counted in the stats. Materials
	// build theirs in the background; the frame waits for them by settling.
	if err := r.PrewarmBuiltins(); err != nil {
		return nil, err
	}
	packet, err := sc(app, r, uint32(o.Width), uint32(o.Height))
	if err != nil {
		return nil, err
	}
	setup := time.Since(start)

	t0 := time.Now()
	img := image.NewNRGBA(image.Rect(0, 0, o.Width, o.Height))
	if o.Render != nil {
		err = o.Render(r, packet, img)
	} else {
		err = RenderSettled(r, packet, img.Pix)
	}
	if err != nil {
		return nil, err
	}
	frame := time.Since(t0)
	res := &Result{Image: img, Caps: r.Caps(), Setup: setup, Frame: frame}
	if o.Frames > 0 {
		if o.CPUProfile != nil {
			if err := pprof.StartCPUProfile(o.CPUProfile); err != nil {
				return nil, err
			}
			defer pprof.StopCPUProfile()
		}
		before := r.Stats()
		samples := make([]time.Duration, o.Frames)
		t1 := time.Now()
		last := t1
		// Back to back, as a game renders: the frames in flight overlap
		// the CPU's work with the GPU's, so this is the slower one's time.
		for i := range samples {
			if err := r.Render(packet); err != nil {
				return nil, err
			}
			now := time.Now()
			samples[i] = now.Sub(last)
			last = now
		}
		if err := r.ReadView(0, img.Pix); err != nil { // waits for the last
			return nil, err
		}
		res.Steady = time.Since(t1) / time.Duration(o.Frames)
		slices.Sort(samples)
		res.SubmitP99 = samples[len(samples)-len(samples)/100-1]
		after := r.Stats()
		res.MeanDraws = float64(after.Draws-before.Draws) / float64(o.Frames)
		res.MeanInstances = float64(after.Instances-before.Instances) / float64(o.Frames)
	}
	res.Stats = r.Stats()
	return res, nil
}

// RenderSettled renders p until the renderer has settled for its revision
// (render.settled, §6: background pipelines built, probes captured, the
// GPU done) and reads view 0 into dst.
func RenderSettled(r gfx.Renderer, p *gfx.FramePacket, dst []byte) error {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if err := r.Render(p); err != nil {
			return err
		}
		if err := r.ReadView(0, dst); err != nil { // waits for the GPU
			return err
		}
		s := r.Settled(p.Revision)
		if s.Settled {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the renderer did not settle: %+v", s)
		}
		if s.PendingPipelines > 0 {
			time.Sleep(time.Millisecond)
		}
	}
}

// Describe returns a few lines about the render for logs.
func (r *Result) Describe() string {
	s := r.Stats
	out := fmt.Sprintf("adapter: %s\n", r.Caps.String())
	for _, c := range r.Caps.Clamped {
		out += fmt.Sprintf("clamped limit: %s\n", c)
	}
	for _, c := range r.Caps.BelowBaseline() {
		out += fmt.Sprintf("below baseline: %s\n", c)
	}
	out += fmt.Sprintf("total (%d frames): %d draws, %d instances, %d driver calls, %d state changes skipped\n",
		s.Frames, s.Draws, s.Instances, s.Device.DriverCalls, s.Device.Skipped)
	out += fmt.Sprintf("tracked GPU memory: %.2f MiB\n", float64(s.Memory.Total)/(1<<20))
	out += fmt.Sprintf("textures: %d bytes, budget %d bytes, %d dropped mips, %d over budget\n", s.Memory.Live[gfx.MemTexture], s.Memory.Budget, s.Memory.DroppedMips, s.Memory.OverBudget)
	out += fmt.Sprintf("pipelines: %d built, %d prewarmed, %d compiled inside the frame\n",
		s.Pipelines.Pipelines, s.Pipelines.Prewarmed, s.Pipelines.InFrame)
	out += fmt.Sprintf("time: setup %v, frame+readback %v", r.Setup.Round(time.Millisecond), r.Frame.Round(time.Millisecond))
	if r.Steady > 0 {
		out += fmt.Sprintf("\nsteady: mean %v including final readback, submit p99 %v, %.1f draws/frame, %.1f instances/frame", r.Steady.Round(time.Microsecond), r.SubmitP99.Round(time.Microsecond), r.MeanDraws, r.MeanInstances)
	}
	return out
}

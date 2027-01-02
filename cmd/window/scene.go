package main

import (
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// orbitTicks is how many ticks the cube takes to go once round.
const orbitTicks = 180

// scene is the example's game: the test scene, held in an edit world and
// drawn by plugins/scenerender (camera and sun included), plus one cube
// that orbits the sphere. The cube is not in the world: an edit world does
// not tick, so the example keeps the cube's pose in a plain field, moved in
// FixedUpdate and extracted, blended, in PostUpdate. (Play worlds are
// blended by plugins/scenerender itself.)
type scene struct {
	core.BasePlugin
	win *window.Plugin
	rp  *render.Plugin
	app *core.App

	meshes testscene.Meshes
	format gfx.TextureFormat

	// Simulation state: written only in FixedUpdate.
	orbit gfx.Interpolated
	ticks uint64

	// Presentation counters, written by extraction.
	blended  uint64 // frames drawn strictly between two ticks
	minAlpha float32
	maxAlpha float32
	alpha    float32 // the alpha the cube was last extracted with

	rebuild  atomic.Bool
	rebuilds int

	ci *script
}

func newScene(win *window.Plugin, rp *render.Plugin, ci bool) *scene {
	s := &scene{win: win, rp: rp, minAlpha: 1}
	if ci {
		s.ci = &script{s: s}
	}
	return s
}

func (*scene) ID() string { return "example.scene" }

func (*scene) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer, platform.CapWindow, world.Capability}
}

// pose is the cube's pose after tick n. It depends on the tick number
// only, so the motion is the same at every frame rate.
func pose(n uint64) gfx.Pose {
	a := 2 * math.Pi * float64(n%orbitTicks) / orbitTicks
	return gfx.Pose{
		Position: mgl32.Vec3{float32(3.4 * math.Cos(a)), 3.9, float32(3.4 * math.Sin(a))},
		Rotation: mgl32.QuatRotate(float32(-2*a), mgl32.Vec3{0, 1, 0}),
		Scale:    0.45,
	}
}

func (s *scene) Build(app *core.App) error {
	s.app = app
	s.orbit = gfx.NewInterpolated(pose(0))
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "example.orbit",
		Run: func(*core.SystemCtx) {
			s.ticks++
			s.orbit.Step(pose(s.ticks))
		},
	}); err != nil {
		return err
	}
	if err := app.AddSystem(core.PostUpdate, core.System{
		Name:      "example.extract",
		WritesRes: core.Types(core.T[*gfx.Packets]()),
		After:     []string{scenerender.SystemExtract},
		Before:    []string{render.SystemPublish},
		Run:       s.extract,
	}); err != nil {
		return err
	}
	if err := app.AddSystem(core.Render, core.System{
		Name:      "example.rebuild",
		WritesRes: core.Types(core.T[gfx.Renderer]()),
		Before:    []string{render.SystemDraw},
		Run:       s.rebuildRenderer,
	}); err != nil {
		return err
	}
	if s.ci != nil {
		return app.AddSystem(core.Update, core.System{
			Name:     "example.ci",
			ReadsRes: core.Types(core.T[platform.Window]()),
			Run:      s.ci.step,
		})
	}
	return nil
}

func (s *scene) Init(app *core.App) error {
	dev, ok := app.MustResource[gfx.Device]().(gfx.SurfaceDevice)
	if !ok {
		return fmt.Errorf("example: the device cannot draw into a window")
	}
	s.format = dev.SurfaceFormat()
	// The cube moves between ticks: a frame with no tick still extracts
	// when its alpha differs from the last one.
	app.MustResource[*gfx.Packets]().AddChangeSource(func(t core.FrameTime) bool { return t.Alpha != s.alpha })
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:testscene", Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	st, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("example: world %q has no store", w.Name())
	}
	if err := testscene.Spawn(st); err != nil {
		return err
	}
	return s.upload(app.MustResource[gfx.Renderer]())
}

// upload creates the orbiting cube's mesh and builds the pipelines before
// the first frame. The scene renderer uploads the world's meshes itself.
func (s *scene) upload(r gfx.Renderer) error {
	m, err := testscene.Upload(r)
	if err != nil {
		return err
	}
	s.meshes = m
	// Every built-in pass and the default material, for the surface's
	// format, so the first frames compile nothing.
	if rr, ok := r.(*render.Renderer); ok {
		return rr.PrewarmBuiltins(s.format)
	}
	return r.Pipelines().Prewarm(render.LitKey(s.format, 0))
}

// extract adds the orbiting cube, blended by the frame's alpha, to the
// packet the scene renderer filled with the world's view, sun and objects.
func (s *scene) extract(ctx *core.SystemCtx) {
	pk := ctx.MustResource[*gfx.Packets]()
	if !pk.Extract(ctx.Time()) {
		return
	}
	back := pk.Back()
	alpha := ctx.Time().Alpha
	s.alpha = alpha
	back.Instances = append(back.Instances, gfx.Instance{Mesh: s.meshes.Cube,
		Transform: s.orbit.Blend(alpha), Color: mgl32.Vec4{1, 0.55, 0.1, 1}})
	if alpha > 0 && alpha < 1 {
		s.blended++
	}
	s.minAlpha, s.maxAlpha = min(s.minAlpha, alpha), max(s.maxAlpha, alpha)
}

// rebuildRenderer runs in the draw half, on the render thread, before the
// frame is drawn: it closes the renderer, makes a new one on the same
// device and uploads the meshes again (§6: rebuild GPU resources). gogpu
// owns the device, so the device itself is not replaced here (decision
// 0020); plugins/render/wgpu's TestDeviceRebuild covers that on a device
// the engine owns.
func (s *scene) rebuildRenderer(*core.SystemCtx) {
	if !s.rebuild.Swap(false) {
		return
	}
	before := s.rp.Renderer().Stats().Device.Live
	err := s.rp.Rebuild(s.app, nil)
	if err == nil {
		err = s.upload(s.rp.Renderer())
	}
	s.rebuilds++
	fmt.Printf("window-ci: renderer rebuilt on the same device: %d live objects before, %d after the new renderer and meshes, err=%v\n",
		before.Total(), s.rp.Renderer().Stats().Device.Live.Total(), err)
}

// script is the CI check: a timeline of window operations run from the
// update half, and the evidence printed for each.
//
// The timeline starts at the first swapchain image, not the first update.
// A slow renderer such as lavapipe can spend about a second on its first
// frame, and a clock started at the first update would count that second
// against the "draws" check.
//
// The renderer rebuild runs before the minimize: on Wayland a program cannot
// restore its own window, so after Minimize the window may draw nothing more,
// and a rebuild, which happens in the draw half, would never run.
type script struct {
	s           *scene
	firstUpdate time.Time
	start       time.Time // the first update that saw a swapchain image
	startImages uint64    // images drawn by then
	step0       int

	initW, initH   uint32
	resizedW       uint32 // first swapchain size after RequestSize that differs from initW x initH
	resizedH       uint32
	minImages      uint64 // images when Minimize was called
	minDraws       uint64
	minStart       time.Time
	minimizedSeen  bool
	shownBefore    bool // the window was not occluded when Minimize was called
	restoreTried   bool
	restored       bool
	restoreImages  uint64
	restoredAt     time.Time // when an outside restore was seen (no Restore here)
	rebuildImages  uint64
	results        []result
	sleepsAtMinimz uint64
}

type result struct {
	name     string
	ok       bool
	required bool
	note     string
}

func (c *script) record(name string, ok, required bool, format string, args ...any) {
	note := fmt.Sprintf(format, args...)
	c.results = append(c.results, result{name, ok, required, note})
	verdict := "ok"
	switch {
	case !ok && required:
		verdict = "FAILED"
	case !ok:
		verdict = "not shown"
	}
	fmt.Printf("window-ci: %-13s %-9s %s\n", name, verdict, note)
}

// step runs once per frame in Update. Each stage of the timeline runs once
// its time has come.
func (c *script) step(ctx *core.SystemCtx) {
	st := c.s.win.Stats()
	if c.firstUpdate.IsZero() {
		c.firstUpdate = time.Now()
	}
	if c.start.IsZero() {
		if st.Images == 0 {
			return
		}
		c.start, c.startImages = time.Now(), st.Images
	}
	t := time.Since(c.start)
	win := ctx.MustResource[platform.Window]()
	at := func(d time.Duration) bool {
		if t < d {
			return false
		}
		c.step0++
		return true
	}
	switch c.step0 {
	case 0:
		if at(time.Second) {
			c.initW, c.initH = st.SurfaceW, st.SurfaceH
			n := st.Images - c.startImages
			fmt.Printf("window-ci: started: backend %s, surface %dx%d, scale %.2f, state %s, first image %v after the first update, %d frames drawn in the next 1 s\n",
				c.s.rp.Renderer().Caps().Backend, st.SurfaceW, st.SurfaceH, win.ScaleFactor(), st.State,
				c.start.Sub(c.firstUpdate).Round(time.Millisecond), n)
			c.record("draws", n > 10, true, "%d frames with a swapchain image in the first second after the first one", n)
			win.RequestSize(720, 400)
		}
	case 1:
		// The check is that the engine draws at the new size. Whether the
		// size then stays is up to the compositor and gogpu: on KDE a later
		// configure event can put the old size back (gogpu/gogpu#608,
		// docs/upstream/6), so the size at the check is printed but not
		// required.
		if c.resizedW == 0 && (st.SurfaceW != c.initW || st.SurfaceH != c.initH) {
			c.resizedW, c.resizedH = st.SurfaceW, st.SurfaceH
		}
		if at(2500 * time.Millisecond) {
			sw, sh := win.FramebufferSize()
			c.record("resize", c.resizedW != 0, true,
				"asked for 720x400 logical at scale %.2f: swapchain image %dx%d -> %dx%d; at the check: swapchain image %dx%d, window framebuffer %dx%d, %d surface losses",
				win.ScaleFactor(), c.initW, c.initH, c.resizedW, c.resizedH, st.SurfaceW, st.SurfaceH, sw, sh, st.SurfaceLosses)
			c.s.rebuild.Store(true)
		}
	case 2:
		if at(3 * time.Second) {
			c.rebuildImages = st.Images
		}
	case 3:
		if at(4500 * time.Millisecond) {
			c.record("rebuild", c.s.rebuilds == 1 && st.Images > c.rebuildImages+10 && c.s.rp.Failures() == 0, true,
				"%d renderer rebuilds; %d images in the 1.5 s after; %d failed frames", c.s.rebuilds, st.Images-c.rebuildImages, c.s.rp.Failures())
			c.minImages, c.minDraws, c.minStart, c.sleepsAtMinimz = st.Images, st.Draws, time.Now(), st.Sleeps
			c.shownBefore = st.State != core.AppOccluded
			win.Minimize()
		}
	case 4:
		if st.State == core.AppOccluded {
			c.minimizedSeen = true
		}
		if at(6500 * time.Millisecond) {
			secs := time.Since(c.minStart).Seconds()
			// It counts only if the window was shown before: a window
			// occluded from the start (a compositor that never asks for
			// frames) says nothing about Minimize.
			c.record("minimize", c.shownBefore && (c.minimizedSeen || st.NoImage > 0), false,
				"for %.1f s after Minimize: state %s (occluded seen: %v, shown before: %v), %d images, %d draws without one, %d updates slept (no spin)",
				secs, st.State, c.minimizedSeen, c.shownBefore, st.Images-c.minImages, st.NoImage, st.Sleeps-c.sleepsAtMinimz)
			c.restoreTried = win.Restore()
			c.restoreImages = st.Images
			if !c.restoreTried {
				// Wayland: only the compositor can restore a window. A
				// harness (or a person) may do it now.
				fmt.Println("window-ci: waiting up to 5 s for the window manager to restore the window")
			}
		}
	case 5:
		// Without Restore, wait for the window to be shown again, then
		// give it the same 1.5 s to draw.
		if !c.restoreTried && c.minimizedSeen {
			if c.restoredAt.IsZero() && st.State != core.AppOccluded {
				c.restoredAt, c.restoreImages = time.Now(), st.Images
			}
			waited := !c.restoredAt.IsZero() && time.Since(c.restoredAt) >= 1500*time.Millisecond
			if !waited && t < 11500*time.Millisecond {
				return
			}
		} else if t < 8*time.Second {
			return
		}
		if at(0) {
			grew := st.Images > c.restoreImages+10
			by := "Restore"
			if !c.restoreTried {
				by = "the window manager"
				if c.restoredAt.IsZero() {
					by = "nobody (Restore unavailable here)"
				}
			}
			c.record("restore", grew && st.State != core.AppOccluded, c.minimizedSeen,
				"restored by %s; state %s; %d images in the 1.5 s after it", by, st.State, st.Images-c.restoreImages)
			c.record("interpolation", c.s.blended > 0, true,
				"%d ticks; %d frames drawn between two ticks (alpha from %.2f to %.2f)", c.s.ticks, c.s.blended, c.s.minAlpha, c.s.maxAlpha)
			c.s.app.RequestQuit()
		}
	}
}

// report prints the summary and reports whether every required check
// passed.
func (s *scene) report() bool {
	ok := true
	for _, r := range s.ci.results {
		if r.required && !r.ok {
			ok = false
		}
	}
	if s.ci.start.IsZero() {
		fmt.Println("window-ci: no swapchain image reached the window, so the timeline never started")
	}
	if len(s.ci.results) < 6 {
		fmt.Printf("window-ci: only %d of 6 checks ran\n", len(s.ci.results))
		ok = false
	}
	return ok
}

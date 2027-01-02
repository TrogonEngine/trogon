package integration_test

import (
	"errors"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// thirdPartyFrameBudget is how many bytes the GPU library (every package
// in the GPU fork and upstream dependencies) may allocate per headless frame
// of the renderer, by backend: the third-party byte budget of blueprint
// §3 ("Allocation gates"). Engine-owned code allocates nothing per frame
// (TestRenderFrameAllocs, on the null device); the library's allocations
// are measured, not zero (decision 0024).
//
// Measured 2026-12-11 with TestThirdPartyFrameBytes (one 64x32 view, 16
// instances, built-in passes, 30 or 100 frames after 60 of warm-up, five
// runs on software, three on Vulkan): software about 8,820,000 B per
// frame, nearly all of it in the software backend's own packages; Vulkan
// about 50,150 B, on an RTX 3070 Ti and on lavapipe alike. Each budget is about twice the measurement,
// so run-to-run noise passes and a library update that doubles its
// garbage does not. A backend not listed has not been measured: the test
// logs its figure and does not gate it.
var thirdPartyFrameBudget = map[gfx.Backend]int64{
	gfx.BackendSoftware: 16 << 20,
	gfx.BackendVulkan:   100_000,
}

// A frame's fully qualified function name has either a dot after the
// package import path or a slash before a nested backend package.
func gpuLibrary(fn string) bool {
	if strings.HasPrefix(fn, "github.com/gogpu/") {
		return true
	}
	const module = "github.com/trogonengine/gpu"
	suffix, found := strings.CutPrefix(fn, module)
	return found && (strings.HasPrefix(suffix, ".") || strings.HasPrefix(suffix, "/"))
}

func TestGPUAllocationOwner(t *testing.T) {
	for name, want := range map[string]bool{
		"github.com/trogonengine/gpu.(*Queue).Submit":                                  true,
		"github.com/trogonengine/gpu/hal/software.(*Device).Draw":                      true,
		"github.com/gogpu/gputypes.Feature.String":                                     true,
		"github.com/trogonengine/trogon/graphics/render/backend/wgpu.(*Device).Submit": false,
		"github.com/trogonengine/gputools.Measure":                                     false,
		"runtime.mallocgc": false,
	} {
		if gpuLibrary(name) != want {
			t.Errorf("wrong ownership for %s", name)
		}
	}
}

// allocBytes sums the bytes allocated so far, as the memory profile has
// them, by who allocated: a stack with a GPU library frame is the
// GPU library's, else one with a Trogon frame is the engine's, else other
// (the runtime on its own).
// recs must be large enough for every record; it is allocated before
// profiling starts, so the measurement does not count itself.
func allocBytes(t *testing.T, recs []runtime.MemProfileRecord) (gogpu, engine, other int64) {
	for range 3 { // the profile is up to two GC cycles old
		runtime.GC()
	}
	n, ok := runtime.MemProfile(recs, true)
	if !ok {
		t.Fatalf("%d memory profile records, more than the %d room made", n, len(recs))
	}
	for _, rec := range recs[:n] {
		who := &other
		frames := runtime.CallersFrames(rec.Stack())
		for {
			f, more := frames.Next()
			if gpuLibrary(f.Function) {
				who = &gogpu
				break
			}
			if strings.HasPrefix(f.Function, "github.com/trogonengine/") && who == &other {
				who = &engine
			}
			if !more {
				break
			}
		}
		*who += rec.AllocBytes
	}
	return gogpu, engine, other
}

// TestThirdPartyFrameBytes measures the bytes the GPU library allocates
// per steady-state frame and fails above thirdPartyFrameBudget. With
// runtime.MemProfileRate at 1 every allocation is recorded with its stack;
// the bytes of the stacks that pass through the GPU library over the
// measured frames, divided by the frame count, are the library's share.
// It runs on the software backend unless GOD3_GFX_BACKEND says otherwise.
func TestThirdPartyFrameBytes(t *testing.T) {
	if testing.Short() {
		t.Skip("profiles every allocation")
	}
	if raceDetector {
		t.Skip("the race detector changes what allocates: the budget is for normal builds")
	}
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	d, err := wgpu.Open(wgpu.Config{Backend: backend})
	if errors.Is(err, gfx.ErrNoAdapter) {
		t.Skipf("no %s adapter: %v", backend, err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	}()
	r, err := render.New(d, render.Config{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	mesh, err := r.CreateMesh(&gfx.MeshData{Label: "tri", Vertices: []float32{
		0, 0, 0, 0, 0, 1,
		1, 0, 0, 0, 0, 1,
		0, 1, 0, 0, 0, 1,
	}, Indices: []uint32{0, 1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	p := &gfx.FramePacket{
		Views: []gfx.View{{Width: 64, Height: 32, View: mgl32.Translate3D(0, 0, -5),
			Proj: gfx.PerspectiveReverseZ(1, 2, 0.1)}},
		Sun: gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Ambient: 0.1},
	}
	for i := range 16 {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh,
			Transform: mgl32.Translate3D(float32(i%4)-2, float32(i/4)-2, 0), Color: mgl32.Vec4{1, 1, 1, 1}})
	}
	render1 := func() {
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
	for range 60 { // steady state: pools grown, pipelines built
		render1()
	}

	n, _ := runtime.MemProfile(nil, true)
	recs := make([]runtime.MemProfileRecord, 2*n+4096)
	defer func(rate int) { runtime.MemProfileRate = rate }(runtime.MemProfileRate)
	runtime.MemProfileRate = 1
	const frames = 30
	g0, e0, o0 := allocBytes(t, recs)
	for range frames {
		render1()
	}
	g1, e1, o1 := allocBytes(t, recs)
	// The engine's share is the first allocBytes call symbolizing stacks
	// (runtime.CallersFrames), a few hundred bytes per frame once
	// divided: the frames themselves allocate nothing of the engine's.
	gogpu, engine, other := (g1-g0)/frames, (e1-e0)/frames, (o1-o0)/frames
	c := d.Caps()
	budget, ok := thirdPartyFrameBudget[c.Backend]
	t.Logf("%s (%s): per frame, gogpu %d B, engine %d B, other %d B; gogpu budget %d B (measured: %t)",
		c.Backend, c.Adapter, gogpu, engine, other, budget, ok)
	if ok && gogpu > budget {
		t.Errorf("the GPU library allocates %d bytes per frame on %s, over its budget of %d", gogpu, c.Backend, budget)
	}
}

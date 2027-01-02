package render

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// This records renderer commands, not shader results. The native parity
// tests exercise the same paths with readback on the selected adapter.
type computeRecorder struct {
	*null.Device
	backend          gfx.Backend
	dispatches       map[string]int
	indirectClusters int
	reads            int
}

func (d *computeRecorder) Caps() gfx.Caps {
	c := d.Device.Caps()
	c.Backend = d.backend
	return c
}

func (d *computeRecorder) Submit(l *gfx.CommandList) (gfx.SubmissionIndex, error) {
	var pipeline gfx.PipelineID
	for _, op := range l.Cmds {
		switch op.Op {
		case gfx.OpSetPipeline:
			pipeline = gfx.PipelineID(op.ID)
		case gfx.OpDispatch, gfx.OpDispatchIndirect:
			name := d.Label(pipeline.Resource())
			d.dispatches[name]++
			if op.Op == gfx.OpDispatchIndirect && (name == "trogon.cluster.cs_clusters" || name == "trogon.cluster.cs_small") {
				d.indirectClusters++
			}
		}
	}
	return d.Device.Submit(l)
}

func (d *computeRecorder) ReadBuffer(id gfx.BufferID, offset uint64, dst []byte) error {
	if d.Label(id.Resource()) != "reference" || offset != referenceHeader || offset+uint64(len(dst)) > d.Bytes(id.Resource()) {
		return gfx.ErrUnsupported
	}
	d.reads++
	clear(dst)
	return nil
}

func TestDesktopComputeCommands(t *testing.T) {
	for _, backend := range []gfx.Backend{gfx.BackendVulkan, gfx.BackendDX12, gfx.BackendMetal} {
		t.Run(string(backend), func(t *testing.T) {
			d := &computeRecorder{Device: null.New(null.Config{}), backend: backend, dispatches: make(map[string]int)}
			r, err := New(d, Config{GPUClusters: true, DynamicGI: GIConfig{Enabled: true, Rays: 8, ProbeBudget: 1}, NoBackgroundPrewarm: true, ShadowSize: 64, ProbeSize: 16})
			if err != nil {
				t.Fatal(err)
			}
			defer closeAll(t, r, d.Device)
			if err := r.PrewarmBuiltins(); err != nil {
				t.Fatal(err)
			}
			mesh, err := r.CreateMesh(cube())
			if err != nil {
				t.Fatal(err)
			}
			p := packet([]gfx.MeshID{mesh}, 1)
			p.Instances[0].Transform = mgl32.Translate3D(0, 0, -3)
			p.Lights = clusterPacketForBudget(gpuClusterThreshold).Lights
			p.GPUEmitters = []gfx.GPUEmitter{{Count: 1, Lifetime: 60}}
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if _, active := r.GIProgress(); !active || r.GPUClusterStats().Dispatched != 1 {
				t.Fatal("inactive probe or cluster pass")
			}
			for _, label := range []string{"dynamicgi.probes", "dynamicgi.tileBounds", "trogon.cluster.cs_small", "effects.simulation.cs_effects"} {
				if d.dispatches[label] != 1 {
					t.Fatalf("expected one %s dispatch, got %v", label, d.dispatches)
				}
			}
			// The first 32 active lights fit in a single mask word. The
			// next light must select the general direct dispatch instead.
			for _, tc := range []struct{ lights, small, general int }{{32, 1, 0}, {33, 0, 1}} {
				d.dispatches["trogon.cluster.cs_small"] = 0
				d.dispatches["trogon.cluster.cs_clusters"] = 0
				p.Frame++
				p.Lights = clusterPacketForBudget(tc.lights).Lights
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
				if d.dispatches["trogon.cluster.cs_small"] != tc.small || d.dispatches["trogon.cluster.cs_clusters"] != tc.general {
					t.Fatalf("%d lights: unexpected cluster dispatches %v", tc.lights, d.dispatches)
				}
			}
			if d.indirectClusters != 0 {
				t.Fatal("unexpected indirect clustering below the ranking threshold")
			}
			p.Frame++
			p.Lights = clusterPacketForBudget(MaxLights + 1).Lights
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if d.dispatches["cluster.rank.cs_rank"] != 1 || d.indirectClusters != 1 || d.dispatches["trogon.cluster.cs_clusters"] != 2 {
				t.Fatalf("expected ranking and indirect clustering, got %v and %d indirect dispatches", d.dispatches, d.indirectClusters)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if _, err := r.TraceReference(ctx, p, ReferenceSettings{Samples: 1, Bounces: 1}); err != nil {
				t.Fatal(err)
			}
			if d.dispatches["reference"] != 1 || d.reads != 1 {
				t.Fatal("missing reference dispatch or readback", d.dispatches, d.reads)
			}
			// Three path samples with independent seeds share one raster
			// submission. History and emitters must only advance once.
			sim := d.dispatches["effects.simulation.cs_effects"]
			p.Frame++
			f, err := r.TraceReference(ctx, p, ReferenceSettings{Samples: 1, Bounces: 1, DenoisePasses: 3})
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Denoised) != len(f.Pixels) || d.dispatches["reference"] != 4 || d.reads != 4 || d.dispatches["effects.simulation.cs_effects"] != sim+1 {
				t.Fatal("wrong denoised pass count or extra simulation", d.dispatches, d.reads)
			}
			p.Frame++
			for _, c := range []ReferenceSettings{
				{Samples: 1, Bounces: 1, FirstRow: -1, RowCount: 2},
				{Samples: 1, Bounces: 1, FirstRow: 1},
				{Samples: 1, Bounces: 1, RowCount: int(p.Views[0].Height) + 1},
				{Samples: 64, Bounces: 1, Adaptive: -1},
				{Samples: 64, Bounces: 1, Adaptive: 1.01},
				{Samples: 64, Bounces: 1, Adaptive: float32(math.NaN())},
				{Samples: 1, Bounces: 1, DenoisePasses: 1},
				{Samples: 16, Bounces: 1, DenoisePasses: 1, Spectral: true},
			} {
				if _, err := r.TraceReference(ctx, p, c); err == nil {
					t.Fatal("accepted invalid sampling settings", c)
				}
			}
			f, err = r.TraceReference(ctx, p, ReferenceSettings{Samples: 32, Bounces: 1, Spectral: true, DenoisePasses: 1})
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Denoised) != len(f.Pixels) || d.dispatches["reference"] != 5 || d.reads != 5 || d.dispatches["effects.simulation.cs_effects"] != sim+2 {
				t.Fatal("single-pass denoising added work", d.dispatches, d.reads)
			}
		})
	}
}

func TestDesktopComputeLimits(t *testing.T) {
	for _, backend := range []gfx.Backend{gfx.BackendNull, gfx.BackendSoftware, gfx.BackendGLES, gfx.BackendMetal, gfx.BackendDX12} {
		t.Run(string(backend), func(t *testing.T) {
			limits := gfx.BaselineLimits()
			if backend == gfx.BackendMetal || backend == gfx.BackendDX12 {
				limits.MaxStorageBuffersPerShaderStage = 2
			}
			d := &computeRecorder{Device: null.New(null.Config{Limits: limits}), backend: backend, dispatches: make(map[string]int)}
			r, err := New(d, Config{GPUClusters: true, DynamicGI: GIConfig{Enabled: true}, NoBackgroundPrewarm: true, Logger: quietLogger()})
			if err != nil {
				t.Fatal(err)
			}
			defer closeAll(t, r, d.Device)
			mesh, err := r.CreateMesh(cube())
			if err != nil {
				t.Fatal(err)
			}
			p := packet([]gfx.MeshID{mesh}, 1)
			p.Lights = clusterPacketForBudget(gpuClusterThreshold).Lights
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if _, active := r.GIProgress(); active || r.views[0].lb.gpu != nil {
				t.Fatal("expected packet lighting and CPU clusters")
			}
			if _, err := r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 1, Bounces: 1}); !errors.Is(err, gfx.ErrUnsupported) {
				t.Fatal("trace", err)
			}
			if err := r.views[0].effects.ensure(r, 1); !errors.Is(err, gfx.ErrUnsupported) {
				t.Fatal("particles", err)
			}
		})
	}
}

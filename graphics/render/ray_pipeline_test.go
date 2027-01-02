package render

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

type traceTestDevice struct {
	*rayCacheTestDevice
	hold             chan struct{}
	failNative       error
	native, portable atomic.Int32
}

func (d *traceTestDevice) CreateComputePipeline(desc *gfx.ComputePipelineDesc) (gfx.PipelineID, error) {
	switch desc.Label {
	case "trogon.native_rays":
		d.native.Add(1)
		if d.hold != nil {
			select {
			case <-d.hold:
			case <-time.After(5 * time.Second):
				return 0, errors.New("trace pipeline blocked the render thread")
			}
		}
		if d.failNative != nil {
			return 0, d.failNative
		}
	case rtShader:
		d.portable.Add(1)
	}
	return d.Device.CreateComputePipeline(desc)
}

func traceTestScene(t *testing.T, background bool) (*Renderer, *traceTestDevice, *gfx.FramePacket) {
	t.Helper()
	r, dev := newRenderer(t, null.Config{}, Config{HardwareRayQueries: true, BackgroundRayPipelines: background})
	t.Cleanup(func() { closeAll(t, r, dev) })
	d := &traceTestDevice{rayCacheTestDevice: &rayCacheTestDevice{Device: dev}}
	r.dev = d
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{id}, 2)
	p.Environment.RayTracing = true
	return r, d, p
}

func TestTracePipelineLazyFallback(t *testing.T) {
	r, d, p := traceTestScene(t, false)
	settle(t, r, p)
	if !r.HardwareRayQueriesActive() || d.native.Load() != 1 || d.portable.Load() != 0 {
		t.Fatal("the hardware path must not compile portable traversal")
	}
	d.fail = true
	p.Instances[1].Transform[12]++
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	if !r.RayTracingActive() || r.HardwareRayQueriesActive() || d.portable.Load() != 1 {
		t.Fatal("a rejected scene must fall back in the same synchronous frame")
	}
	d.fail = false
	settle(t, r, p)
	if !r.HardwareRayQueriesActive() || d.native.Load() != 1 || d.portable.Load() != 1 {
		t.Fatal("recovery must reuse the hardware pipeline")
	}
}

func TestTracePipelinePreview(t *testing.T) {
	r, d, p := traceTestScene(t, true)
	d.hold = make(chan struct{})
	unblock := sync.OnceFunc(func() { close(d.hold) })
	t.Cleanup(unblock)
	empty := packet(nil, 0)
	empty.Environment.RayTracing = true
	for _, frame := range []*gfx.FramePacket{empty, p, p} {
		if err := r.Render(frame); err != nil {
			t.Fatal(err)
		}
		s := r.Settled(frame.Revision)
		if !s.Incomplete || s.Settled || r.RayTracingActive() || !r.RayPipelinePending() {
			t.Fatal("a preview must remain incomplete until the driver returns")
		}
	}
	unblock()
	settle(t, r, p)
	if !r.HardwareRayQueriesActive() || r.RayPipelinePending() || d.native.Load() != 1 || d.portable.Load() != 0 {
		t.Fatal("waiting preview built duplicate or unused pipelines")
	}
}

func TestTracePipelinePreviewFallback(t *testing.T) {
	r, d, p := traceTestScene(t, true)
	d.failNative = gfx.ErrUnsupported
	settle(t, r, p)
	if !r.RayTracingActive() || r.HardwareRayQueriesActive() || d.native.Load() != 1 || d.portable.Load() != 1 {
		t.Fatal("missing or repeated portable fallback")
	}
}

func TestTracePipelinePreviewClose(t *testing.T) {
	r, _, p := traceTestScene(t, true)
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	if r.rt.native.pipe.pending == nil {
		t.Fatal("expected an uncollected build")
	}
	// Cleanup closes the renderer without another frame and checks for leaks.
}

func TestTracePipelineUpgrade(t *testing.T) {
	for _, hardware := range []bool{false, true} {
		r, d, p := traceTestScene(t, true)
		r.cfg.HardwareRayQueries = hardware
		pipe, calls := &r.rt.pipe, &d.portable
		if hardware {
			pipe, calls = &r.rt.native.pipe, &d.native
		}
		settle(t, r, p)
		if pipe.id == 0 || !pipe.simple || calls.Load() != 1 {
			t.Fatal("mesh preview did not use the smaller pipeline")
		}
		p.Lights = []gfx.Light{{Type: gfx.LightPoint, Range: 12}}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		if !r.RayPipelinePending() || !r.lastIncomp || r.RayTracingActive() {
			t.Fatal("must not trace a lamp with a directional-only shader")
		}
		settle(t, r, p)
		p.Lights = nil
		settle(t, r, p)
		if pipe.simple || calls.Load() != 2 || !r.RayTracingActive() || hardware != r.HardwareRayQueriesActive() {
			t.Fatal("must retain the general shader after removing a lamp")
		}
	}
}

func TestTracePipelineRequirements(t *testing.T) {
	r, _, p := traceTestScene(t, true)
	for _, extra := range []gfx.FramePacket{
		{Lights: make([]gfx.Light, 1)},
		{Billboards: make([]gfx.Billboard, 1)},
		{GPUEmitters: make([]gfx.GPUEmitter, 1)},
	} {
		if r.simpleTrace(&extra) {
			t.Fatal("packet needs a full shader")
		}
	}
	r.plumes.radiant = true
	if r.simpleTrace(p) {
		t.Fatal("fire lights were omitted")
	}
	r.plumes.radiant = false
	r.strikes.count = 1
	if r.simpleTrace(p) {
		t.Fatal("lightning was omitted")
	}
}

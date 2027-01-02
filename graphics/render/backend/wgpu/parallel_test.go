package wgpu

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVulkanPassSplit(t *testing.T) {
	if runtime.GOMAXPROCS(0) < 2 {
		t.Skip("requires at least two processors")
	}
	d := Device{surfTex: 41}
	d.caps.Backend = gfx.BackendVulkan
	var l gfx.CommandList
	for range 6 {
		l.BeginCompute()
		for range 510 {
			l.Dispatch(1, 1, 1)
		}
		l.EndPass()
	}
	if cut := d.splitPasses(&l, nil); cut != 3*512 {
		t.Fatalf("cut at %d, want the middle pass boundary", cut)
	}
	type timed struct{ passQueries }
	if d.splitPasses(&l, timed{}) != 0 {
		t.Fatal("split timed pass list")
	}
	l.NativePasses = []gfx.NativeCompute{{}}
	if d.splitPasses(&l, nil) != 0 {
		t.Fatal("split list with native callback")
	}
	l.NativePasses = nil
	d.caps.Backend = gfx.BackendSoftware
	if d.splitPasses(&l, nil) != 0 {
		t.Fatal("split software submission")
	}
	d.caps.Backend = gfx.BackendVulkan
	short := gfx.CommandList{Cmds: l.Cmds[:1024]}
	if d.splitPasses(&short, nil) != 0 {
		t.Fatal("split short command list")
	}
	longPass := gfx.CommandList{Cmds: make([]gfx.Command, len(l.Cmds))}
	longPass.Cmds[0].Op = gfx.OpBeginCompute
	longPass.Cmds[len(longPass.Cmds)-1].Op = gfx.OpEndPass
	if d.splitPasses(&longPass, nil) != 0 {
		t.Fatal("split inside one pass")
	}
	for _, a := range []gfx.ColorAttachment{{Target: 41}, {Target: 12, Resolve: 41}} {
		l.Passes = []gfx.RenderPassDesc{{Color: a}}
		l.Cmds[2*512].Op = gfx.OpBeginPass
		if cut := d.splitPasses(&l, nil); cut != 2*512 {
			t.Fatalf("surface prefix split at %d", cut)
		}
		l.Cmds[2*512].Op = gfx.OpBeginCompute
		l.Cmds[0].Op = gfx.OpBeginPass
		if d.splitPasses(&l, nil) != 0 {
			t.Fatal("split after a surface pass", a)
		}
		l.Cmds[0].Op = gfx.OpBeginCompute
	}
}

func TestVulkanOrderedSubmission(t *testing.T) {
	if testBackend() != gfx.BackendVulkan || runtime.GOMAXPROCS(0) < 2 {
		t.Skip("requires Vulkan and at least two processors")
	}
	d := openTest(t)
	if d.worker.jobs != nil {
		t.Fatal("device started a recorder before the first large submission")
	}
	defer func() {
		done := d.worker.done
		if err := d.Close(); err != nil {
			t.Error(err)
		}
		if done != nil {
			select {
			case _, open := <-done:
				if open {
					t.Error("unconsumed recording result after device shutdown")
				}
			default:
				t.Error("recorder still running after device shutdown")
			}
		}
	}()
	tex, err := d.CreateTexture(&gfx.TextureDesc{Label: "shared attachment", Width: 8, Height: 8, MipLevels: 2, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Release(tex.Resource()); err != nil {
			t.Error(err)
		}
	}()
	var l gfx.CommandList
	// The same mip's lazy attachment view can first be requested by either encoder.
	for i := range 12 {
		l.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: tex, Clear: gfx.Color{R: float64(i) / 11, A: 1}}})
		for range 190 {
			l.SetScissor(gfx.ScissorRect{Width: 8, Height: 8})
		}
		l.EndPass()
	}
	if d.splitPasses(&l, nil) == 0 {
		t.Fatal("missing split")
	}
	// A single recorder remains bound to its OS thread across submissions.
	// Device.Close must join it before releasing the graphics device.
	var jobs chan recordRequest
	// A failed side must discard all siblings. The diagnostic keeps the global index.
	for _, bad := range []int{1, len(l.Cmds) - 2} {
		orig := l.Cmds[bad]
		l.Cmds[bad].Op = gfx.OpDispatch
		if idx, err := d.Submit(&l); err == nil || idx != 0 || !strings.Contains(err.Error(), fmt.Sprintf("command %d ", bad)) {
			t.Fatalf("bad command %d: got %d, %v", bad, idx, err)
		}
		if d.worker.jobs == nil || jobs != nil && jobs != d.worker.jobs {
			t.Fatal("prefix recorder missing or replaced after a failed submission")
		}
		jobs = d.worker.jobs
		l.Cmds[bad] = orig
		if len(d.cbs) != 0 {
			t.Fatal("failed submission left buffers in flight")
		}
	}
	before := d.Stats()
	idx, err := d.Submit(&l)
	if err != nil {
		t.Fatal(err)
	}
	if jobs != d.worker.jobs {
		t.Fatal("successful submission replaced the prefix recorder")
	}
	if len(d.cbs) != 2 {
		t.Fatalf("got %d buffers, want 2", len(d.cbs))
	}
	for _, c := range d.cbs {
		if c.idx != idx {
			t.Fatalf("different submission indices %d, %d", c.idx, idx)
		}
	}
	if err := d.Wait(idx); err != nil {
		t.Fatal(err)
	}
	after := d.Stats()
	if after.Submits-before.Submits != 1 || after.Commands-before.Commands != uint64(len(l.Cmds)) {
		t.Fatal("incorrect submission accounting")
	}
	px := make([]byte, 8*8*4)
	if err := d.ReadTexture(tex, px); err != nil {
		t.Fatal(err)
	}
	if px[0] != 255 || px[3] != 255 {
		t.Fatalf("last clear lost: %v", px[:4])
	}
}

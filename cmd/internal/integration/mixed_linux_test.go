// Run under the Khronos synchronization validation layer on a private X11 display.
package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/window"
)

type mixedQueue struct {
	core.BasePlugin
	win    *window.Plugin
	gpu    *wgpu.Plugin
	frames int
	err    error
}

func (*mixedQueue) ID() string                  { return "test.mixed-queue" }
func (*mixedQueue) Requires() []core.Capability { return []core.Capability{gfx.CapDevice} }
func (p *mixedQueue) Build(app *core.App) error {
	return app.AddSystem(core.Render, core.System{Name: "test.mixed-queue", Run: func(*core.SystemCtx) {
		if p.err != nil || p.frames >= 18 {
			return
		}
		p.err = p.frame()
		if p.err != nil || p.frames == 18 {
			app.RequestQuit()
		}
	}})
}

func (p *mixedQueue) frame() (err error) {
	d := p.gpu.Device()
	if d == nil || !d.Adopted() || d.Caps().Backend != gfx.BackendVulkan {
		return errors.New("expected adopted Vulkan device")
	}
	if p.frames == 0 {
		fmt.Println("MIX adapter", d.Caps().Adapter, d.Caps().Driver)
	}
	mode := p.frames % 6
	fmt.Println("MIX begin", p.frames, mode)
	defer fmt.Println("MIX end", p.frames)
	var s gfx.SurfaceTexture
	if mode != 5 {
		var ok bool
		s, ok, err = d.AcquireSurface()
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("no image")
		}
		again, ok, err := d.AcquireSurface()
		if err != nil || !ok || s != again {
			return fmt.Errorf("second lookup %v %v", again, err)
		}
		fmt.Println("MIX size", s.Width, s.Height)
	}
	defer func() {
		if err == nil {
			p.frames++
		}
	}()
	// Acquire and present without drawing. The queue owns the final barrier.
	if mode == 2 && p.frames != 8 {
		return nil
	}
	thumb, err := d.CreateTexture(&gfx.TextureDesc{Label: "thumbnail", Width: 13, Height: 9, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc | gfx.TextureCopyDst})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Release(thumb.Resource())) }()
	read := func(want []byte) error {
		fmt.Println("MIX read")
		dst := make([]byte, len(want))
		if e := d.ReadTexture(thumb, dst); e != nil {
			return e
		}
		if !bytes.Equal(want, dst) {
			return fmt.Errorf("wrong pixels %v vs %v", dst[:4], want[:4])
		}
		fmt.Println("MIX pixels", len(dst))
		return nil
	}
	write := func() error {
		fmt.Println("MIX upload")
		data := make([]byte, 13*9*4)
		for i := range data {
			data[i] = byte(i*7 + p.frames)
		}
		if e := d.WriteTexture(thumb, 0, 0, data); e != nil {
			return e
		}
		return read(data)
	}
	sh, err := d.CreateShader(&gfx.ShaderDesc{Label: "two stripes", WGSL: `
@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    var p = array<vec2<f32>, 3>(vec2(-1.0, -1.0), vec2(3.0, -1.0), vec2(-1.0, 3.0));
    return vec4<f32>(p[i], 0.0, 1.0);
}
@fragment fn fs(@builtin(position) p: vec4<f32>) -> @location(0) vec4<f32> {
    if (p.x < 6.0) { return vec4<f32>(1.0, 0.0, 0.0, 1.0); }
    return vec4<f32>(0.0, 0.0, 1.0, 1.0);
}`})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Release(sh.Resource())) }()
	draw := func(target, resolve gfx.TextureID) error {
		format, samples := s.Format, uint32(1)
		if target == thumb {
			format = gfx.FormatRGBA8Unorm
		}
		if resolve != 0 {
			samples = 4
		}
		pipe, e := d.CreatePipeline(&gfx.PipelineDesc{Label: "stripes", Shader: sh, VertexEntry: "vs", FragmentEntry: "fs", ColorFormat: format, SampleCount: samples})
		if e != nil {
			return e
		}
		var list gfx.CommandList
		list.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: target, Resolve: resolve, Clear: gfx.Color{G: 1, A: 1}}})
		list.SetPipeline(pipe)
		list.Draw(3, 1, 0, 0)
		list.EndPass()
		_, e = d.Submit(&list)
		return errors.Join(e, d.Release(pipe.Resource()))
	}
	preview := func() error {
		fmt.Println("MIX thumbnail")
		if e := draw(thumb, 0); e != nil {
			return e
		}
		line := append(bytes.Repeat([]byte{255, 0, 0, 255}, 6), bytes.Repeat([]byte{0, 0, 255, 255}, 7)...)
		return read(bytes.Repeat(line, 9))
	}
	if mode == 1 || mode == 4 {
		if err = preview(); err != nil {
			return err
		}
		if err = write(); err != nil {
			return err
		}
	} else {
		if err = write(); err != nil {
			return err
		}
		if err = preview(); err != nil {
			return err
		}
	}
	// Frame 8 still owes a presentation barrier after the offscreen work.
	// Mode 5 does the same work without requesting a surface.
	if mode == 2 || mode == 5 {
		p.resize()
		return nil
	}
	if mode == 1 || mode == 3 {
		ms, err := d.CreateTexture(&gfx.TextureDesc{Label: "window-msaa", Width: s.Width, Height: s.Height, SampleCount: 4, Format: s.Format, Usage: gfx.TextureRenderTarget})
		if err != nil {
			return err
		}
		fmt.Println("MIX resolve")
		if err = errors.Join(draw(ms, s.Texture), d.Release(ms.Resource())); err != nil {
			return err
		}
	}
	if mode != 1 {
		fmt.Println("MIX direct")
		if err = draw(s.Texture, 0); err != nil {
			return err
		}
	}
	if mode == 4 {
		if err = preview(); err != nil {
			return err
		}
	}
	p.resize()
	return nil
}

func (p *mixedQueue) resize() {
	first := 4
	if os.Getenv("TROGON_RESIZE_IDLE") == "1" {
		first++
	}
	if p.frames == first || p.frames == first+6 {
		w, h := 240, 156
		if p.frames == first+6 {
			w, h = 160, 128
		}
		fmt.Println("MIX resize", w, h)
		p.win.RequestSize(w, h)
	}
}

func TestMixedQueue(t *testing.T) {
	if os.Getenv("TROGON_QUEUE_SYNC") != "1" {
		t.Skip("set TROGON_QUEUE_SYNC=1 and GOD3_GFX_BACKEND=vulkan")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("GOGPU_GRAPHICS_API", "vulkan")
	t.Setenv("GOGPU_POWER_PREFERENCE", "")
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Fatal("expected Vulkan")
	}
	win := window.NewPlugin(window.Config{Title: "Trogon queue synchronization", Width: 160, Height: 128, NoFallback: true, NoGamepads: true})
	dev := wgpu.NewPlugin(wgpu.Config{NoFallback: true})
	p := &mixedQueue{win: win, gpu: dev}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := win.Drive(ctx, core.NewApp(win, dev, p))
	st := win.Stats()
	t.Logf("%d frames %+v", p.frames, st)
	if e := errors.Join(err, p.err, win.FellBack()); e != nil {
		t.Fatal(e)
	}
	if p.frames != 18 || st.Images != 15 || st.SurfaceW != 160 || st.SurfaceH != 128 {
		t.Fatal("incomplete sequence")
	}
}

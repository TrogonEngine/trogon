//go:build !nogpu

package gputest

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/gogpu/gputypes"
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// must returns v, or ends the test.
func must[T any](t *testing.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// drawGlass draws panes over a scene with the shader.
func drawGlass(t *testing.T, d *wgpu.Device, scene *image.RGBA, plain bool, panes ...glass.Pane) *image.RGBA {
	t.Helper()
	w, h := scene.Rect.Dx(), scene.Rect.Dy()
	size := wgpu.Extent3D{Width: uint32(w), Height: uint32(h), DepthOrArrayLayers: 1}
	levels := 5
	texture := func(levels int, usage gputypes.TextureUsage) (*wgpu.Texture, *wgpu.TextureView) {
		tex, err := d.CreateTexture(&wgpu.TextureDescriptor{
			Size: size, MipLevelCount: uint32(levels), SampleCount: 1, Dimension: gputypes.TextureDimension2D,
			Format: gputypes.TextureFormatRGBA8Unorm, Usage: usage | gputypes.TextureUsageCopyDst,
		})
		must(t, tex, err)
		view, err := d.CreateTextureView(tex, nil)
		must(t, view, err)
		t.Cleanup(func() { view.Release(); tex.Release() })
		return tex, view
	}
	write := func(tex *wgpu.Texture, level int, img *image.RGBA) {
		s := wgpu.Extent3D{Width: uint32(img.Rect.Dx()), Height: uint32(img.Rect.Dy()), DepthOrArrayLayers: 1}
		if err := d.Queue().WriteTexture(&wgpu.ImageCopyTexture{Texture: tex, MipLevel: uint32(level)}, img.Pix,
			&wgpu.ImageDataLayout{BytesPerRow: uint32(img.Stride), RowsPerImage: s.Height}, &s); err != nil {
			t.Fatal(err)
		}
	}
	behind, behindView := texture(levels, gputypes.TextureUsageTextureBinding)
	out, outView := texture(1, gputypes.TextureUsageRenderAttachment|gputypes.TextureUsageCopySrc)
	write(out, 0, scene)
	for level, img := 0, scene; level < levels; level++ {
		write(behind, level, img)
		img = half(img)
	}

	module, err := d.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "glass", WGSL: glass.Shader})
	must(t, module, err)
	defer module.Release()
	both := gputypes.ShaderStageVertex | gputypes.ShaderStageFragment
	layout, err := d.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Entries: []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: both, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform, MinBindingSize: glass.UniformSize}},
		{Binding: 1, Visibility: gputypes.ShaderStageFragment, Texture: &gputypes.TextureBindingLayout{
			SampleType: gputypes.TextureSampleTypeFloat, ViewDimension: gputypes.TextureViewDimension2D,
		}},
		{Binding: 2, Visibility: gputypes.ShaderStageFragment, Sampler: &gputypes.SamplerBindingLayout{Type: gputypes.SamplerBindingTypeFiltering}},
	}})
	must(t, layout, err)
	defer layout.Release()
	pipes, err := d.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{BindGroupLayouts: []*wgpu.BindGroupLayout{layout}})
	must(t, pipes, err)
	defer pipes.Release()
	over := gputypes.BlendComponent{SrcFactor: gputypes.BlendFactorOne, DstFactor: gputypes.BlendFactorOneMinusSrcAlpha, Operation: gputypes.BlendOperationAdd}
	pipeline, err := d.CreateRenderPipeline(&wgpu.RenderPipelineDescriptor{
		Layout: pipes, Vertex: wgpu.VertexState{Module: module, EntryPoint: "vs_main"},
		Primitive:   gputypes.PrimitiveState{Topology: gputypes.PrimitiveTopologyTriangleStrip},
		Multisample: gputypes.MultisampleState{Count: 1},
		Fragment: &wgpu.FragmentState{Module: module, EntryPoint: "fs_main", Targets: []gputypes.ColorTargetState{{
			Format: gputypes.TextureFormatRGBA8Unorm, Blend: &gputypes.BlendState{Color: over, Alpha: over}, WriteMask: gputypes.ColorWriteMaskAll,
		}}},
	})
	must(t, pipeline, err)
	defer pipeline.Release()
	clamp := gputypes.AddressModeClampToEdge
	sampler, err := d.CreateSampler(&wgpu.SamplerDescriptor{
		AddressModeU: clamp, AddressModeV: clamp, AddressModeW: clamp,
		MagFilter: gputypes.FilterModeLinear, MinFilter: gputypes.FilterModeLinear, MipmapFilter: gputypes.FilterModeLinear,
	})
	must(t, sampler, err)
	defer sampler.Release()

	enc, err := d.CreateCommandEncoder(nil)
	must(t, enc, err)
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{ColorAttachments: []wgpu.RenderPassColorAttachment{{
		View: outView, LoadOp: gputypes.LoadOpLoad, StoreOp: gputypes.StoreOpStore,
	}}})
	must(t, pass, err)
	pass.SetPipeline(pipeline)
	for _, p := range panes {
		buf, err := d.CreateBuffer(&wgpu.BufferDescriptor{Size: glass.UniformSize, Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst})
		must(t, buf, err)
		t.Cleanup(buf.Release)
		if err := d.Queue().WriteBuffer(buf, 0, glass.Bytes(p.Uniforms(w, h, plain))); err != nil {
			t.Fatal(err)
		}
		group, err := d.CreateBindGroup(&wgpu.BindGroupDescriptor{Layout: layout, Entries: []wgpu.BindGroupEntry{
			{Binding: 0, Buffer: buf, Size: glass.UniformSize}, {Binding: 1, TextureView: behindView}, {Binding: 2, Sampler: sampler},
		}})
		must(t, group, err)
		t.Cleanup(group.Release)
		pass.SetBindGroup(0, group, nil)
		pass.Draw(gputypes.DrawArgs{VertexCount: 4, InstanceCount: 1})
	}
	if err := pass.End(); err != nil {
		t.Fatal(err)
	}
	cmd, err := enc.Finish()
	must(t, cmd, err)
	_, err = d.Queue().Submit(cmd)
	must(t, 0, err)
	img := image.NewRGBA(scene.Rect)
	img.Pix = pixels(t, d, &target{tex: out, w: uint32(w), h: uint32(h)})
	return img
}

// half returns the next smaller copy.
func half(img *image.RGBA) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, max(1, img.Rect.Dx()/2), max(1, img.Rect.Dy()/2)))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			for c := range 4 {
				sum := 0
				for _, at := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
					sum += int(img.Pix[img.PixOffset(min(2*x+at[0], img.Rect.Dx()-1), min(2*y+at[1], img.Rect.Dy()-1))+c])
				}
				out.Pix[out.PixOffset(x, y)+c] = uint8((sum + 2) / 4)
			}
		}
	}
	return out
}

// The shader draws what glass.Draw draws.
func TestGlassShader(t *testing.T) {
	d := hardwareDevice(t).device
	const w, h = 640, 360
	scene := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := .5 + .25*math.Sin(float64(x)/19) + .25*math.Sin(float64(y)/23)
			scene.SetRGBA(x, y, color.RGBA{uint8(255 * v), uint8(220 * (1 - v)), uint8(40 + 200*float64(x)/w), 255})
		}
	}
	for _, name := range append(glass.Names(), "plain", "clipped") {
		t.Run(name, func(t *testing.T) {
			m, ok := glass.Presets()[name]
			if !ok {
				m = glass.Regular()
			}
			p := glass.Pane{Material: m, Bounds: geometry.NewRect(60.5, 40, 300, 240), Radius: 40, Scale: 1.5, Opacity: 1, Plate: glass.Hex(0x10141C).Alpha(.8)}
			q := p
			q.Bounds, q.Radius, q.Opacity = geometry.NewRect(430, 120, 150, 60), 30, .7
			if name == "clipped" {
				p.Clip = geometry.NewRect(100, 60, 200, 100)
			}
			want := image.NewRGBA(scene.Rect)
			copy(want.Pix, scene.Pix)
			if name == "plain" {
				glass.DrawPlain(want, p)
				glass.DrawPlain(want, q)
			} else {
				glass.Draw(want, p, q)
			}
			got := drawGlass(t, d, scene, name == "plain", p, q)
			sum, far := 0, 0
			for i := range want.Pix {
				diff := int(got.Pix[i]) - int(want.Pix[i])
				diff = max(diff, -diff)
				sum += diff
				if diff > 24 {
					far++
				}
			}
			mean := float64(sum) / float64(len(want.Pix))
			t.Logf("differs by %.3f of 255, and %d of %d values by more than 24", mean, far, len(want.Pix))
			if mean > 1 || far > len(want.Pix)/500 {
				t.Error("the shader draws something else")
			}
			if dir := os.Getenv("GLASS_SHOTS"); dir != "" {
				for kind, img := range map[string]*image.RGBA{"cpu": want, "gpu": got} {
					f, err := os.Create(filepath.Join(dir, "shader-"+name+"-"+kind+".png"))
					must(t, f, err)
					if err := png.Encode(f, img); err != nil {
						t.Fatal(err)
					}
					f.Close()
				}
			}
		})
	}
}

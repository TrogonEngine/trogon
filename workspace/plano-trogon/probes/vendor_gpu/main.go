// Compare a two-record GPU submission to independent indirect draws.
// Each record shades a different half of a green target at half opacity.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render/wgpu"
)

const stripes = `
struct V { @builtin(position) position: vec4<f32>, @location(0) color: vec4<f32> }
@vertex fn vs(@builtin(vertex_index) id:u32) -> V {
 var corner = array<vec2<f32>,4>(vec2(0.0,-1.0),vec2(1.0,-1.0),vec2(0.0,1.0),vec2(1.0,1.0));
 let side = id / 4u;
 let pos = corner[id%4u] + vec2(f32(side)-1.0,0.0);
 var v:V;
 v.position=vec4(pos,0.0,1.0);
 v.color=select(vec4(1.0,0.0,0.0,0.5),vec4(0.0,0.0,1.0,0.5),side==1u);
 return v;
}
@fragment fn fs(v:V) -> @location(0) vec4<f32> {return v.color;}`

func exercise(out string) (err error) {
	d, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		return err
	}
	var resources []gfx.Resource
	defer func() {
		for i := len(resources) - 1; i >= 0; i-- {
			err = errors.Join(err, d.Release(resources[i]))
		}
		err = errors.Join(err, d.Close())
	}()
	caps := d.Caps()
	if caps.Backend != gfx.BackendVulkan || d.FellBack() != nil {
		return errors.New("unexpected fallback")
	}
	multi := caps.Features.Has(gfx.FeatureMultiDrawIndirect)
	enc := json.NewEncoder(os.Stdout)
	if err = enc.Encode(map[string]any{"caps": caps, "multi_draw": multi, "bc": caps.Features.Has(gfx.FeatureTextureCompressionBC)}); err != nil {
		return err
	}
	buffer := func(use gfx.BufferUsage, words ...uint32) (gfx.BufferID, error) {
		data := make([]byte, len(words)*4)
		for i, v := range words {
			binary.LittleEndian.PutUint32(data[i*4:], v)
		}
		b, e := d.CreateBuffer(&gfx.BufferDesc{Size: uint64(len(data)), Usage: use | gfx.BufferCopyDst})
		if e != nil {
			return 0, e
		}
		resources = append(resources, b.Resource())
		return b, d.WriteBuffer(b, 0, data)
	}
	idx, err := buffer(gfx.BufferIndex, 0, 1, 2, 2, 1, 3, 4, 5, 6, 6, 5, 7)
	if err != nil {
		return err
	}
	args, err := buffer(gfx.BufferIndirect, 6, 1, 0, 0, 0, 6, 1, 6, 0, 0)
	if err != nil {
		return err
	}
	shader, err := d.CreateShader(&gfx.ShaderDesc{Label: "indirect stripes", WGSL: stripes})
	if err != nil {
		return err
	}
	resources = append(resources, shader.Resource())
	pipe, err := d.CreatePipeline(&gfx.PipelineDesc{Shader: shader, VertexEntry: "vs", FragmentEntry: "fs", ColorFormat: gfx.FormatRGBA8Unorm, Blend: gfx.BlendAlpha})
	if err != nil {
		return err
	}
	resources = append(resources, pipe.Resource())
	const w, h = 128, 64
	tex, err := d.CreateTexture(&gfx.TextureDesc{Width: w, Height: h, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		return err
	}
	resources = append(resources, tex.Resource())
	var reference []byte
	for _, mode := range []string{"loop", "multi"} {
		if mode == "multi" && !multi {
			break
		}
		var l gfx.CommandList
		l.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: tex, Clear: gfx.Color{G: 1, A: 1}}})
		l.SetPipeline(pipe)
		l.SetIndexBuffer(idx, gfx.IndexUint32, 0)
		if mode == "multi" {
			l.MultiDrawIndexedIndirect(args, 0, 2)
		} else {
			l.DrawIndexedIndirect(args, 0)
			l.DrawIndexedIndirect(args, 20)
		}
		l.EndPass()
		submission, e := d.Submit(&l)
		if e != nil {
			return e
		}
		if e = d.Wait(submission); e != nil {
			return e
		}
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		if e = d.ReadTexture(tex, im.Pix); e != nil {
			return e
		}
		f, e := os.OpenFile(filepath.Join(out, mode+".png"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		if e = errors.Join(png.Encode(f, im), f.Close()); e != nil {
			return e
		}
		for y := range h {
			for x := range w {
				c := im.NRGBAAt(x, y)
				mixed, empty := c.R, c.B
				if x >= w/2 {
					mixed, empty = empty, mixed
				}
				if mixed < 127 || mixed > 128 || c.G < 127 || c.G > 128 || empty != 0 || c.A != 255 {
					return fmt.Errorf("%s pixel (%d,%d) = %v", mode, x, y, c)
				}
			}
		}
		if reference != nil && !bytes.Equal(reference, im.Pix) {
			return errors.New("multi draw differs from two draws")
		}
		reference = im.Pix
		if e = enc.Encode(map[string]any{"mode": mode, "pixels": w * h}); e != nil {
			return e
		}
	}
	return nil
}

func main() {
	if len(os.Args) != 2 {
		panic("output directory required")
	}
	if err := exercise(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

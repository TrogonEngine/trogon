package scene2d

import (
	_ "embed"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

//go:embed hdr2d.wgsl
var hdrWGSL string

const (
	hdrShader    = ShaderName + ".hdr"
	canvasFormat = gfx.FormatRGBA8Unorm // that of SDR: each draw stops at white
	underFormat  = gfx.FormatRGBA16Float

	hdrOut  = 1 // features of hdrShader
	hdrCopy = 2
)

func isHDR(out gfx.TextureFormat) bool {
	return out == gfx.FormatRGBA16Float || out == gfx.FormatRGB10A2Unorm
}

func hdrKey(features uint32, out gfx.TextureFormat) gfx.PipelineKey {
	return gfx.PipelineKey{Shader: hdrShader, Features: features, Topology: gfx.TriangleList, Cull: gfx.CullNone, Blend: gfx.BlendOpaque, ColorFormat: out}
}

func (p *Pass) registerHDR() error {
	return p.r.RegisterShader(&gfx.ShaderProgram{Name: hdrShader, WGSL: hdrWGSL, Features: []string{"OUT", "COPY"},
		VertexEntry: "vs_main", FragmentEntry: "fs_main", BindGroupLayouts: []gfx.BindGroupLayoutID{p.r.FrameLayout(), p.looks, p.looks}})
}

// hdrKeys are the copies of an HDR output.
func hdrKeys(out gfx.TextureFormat) []gfx.PipelineKey {
	return []gfx.PipelineKey{hdrKey(0, underFormat), hdrKey(hdrCopy, canvasFormat), hdrKey(hdrOut, out)}
}

// canvas is a texture of a view that holds sRGB values, with 1 for the UI
// luminance of the display.
type canvas struct {
	texture gfx.TextureID
	group   gfx.BindGroupID
}

func (c *canvas) free(r gfx.Renderer) {
	r.Defer(c.group.Resource())
	r.Defer(c.texture.Resource())
	*c = canvas{}
}

// hdrView is what an HDR view takes to draw the scene.
type hdrView struct {
	w, h  uint32
	drawn canvas // the scene over the frame up to white; alpha is how much it covers
	under canvas // the frame alone
	from  gfx.TextureID
	group gfx.BindGroupID // of from, the view's output
}

func (v *hdrView) free(r gfx.Renderer) {
	v.drawn.free(r)
	v.under.free(r)
	r.Defer(v.group.Resource())
	*v = hdrView{}
}

func (p *Pass) createCanvas(c *canvas, w, h uint32, format gfx.TextureFormat) error {
	if c.group != 0 {
		return nil
	}
	dev := p.r.Device()
	t, err := dev.CreateTexture(&gfx.TextureDesc{Label: "scene2d.canvas", Width: w, Height: h, Format: format,
		Usage: gfx.TextureSampled | gfx.TextureRenderTarget, Tag: gfx.MemRenderTarget})
	if err != nil {
		return err
	}
	g, err := p.bind(dev, t, p.sampler)
	if err != nil {
		p.r.Defer(t.Resource())
		return err
	}
	c.texture, c.group = t, g
	return nil
}

// encodeHDR draws the scene on a canvas and puts it into the view's output.
// Blending PQ values, or linear light where SDR blends sRGB values, would give
// other colours than on an SDR display. What the canvas cannot hold of the
// frame comes back where the scene does not cover it.
func (p *Pass) encodeHDR(ctx *gfx.PassContext, at offsets, glow bool) error {
	for len(p.hdr) <= ctx.ViewIndex {
		p.hdr = append(p.hdr, hdrView{})
	}
	v := &p.hdr[ctx.ViewIndex]
	if v.w != ctx.Width || v.h != ctx.Height {
		v.free(p.r)
		v.w, v.h = ctx.Width, ctx.Height
	}
	if err := p.createCanvas(&v.drawn, v.w, v.h, canvasFormat); err != nil {
		return err
	}
	if err := p.createCanvas(&v.under, v.w, v.h, underFormat); err != nil {
		return err
	}
	if v.from != ctx.Color {
		p.r.Defer(v.group.Resource())
		v.from, v.group = 0, 0
		g, err := p.bind(p.r.Device(), ctx.Color, p.sampler)
		if err != nil {
			return err
		}
		v.from, v.group = ctx.Color, g
	}
	if ctx.ColorLoad == gfx.LoadClear {
		// The clear colour is a value of the output, not one of the canvas.
		ctx.Cmds.BeginPass(gfx.RenderPassDesc{Label: hdrShader, Color: gfx.ColorAttachment{Target: ctx.Color, Load: gfx.LoadClear, Clear: ctx.ClearColor}})
		ctx.Cmds.EndPass()
		ctx.ColorLoad = gfx.LoadKeep
	}
	under := v.under.group
	if err := p.copyHDR(ctx, v.under.texture, hdrKey(0, underFormat), v.group, p.plain); err != nil {
		return err
	}
	if err := p.copyHDR(ctx, v.drawn.texture, hdrKey(hdrCopy, canvasFormat), under, p.plain); err != nil {
		return err
	}
	out, format := ctx.Color, ctx.ColorFormat
	ctx.Color, ctx.ColorFormat = v.drawn.texture, canvasFormat
	err := p.encode(ctx, at, glow)
	ctx.Color, ctx.ColorFormat = out, format
	if err != nil {
		return err
	}
	return p.copyHDR(ctx, out, hdrKey(hdrOut, format), v.drawn.group, under)
}

func (p *Pass) copyHDR(ctx *gfx.PassContext, to gfx.TextureID, key gfx.PipelineKey, from, under gfx.BindGroupID) error {
	pipe, err := ctx.Pipelines.Get(key)
	if err != nil {
		return err
	}
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: hdrShader, Color: gfx.ColorAttachment{Target: to, Load: gfx.LoadClear}, Width: ctx.Width, Height: ctx.Height})
	c.SetPipeline(pipe)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, from)
	c.SetBindGroup(2, under)
	c.Draw(3, 1, 0, 0)
	c.EndPass()
	return nil
}

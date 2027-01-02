package scene2d

import (
	_ "embed"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

//go:embed glow2d.wgsl
var glowWGSL string

const (
	glowFormat = gfx.FormatRGBA16Float
	glowSizes  = 6 // pictures, each half as large as the one before
)

// glowStep is a program of glow2d.wgsl.
type glowStep string

const (
	glowDown glowStep = ShaderName + ".glow.down"
	glowUp   glowStep = ShaderName + ".glow.up"
	glowOut  glowStep = ShaderName + ".glow.out"
)

func (s glowStep) key(out gfx.TextureFormat) gfx.PipelineKey {
	if s == glowOut && isHDR(out) {
		out = canvasFormat // the view's glow goes on the canvas
	}
	k := gfx.PipelineKey{Shader: string(s), Topology: gfx.TriangleList, Cull: gfx.CullNone, Blend: gfx.BlendAdditive, ColorFormat: out}
	if s == glowDown {
		k.Blend = gfx.BlendOpaque
	}
	if out.IsSRGB() {
		k.Features = 1
	}
	return k
}

// glowing is the key of a sprite or tile pipeline that draws what glows.
func glowing(k gfx.PipelineKey) gfx.PipelineKey {
	k.Features, k.ColorFormat = 2, glowFormat
	return k
}

func glowKeys(out gfx.TextureFormat) []gfx.PipelineKey {
	return []gfx.PipelineKey{glowing(Key(glowFormat)), glowing(tileKeyOf(glowFormat)), glowDown.key(glowFormat), glowUp.key(glowFormat), glowOut.key(out)}
}

// glowView is a view's pictures: the first is half the view's size.
type glowView struct {
	textures []gfx.TextureID
	groups   []gfx.BindGroupID
	sizes    [][2]uint32
}

func (p *Pass) registerGlow() error {
	for step, entry := range map[glowStep]string{glowDown: "fs_down", glowUp: "fs_up", glowOut: "fs_out"} {
		if err := p.r.RegisterShader(&gfx.ShaderProgram{Name: string(step), WGSL: glowWGSL, Features: []string{"LINEAR_OUT"},
			VertexEntry: "vs_main", FragmentEntry: entry, BindGroupLayouts: []gfx.BindGroupLayoutID{p.looks}}); err != nil {
			return err
		}
	}
	return nil
}

func (p *Pass) freeGlow() {
	for i := range p.glow {
		p.glow[i].free(p.r)
	}
	p.glow = nil
}

func (g *glowView) free(r gfx.Renderer) {
	for _, b := range g.groups {
		r.Defer(b.Resource())
	}
	for _, t := range g.textures {
		r.Defer(t.Resource())
	}
	*g = glowView{}
}

func (p *Pass) glowView(index int, w, h uint32) (*glowView, error) {
	for len(p.glow) <= index {
		p.glow = append(p.glow, glowView{})
	}
	g := &p.glow[index]
	// All later levels depend only on the first rounded half-size.
	if len(g.sizes) != 0 && g.sizes[0] == [2]uint32{max(1, (w+1)/2), max(1, (h+1)/2)} {
		return g, nil
	}
	g.free(p.r)
	dev := p.r.Device()
	for tw, th := w, h; len(g.textures) < glowSizes && (len(g.textures) == 0 || min(tw, th) > 2); {
		tw, th = max(1, (tw+1)/2), max(1, (th+1)/2)
		t, err := dev.CreateTexture(&gfx.TextureDesc{Label: "scene2d.glow", Width: tw, Height: th, Format: glowFormat,
			Usage: gfx.TextureSampled | gfx.TextureRenderTarget, Tag: gfx.MemRenderTarget})
		if err != nil {
			g.free(p.r)
			return nil, err
		}
		g.textures, g.sizes = append(g.textures, t), append(g.sizes, [2]uint32{tw, th})
		b, err := p.bind(dev, t, p.sampler)
		if err != nil {
			g.free(p.r)
			return nil, err
		}
		g.groups = append(g.groups, b)
	}
	return g, nil
}

// encodeGlow adds the glow to the view, over all that the scene drew.
func (p *Pass) encodeGlow(ctx *gfx.PassContext, at offsets) error {
	g, err := p.glowView(ctx.ViewIndex, ctx.Width, ctx.Height)
	if err != nil {
		return err
	}
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: "scene2d.glow", Color: gfx.ColorAttachment{Target: g.textures[0], Load: gfx.LoadClear},
		Width: g.sizes[0][0], Height: g.sizes[0][1]})
	err = p.draw(ctx, at, true)
	c.EndPass()
	if err != nil {
		return err
	}
	step := func(s glowStep, from int, to gfx.TextureID, size [2]uint32, format gfx.TextureFormat, load gfx.LoadOp) error {
		pipe, err := ctx.Pipelines.Get(s.key(format))
		if err != nil {
			return err
		}
		c.BeginPass(gfx.RenderPassDesc{Label: string(s), Color: gfx.ColorAttachment{Target: to, Load: load}, Width: size[0], Height: size[1]})
		c.SetPipeline(pipe)
		c.SetBindGroup(0, g.groups[from])
		c.Draw(3, 1, 0, 0)
		c.EndPass()
		return nil
	}
	last := len(g.textures) - 1
	for i := range last {
		if err := step(glowDown, i, g.textures[i+1], g.sizes[i+1], glowFormat, gfx.LoadClear); err != nil {
			return err
		}
	}
	for i := last; i > 0; i-- {
		if err := step(glowUp, i, g.textures[i-1], g.sizes[i-1], glowFormat, gfx.LoadKeep); err != nil {
			return err
		}
	}
	return step(glowOut, 0, ctx.Color, [2]uint32{ctx.Width, ctx.Height}, ctx.ColorFormat, gfx.LoadKeep)
}

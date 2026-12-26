package render

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

const (
	liquidLightShader  = "trogon.liquid_light"
	liquidNearShader   = "trogon.liquid_near"
	liquidThickShader  = "trogon.liquid_thick"
	liquidAcrossShader = "trogon.liquid_across"
	liquidDownShader   = "trogon.liquid_down"
	liquidTidyShader   = "trogon.liquid_tidy"
	liquidShader       = "trogon.liquid"
	liquidVolumeShader = "trogon.liquid_volumes"
	liquidDepthShader  = "trogon.liquid_depth"

	// Liquids cover the finished solid scene, fog included. Glass, smoke
	// and particles sort against them by depth.
	passLiquid gfx.PassOrder = 285

	liquidSmoothing = 2 // passes over the depth, each across and down
)

func liquidGroups(l *layouts) []gfx.BindGroupLayoutID {
	return []gfx.BindGroupLayoutID{l.frame, l.aoPass, l.liquidPass, l.liquidLook}
}
func liquidShadeGroups(l *layouts) []gfx.BindGroupLayoutID {
	return []gfx.BindGroupLayoutID{l.frame, l.litPass, l.liquidPass, l.liquidLook}
}

func liquidVolumeGroups(l *layouts) []gfx.BindGroupLayoutID {
	return []gfx.BindGroupLayoutID{l.frame, l.litPass, l.liquidVolumes, l.liquidLook}
}

func liquidVolumeLayout() gfx.BindGroupLayoutDesc {
	desc := layoutLiquidVolumePass()
	desc.Entries = append(layoutLiquidPass().Entries, desc.Entries...)
	return desc
}

func liquidVertexLayout() []gfx.VertexBufferLayout {
	return []gfx.VertexBufferLayout{{Stride: 16, Instance: true, Attributes: []gfx.VertexAttribute{{Format: gfx.VertexFloat32x4}}}}
}

func liquidDepthKey(shader string, compare bool) gfx.PipelineKey {
	k := fullscreenKey(shader, 0, 0)
	k.Depth = gfx.DepthState{Format: gfx.DepthFormatDefault, Compare: gfx.CompareAlways, Write: true}
	if compare {
		k.Depth = gfx.ReverseZDepth(true)
	}
	return k
}

func liquidThickKey() gfx.PipelineKey {
	k := fullscreenKey(liquidThickShader, 0, hdrFormat)
	k.Blend = gfx.BlendAdditive
	return k
}

func liquidKey() gfx.PipelineKey {
	k := fullscreenKey(liquidShader, 0, hdrFormat)
	k.Blend = gfx.BlendAlpha
	k.Depth = gfx.ReverseZDepth(true)
	return k
}

// liquidTargets are what liquids need in each view that shows one.
type liquidTargets struct {
	near, swap, thick, shadow gfx.TextureID
	blank, full               gfx.BindGroupID // the swap depth alone; the near depth, thickness and scene
	volumes                   gfx.BindGroupID
	pool                      gfx.BufferID
	order                     []liquidItem
}

func (g *liquidTargets) free(r *Renderer) {
	for _, t := range []gfx.TextureID{g.near, g.swap, g.thick, g.shadow} {
		r.Defer(t.Resource())
	}
	r.Defer(g.blank.Resource())
	r.Defer(g.full.Resource())
	r.Defer(g.volumes.Resource())
	*g = liquidTargets{order: g.order[:0]}
}

func (g *liquidTargets) create(r *Renderer, t *viewTargets) (err error) {
	if g.full != 0 {
		return nil
	}
	defer func() {
		if err != nil {
			g.free(r)
		}
	}()
	for _, d := range []struct {
		to     *gfx.TextureID
		name   string
		w, h   uint32
		format gfx.TextureFormat
	}{{&g.shadow, "shadow", 512, 512, hdrFormat}, {&g.near, "near", t.bw, t.bh, gfx.DepthFormatDefault}, {&g.swap, "swap", t.bw, t.bh, gfx.DepthFormatDefault}, {&g.thick, "thick", (t.bw + 1) / 2, (t.bh + 1) / 2, hdrFormat}} {
		if *d.to, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "liquid." + d.name, Width: d.w, Height: d.h, Format: d.format,
			Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget}); err != nil {
			return err
		}
	}
	for _, d := range []struct {
		to *gfx.BindGroupID
		b  liquidPassBindings
	}{{&g.blank, liquidPassBindings{LiquidShadow: r.shared.white, LiquidDepth: g.swap, LiquidThick: r.shared.white, LiquidScene: r.shared.white}},
		{&g.full, liquidPassBindings{LiquidShadow: g.shadow, LiquidDepth: g.near, LiquidThick: g.thick, LiquidScene: t.refraction}}} {
		if *d.to, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "liquid.view", Layout: r.lay.liquidPass, Entries: d.b.entries()}); err != nil {
			return err
		}
	}
	return nil
}

// The shared volume pool can grow independently of the view targets.
func (g *liquidTargets) bindVolumes(r *Renderer, t *viewTargets) error {
	s := &r.plumes
	if g.volumes != 0 && g.pool == s.pool {
		return nil
	}
	view := liquidPassBindings{LiquidShadow: g.shadow, LiquidDepth: g.near, LiquidThick: g.thick, LiquidScene: t.refraction}
	media := liquidVolumePassBindings{Plumes: s.uniform, PlumePool: s.pool, PlumeLight: s.light}
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "liquid.volumes", Layout: r.lay.liquidVolumes,
		Entries: append(view.entries(), media.entries()...)})
	if err != nil {
		return err
	}
	r.Defer(g.volumes.Resource())
	g.volumes, g.pool = group, s.pool
	return nil
}

type liquidPass struct{ r *Renderer }

func (liquidPass) Name() string     { return "liquid" }
func (liquidPass) OwnTargets() bool { return true }

func (p liquidPass) Encode(ctx *gfx.PassContext) error {
	r := p.r
	if len(r.liquids.drawn) == 0 {
		return nil
	}
	t := r.cur
	g := &t.liquid
	g.order = g.order[:0]
	for _, l := range r.liquids.drawn {
		if t.frustum.contains(mgl32.Vec4{l.center[0], l.center[1], l.center[2], l.reach}) {
			g.order = append(g.order, l)
		}
	}
	if len(g.order) == 0 {
		return nil
	}
	surface := r.sceneKey(liquidKey(), true)
	// A reflected ray can see volumes outside the camera frustum.
	volumes := len(r.plumes.drawn) != 0
	if volumes {
		surface.Shader, surface.Features = liquidVolumeShader, 1
	}
	surface.Depth.Write = true // blended, yet as solid as water gets
	keys := []gfx.PipelineKey{liquidDepthKey(liquidNearShader, true), liquidThickKey(), liquidDepthKey(liquidAcrossShader, false),
		liquidDepthKey(liquidDownShader, false), liquidDepthKey(liquidTidyShader, false), surface}
	if ctx.Samples > 1 {
		keys = append(keys, liquidDepthKey(liquidDepthShader, true))
	}
	sun := r.frame.SunDir[3] > 0
	if sun {
		key := liquidThickKey()
		key.Shader = liquidLightShader
		keys = append(keys, key)
	}
	var pipes [8]gfx.PipelineID
	ready := true
	for i, k := range keys {
		id, ok, failed := r.optional(k)
		if failed {
			return errBuiltinFailed
		}
		pipes[i], ready = id, ready && ok
	}
	if !ready {
		return nil
	}
	// The far ones first: those in front show them through.
	eye := ctx.View.View.Inv().Col(3).Vec3()
	slices.SortStableFunc(g.order, func(a, b liquidItem) int {
		return cmp.Compare(b.center.Sub(eye).Len()-b.reach, a.center.Sub(eye).Len()-a.reach)
	})
	c := ctx.Cmds
	for _, l := range g.order {
		if ok, err := r.snapshotScene(ctx); err != nil || !ok {
			return err
		}
		if err := g.create(r, t); err != nil {
			return err
		}
		r.stats.Liquids.Drawn++
		depth := func(label string, to gfx.TextureID, load gfx.LoadOp) gfx.RenderPassDesc {
			return gfx.RenderPassDesc{Label: label, Width: t.w, Height: t.h, HasDepth: true, Depth: gfx.DepthAttachment{Target: to, Load: load, Clear: gfx.DepthClearReverseZ}}
		}
		draw := func(desc gfx.RenderPassDesc, pipe gfx.PipelineID, scene, view gfx.BindGroupID, spheres bool) {
			c.BeginPass(desc)
			c.SetPipeline(pipe)
			c.SetBindGroup(0, ctx.FrameGroup)
			c.SetBindGroup(1, scene)
			c.SetBindGroup(2, view)
			c.SetBindGroup(3, l.lookGroup)
			if spheres {
				place, used := l.shown()
				c.SetVertexBuffer(0, place, 0)
				c.Draw(6, used, 0, 0)
			} else {
				c.Draw(6, 1, 0, 0)
			}
			c.EndPass()
		}
		if sun {
			draw(gfx.RenderPassDesc{Label: "liquid.shadow", Width: 512, Height: 512, Color: gfx.ColorAttachment{Target: g.shadow, Load: gfx.LoadClear}}, pipes[len(keys)-1], t.aoGroup, g.blank, true)
		}
		draw(depth("liquid.near", g.near, gfx.LoadClear), pipes[0], t.aoGroup, g.blank, true)
		draw(gfx.RenderPassDesc{Label: "liquid.thick", Width: (t.w + 1) / 2, Height: (t.h + 1) / 2, Color: gfx.ColorAttachment{Target: g.thick, Load: gfx.LoadClear}},
			pipes[1], t.aoGroup, g.blank, true)
		for range liquidSmoothing {
			draw(depth("liquid.across", g.swap, gfx.LoadClear), pipes[2], t.aoGroup, g.full, false)
			draw(depth("liquid.down", g.near, gfx.LoadClear), pipes[3], t.aoGroup, g.blank, false)
		}
		draw(depth("liquid.tidy", g.swap, gfx.LoadClear), pipes[4], t.aoGroup, g.full, false)
		draw(depth("liquid.tidy", g.near, gfx.LoadClear), pipes[4], t.aoGroup, g.blank, false)
		ctx.ColorLoad, ctx.DepthLoad = gfx.LoadKeep, gfx.LoadKeep
		view := g.full
		if volumes {
			if err := g.bindVolumes(r, t); err != nil {
				return err
			}
			view = g.volumes
		}
		draw(r.viewPass(ctx), pipes[5], t.litGroup, view, false)
		if ctx.Samples > 1 {
			draw(depth("liquid.depth", t.depth, gfx.LoadKeep), pipes[6], t.litGroup, g.full, false)
		}
	}
	return nil
}

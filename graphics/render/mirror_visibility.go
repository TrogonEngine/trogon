package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// The reflection's depth buffer doubles as a mask. Only texels which
// visible water can actually sample need the reflected material shaders.
// Every view computes its own coverage, without CPU readback or history.
type mirrorVisibility struct {
	layout            gfx.BindGroupLayoutID
	reset, mark, mask gfx.PipelineID
	group             gfx.BindGroupID
	uv                gfx.TextureID
	tiles             gfx.BufferID
	failed            bool
}

const mirrorTileCount = 64 * 32 // matches mirror_compute.wgsl and mirror_tiles.wgsl

func mirrorReceiverKey() gfx.PipelineKey {
	const receiver = 1 // MIRROR_RECEIVER is the first feature of oceanShader.
	return materialKey(oceanShader, receiver, gfx.FormatRG16Float)
}

func (r *Renderer) canTileMirror(m *material) bool {
	return m.mirror != nil && m.lit.Shader == oceanShader && m.mirror.size >= 1024 &&
		!r.cfg.NoInstanceCulling && !r.low() && !r.msaa() && r.dev.Caps().Backend == gfx.BackendVulkan &&
		r.limits.MaxStorageBuffersPerShaderStage >= 1
}

func (s *mirrorVisibility) free(r *Renderer) {
	r.Defer(s.group.Resource())
	r.Defer(s.tiles.Resource())
	r.Defer(s.uv.Resource())
	r.Defer(s.reset.Resource())
	r.Defer(s.mark.Resource())
	r.Defer(s.mask.Resource())
	r.Defer(s.layout.Resource())
	*s = mirrorVisibility{}
}

func (s *mirrorVisibility) init(r *Renderer, t *viewTargets) error {
	var err error
	desc := layoutMirrorCompute()
	if s.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
		return err
	}
	if err = r.computePipelines("mirror_compute.wgsl", "trogon.mirror", []gfx.BindGroupLayoutID{r.lay.frame, s.layout}, map[string]*gfx.PipelineID{"cs_reset": &s.reset, "cs_mark": &s.mark}); err != nil {
		return err
	}
	text, _ := builtinFile("mirror_tiles.wgsl")
	sh, err := createBuiltinShader(r.dev, &gfx.ShaderDesc{Label: "ocean.tiles", WGSL: text})
	if err != nil {
		return err
	}
	defer r.Defer(sh.Resource())
	s.mask, err = r.dev.CreatePipeline(&gfx.PipelineDesc{Label: "ocean.tiles", Shader: sh, VertexEntry: "vs_tiles",
		VertexBuffers: []gfx.VertexBufferLayout{{Instance: true, Stride: 4, Attributes: []gfx.VertexAttribute{{Format: gfx.VertexUint32, Location: 0}}}},
		Topology:      gfx.TriangleList, Cull: gfx.CullNone, Depth: gfx.DepthState{Format: gfx.DepthFormatDefault, Write: true, Compare: gfx.CompareAlways}})
	if err != nil {
		return err
	}
	s.uv, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "ocean.receiver", Width: t.bw, Height: t.bh, Format: gfx.FormatRG16Float, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
	if err != nil {
		return err
	}
	s.tiles, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "ocean.tiles", Size: 4 * mirrorTileCount, Usage: gfx.BufferStorage | gfx.BufferVertex, Tag: gfx.MemInstance})
	if err != nil {
		return err
	}
	b := mirrorComputeBindings{MirrorUvs: s.uv, MirrorTiles: s.tiles}
	s.group, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "ocean.visibility", Layout: s.layout, Entries: b.entries()})
	return err
}

// Only the single-sample raster path consumes this depth. Keep the ordinary
// capture for MSAA, other water shaders and small or sloping reflections.
func (r *Renderer) testMirror(ctx *gfx.PassContext, water batch, mat *material) *mirrorVisibility {
	t, c := r.cur, ctx.Cmds
	s := &t.mirrorVisibility
	if s.failed || !r.canTileMirror(mat) || mat.mirror.reaches[0].from.Width != 0 ||
		r.stereo.on || r.stereo.active || t.rates.on || t.rtOn || t.path.mode != gfx.TracedLightOff ||
		ctx.DepthTarget != t.depth ||
		water.cameraSlot != 0 || water.fading || water.count != 1 ||
		water.job >= 0 && r.cull.active {
		return nil
	}
	if uint64(max((ctx.Width+7)/8, (ctx.Height+7)/8, mirrorTileCount/64)) > r.limits.MaxComputeWorkgroupsPerDimension ||
		r.checkWorkgroup("ocean", 8, 8) != nil || r.checkWorkgroup("ocean", 64, 1) != nil {
		return nil
	}
	_, mesh, ok := r.batchObjects(water)
	if !ok {
		return nil
	}
	key := mirrorReceiverKey()
	pipe, ok, _ := r.readyFor(key, water.mirrored)
	if !ok {
		return nil
	}
	if s.group == 0 {
		if r.StreamingHeadroom() < uint64(t.bw)*uint64(t.bh)*4+mirrorTileCount*4 {
			return nil
		}
		if err := s.init(r, t); err != nil {
			s.free(r)
			s.failed = true
			r.log.Warn("render: using direct ocean reflections", "err", err)
			return nil
		}
	}
	c.BeginPass(gfx.RenderPassDesc{Label: "ocean.receiver", Width: ctx.Width, Height: ctx.Height, HasDepth: true,
		Color: gfx.ColorAttachment{Target: s.uv, Load: gfx.LoadClear, Clear: gfx.Color{R: -1, G: -1}},
		Depth: gfx.DepthAttachment{Target: t.depth, Load: gfx.LoadKeep}})
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, t.litGroup)
	c.SetPipeline(pipe)
	c.SetBindGroup(2, mat.group)
	r.drawBatch(water, mesh, drawDirect)
	c.EndPass()
	c.BeginCompute()
	c.SetPipeline(s.reset)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, s.group)
	c.Dispatch(mirrorTileCount/64, 1, 1)
	c.EndPass()
	c.BeginCompute()
	c.SetPipeline(s.mark)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, s.group)
	c.Dispatch((ctx.Width+7)/8, (ctx.Height+7)/8, 1)
	c.EndPass()
	return s
}

func (s *mirrorVisibility) prime(c *gfx.CommandList, m *oceanMirror) {
	c.BeginPass(gfx.RenderPassDesc{Label: "ocean.tiles", Width: m.size, Height: m.size / 2, HasDepth: true,
		Depth: gfx.DepthAttachment{Target: m.depth, Load: gfx.LoadClear, Clear: 1}})
	c.SetPipeline(s.mask)
	c.SetVertexBuffer(0, s.tiles, 0)
	c.Draw(6, mirrorTileCount, 0, 0)
	c.EndPass()
}

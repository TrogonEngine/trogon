package render

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	stereoDrawShader  = "god3.stereo"
	stereoDepthShader = "god3.stereo.depth"
	stereoColorShader = "god3.stereo.color"
)

// StereoStats describes the shared geometry pass of the last RenderStereo.
// Visible counts instances after each eye's own sphere test. An instance
// visible to both eyes contributes to both counts and one indexed draw.
type StereoStats struct {
	SharedDraws int
	Visible     [2]int
}

type stereoState struct {
	on, active    bool
	stats         StereoStats
	width, height uint32
	color, depth  gfx.TextureID
	eyes          gfx.BindGroupID
	instances     gfx.BufferID
	capacity      int
	packed        []byte
	batches       []batch
	shared        []bool
}

// StereoStats returns zero shared draws when both views used the usual passes.
func (r *Renderer) StereoStats() StereoStats { return r.stereo.stats }

// RenderStereo renders a left and right camera in packet order. Two equal
// offscreen views at native scale with AAOff can share rigid, opaque unlit
// batches. Lighting, post effects and transparency remain local to each eye.
// Other configurations use the ordinary two-view path.
func (r *Renderer) RenderStereo(p *gfx.FramePacket) error {
	s := &r.stereo
	s.stats = StereoStats{}
	if r.closed {
		return gfx.ErrClosed
	}
	if p == nil || len(p.Views) != 2 {
		return fmt.Errorf("render: stereo needs exactly two views")
	}
	a, b := &p.Views[0], &p.Views[1]
	if !r.builtins || r.aa != AAOff || r.table.on || len(p.Portals) > 0 ||
		a.Target != gfx.TargetOffscreen || b.Target != gfx.TargetOffscreen ||
		a.Width == 0 || a.Height == 0 || a.Width != b.Width || a.Height != b.Height ||
		uint64(a.Width)*2 > r.limits.MaxTextureDimension2D ||
		r.ViewScale(0, a.Width, a.Height) != 1 || r.ViewScale(1, b.Width, b.Height) != 1 {
		return r.Render(p)
	}
	if err := r.PrewarmStereo(); err != nil {
		return err
	}
	s.on = true
	defer func() { s.on, s.active = false, false }()
	return r.Render(p)
}

func stereoDrawKey() gfx.PipelineKey {
	key := materialKey(stereoDrawShader, 0, hdrFormat)
	key.Depth = gfx.ReverseZDepth(true)
	return key
}

func stereoCopyKey(eye int, depth bool) gfx.PipelineKey {
	if depth {
		return gfx.PipelineKey{Shader: stereoDepthShader, Features: uint32(eye), Topology: gfx.TriangleList, Depth: gfx.ReverseZDepth(true)}
	}
	k := fullscreenKey(stereoColorShader, uint32(eye), hdrFormat)
	k.Depth = gfx.ReverseZDepth(false)
	return k
}

// PrewarmStereo prepares the paired draw and the two depth and color resolves.
func (r *Renderer) PrewarmStereo() error {
	if r.closed {
		return gfx.ErrClosed
	}
	k := stereoDrawKey()
	return r.cache.Prewarm(k, mirrorKey(k), stereoCopyKey(0, true), stereoCopyKey(1, true), stereoCopyKey(0, false), stereoCopyKey(1, false))
}

func (s *stereoState) releaseTargets(r *Renderer) {
	r.Defer(s.eyes.Resource())
	r.Defer(s.color.Resource())
	r.Defer(s.depth.Resource())
	s.eyes, s.color, s.depth = 0, 0, 0
}

func (s *stereoState) release(r *Renderer) {
	s.releaseTargets(r)
	r.Defer(s.instances.Resource())
	*s = stereoState{}
}

func (s *stereoState) ensure(r *Renderer, w, h uint32) error {
	if len(s.packed) > s.capacity {
		buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "stereo.instances", Size: uint64(len(s.packed)), Usage: gfx.BufferVertex | gfx.BufferCopyDst, Tag: gfx.MemInstance})
		if err != nil {
			return err
		}
		r.Defer(s.instances.Resource())
		s.instances, s.capacity = buf, len(s.packed)
	}
	if err := r.dev.WriteBuffer(s.instances, 0, s.packed); err != nil {
		return err
	}
	if s.eyes != 0 && s.width == w && s.height == h {
		return nil
	}
	s.releaseTargets(r)
	desc := gfx.TextureDesc{Label: "stereo.color", Width: 2 * w, Height: h, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget}
	var err error
	if s.color, err = r.dev.CreateTexture(&desc); err != nil {
		return err
	}
	desc.Label, desc.Format = "stereo.depth", gfx.DepthFormatDefault
	if s.depth, err = r.dev.CreateTexture(&desc); err != nil {
		return err
	}
	bindings := stereoCopyPassBindings{StereoColor: s.color, StereoDepth: s.depth}
	s.eyes, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "stereo.eyes", Layout: r.lay.stereoCopy, Entries: bindings.entries()})
	s.width, s.height = w, h
	return err
}

// pack walks each candidate once. The fade lane is unused on these batches.
// Leave r.instData untouched for shadows, picking and subsequent mono views.
func (s *stereoState) pack(r *Renderer, right *gfx.View) {
	frusta := [2]instanceCamera{r.cur.frustum, cameraFrustum(clippedProj(right).Mul4(right.View), false)}
	s.shared = slices.Grow(s.shared[:0], len(r.batches))[:len(r.batches)]
	clear(s.shared)
	s.packed, s.batches = s.packed[:0], s.batches[:0]
	for i, b := range r.batches {
		if b.shadowOnly || b.cameraSlot != 0 || b.morphed || b.fading || (b.job >= 0 && r.cull.active) {
			continue
		}
		mat, mesh, ok := r.batchObjects(b)
		if !ok || mesh.extra || mesh.joints != 0 || mat.blend || mat.mask || mat.extra != 0 ||
			mat.lit.Shader != LitShader || mat.lit.Features != LitUnlit || mat.lit.Cull != gfx.CullBack {
			continue
		}
		first := uint32(len(s.packed) / instanceStride)
		for j := range b.count {
			index := b.first + j
			sphere := r.spheres[r.order[index]]
			for eye := range frusta {
				if !frusta[eye].contains(sphere) {
					continue
				}
				src := int(index) * instanceStride
				offset := len(s.packed)
				s.packed = append(s.packed, r.instData[src:src+instanceStride]...)
				putF32(s.packed[offset+92:], float32(eye))
				s.stats.Visible[eye]++
			}
		}
		b.first, b.count = first, uint32(len(s.packed)/instanceStride)-first
		if b.count > 0 {
			s.shared[i] = true
			s.batches = append(s.batches, b)
		}
	}
}

func (r *Renderer) drawStereoPair(ctx *gfx.PassContext) error {
	s := &r.stereo
	if r.cur.path.mode != gfx.TracedLightOff || r.sceneScale() != 1 || r.ViewScale(1, ctx.Width, ctx.Height) != 1 {
		return nil
	}
	s.pack(r, &ctx.Packet.Views[1])
	if len(s.batches) == 0 {
		return nil
	}
	if uint64(len(s.packed)) > r.limits.MaxBufferSize {
		s.stats = StereoStats{}
		return nil
	}
	if err := s.ensure(r, ctx.Width, ctx.Height); err != nil {
		return err
	}
	key := stereoDrawKey()
	regular, err := r.cache.Get(key)
	if err != nil {
		return err
	}
	mirrored, err := r.cache.Get(mirrorKey(key))
	if err != nil {
		return err
	}
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: "stereo.geometry", Width: 2 * ctx.Width, Height: ctx.Height,
		Color: gfx.ColorAttachment{Target: s.color, Load: gfx.LoadClear}, HasDepth: true,
		Depth: gfx.DepthAttachment{Target: s.depth, Load: gfx.LoadClear, Clear: gfx.DepthClearReverseZ}})
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, r.cur.litGroup)
	var bound gfx.PipelineID
	for _, b := range s.batches {
		pipe := regular
		if b.mirrored {
			pipe = mirrored
		}
		if bound != pipe {
			c.SetPipeline(pipe)
			bound = pipe
		}
		mat, mesh, _ := r.batchObjects(b)
		c.SetBindGroup(2, mat.group)
		c.SetVertexBuffer(0, mesh.vbuf, 0)
		r.drawRange(b, mesh, s.instances)
	}
	c.EndPass()
	s.stats.SharedDraws = len(s.batches)
	s.active = true
	return nil
}

func (r *Renderer) resolveStereo(ctx *gfx.PassContext, depth bool) error {
	pipe, err := r.cache.Get(stereoCopyKey(ctx.ViewIndex, depth))
	if err != nil {
		return err
	}
	ctx.Cmds.SetPipeline(pipe)
	ctx.Cmds.SetBindGroup(0, r.stereo.eyes)
	ctx.Cmds.Draw(3, 1, 0, 0)
	return nil
}

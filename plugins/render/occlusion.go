package render

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
)

// Occlusion culling (decision 0018) runs in two phases a view, as the
// comment of shaders/cull.wgsl describes: the meshlets the view drew last
// frame first, then a depth pyramid of their depth, then every meshlet
// against it. Nothing is drawn that the pyramid does not hide, so a
// meshlet that comes into view is drawn the frame it does; the first
// phase only makes the pyramid useful.

// maxHzbLevels bounds the pyramid's levels (HzbInfo.levels): enough for a
// view of 65536 pixels a side.
const maxHzbLevels = 16

// occlusionTargets are a view's occlusion-culling objects.
type occlusionTargets struct {
	bw, bh uint32       // the targets' size the pyramid's objects are for
	w, h   uint32       // the view size its levels are for
	levels [][3]uint32  // first texel, width, height
	hzb    gfx.BufferID // the pyramid's texels
	info   gfx.BufferID // HzbInfo
	steps  gfx.BufferID // one HzbStep a level, stepStride apart
	build  []gfx.BindGroupID

	visible gfx.BufferID // a word a meshlet of this frame's jobs
	visCap  uint64       // visible's words
	group   gfx.BindGroupID

	// sig is the layout visible was written for (cullState.sig), and
	// lod each packet instance's level then; valid is false until it was.
	sig   uint64
	lod   []uint8
	valid bool
	on    bool // this frame culls by the pyramid
	data  []byte
	ones  []byte
}

// hzbLevels returns the pyramid's levels for a w by h view: half the
// view, rounded up, then half that, down to 1x1.
func hzbLevels(w, h uint32) [][3]uint32 {
	var l [][3]uint32
	var first uint32
	for {
		w, h = (w+1)/2, (h+1)/2
		l = append(l, [3]uint32{first, w, h})
		first += w * h
		if w == 1 && h == 1 || len(l) == maxHzbLevels {
			return l
		}
	}
}

// stepStride is the distance between the HzbSteps of the levels: the
// device's uniform offset alignment.
func (r *Renderer) stepStride() uint64 {
	return max(256, r.dev.Caps().Limits.MinUniformBufferOffsetAlignment)
}

// occlusionPyramid makes the view's pyramid objects for its targets'
// size bucket, if it has none, and lays out its levels for the view's
// size: the buffer holds the bucket's pyramid, so a view resized inside
// its bucket only rewrites the levels' steps.
func (r *Renderer) occlusionPyramid(t *viewTargets) error {
	o := &t.occ
	if o.hzb == 0 || o.bw != t.bw || o.bh != t.bh {
		if err := r.allocPyramid(t); err != nil {
			return err
		}
	}
	if o.w == t.w && o.h == t.h {
		return nil
	}
	o.w, o.h, o.valid = t.w, t.h, false
	o.levels = hzbLevels(t.w, t.h) // no more levels than the bucket's
	stride := r.stepStride()
	steps := make([]byte, uint64(len(o.levels))*stride)
	for k, l := range o.levels {
		s := gpuHzbStep{Src: [4]uint32{0, t.w, t.h, 1}, Dst: [4]uint32{l[0], l[1], l[2], 0}}
		if k > 0 {
			p := o.levels[k-1]
			s.Src = [4]uint32{p[0], p[1], p[2], 0}
		}
		s.Encode(steps[uint64(k)*stride:])
	}
	return r.dev.WriteBuffer(o.steps, 0, steps)
}

// allocPyramid makes the pyramid's buffers and per-level groups for the
// view's targets' size.
func (r *Renderer) allocPyramid(t *viewTargets) error {
	o := &t.occ
	o.freePyramid(r)
	o.bw, o.bh = t.bw, t.bh
	most := hzbLevels(t.bw, t.bh)
	last := most[len(most)-1]
	texels := uint64(last[0] + last[1]*last[2])
	var err error
	if o.hzb, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "occlusion.hzb", Size: texels * 4,
		Usage: gfx.BufferStorage, Tag: gfx.MemRenderTarget}); err != nil {
		return err
	}
	if o.info, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "occlusion.info", Size: gpuHzbInfoSize,
		Usage: gfx.BufferUniform | gfx.BufferCopyDst, Tag: gfx.MemRenderTarget}); err != nil {
		return err
	}
	stride := r.stepStride()
	n := uint64(len(most))
	if o.steps, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "occlusion.steps", Size: n * stride,
		Usage: gfx.BufferUniform | gfx.BufferCopyDst, Tag: gfx.MemRenderTarget}); err != nil {
		return err
	}
	for k := range n {
		b := hzbComputeBindings{HzbDepth: t.depth, HzbLevels: o.hzb, HzbStep: o.steps}
		e := b.entries()
		e[2].Offset = k * stride
		g, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "occlusion.build", Layout: r.lay.hzbCompute, Entries: e})
		if err != nil {
			return err
		}
		o.build = append(o.build, g)
	}
	return nil
}

// occlusionBegin readies the view's occlusion objects for this frame's
// jobs and writes its HzbInfo, before the first phase.
func (r *Renderer) occlusionBegin(t *viewTargets) error {
	o, c := &t.occ, &r.cull
	if err := r.occlusionPyramid(t); err != nil {
		return err
	}
	if o.visible == 0 || o.visCap < uint64(c.meshletCount) {
		if o.visible != 0 {
			r.Defer(o.visible.Resource())
		}
		o.visCap = max(o.visCap, 1024)
		for o.visCap < uint64(c.meshletCount) {
			o.visCap *= 2
		}
		var err error
		if o.visible, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "occlusion.visible", Size: o.visCap * 4,
			Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemMesh}); err != nil {
			return err
		}
		o.valid = false
		if o.group != 0 {
			r.Defer(o.group.Resource())
			o.group = 0
		}
	}
	if o.group == 0 {
		b := occlusionComputeBindings{OccHzb: o.hzb, OccInfo: o.info, OccVisible: o.visible}
		g, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "occlusion", Layout: r.lay.occlusionCompute, Entries: b.entries()})
		if err != nil {
			return err
		}
		o.group = g
	}
	o.on = !r.cfg.NoOcclusionCulling
	info := gpuHzbInfo{Size: mgl32.Vec4{float32(t.w), float32(t.h), 0, 0}}
	for k, l := range o.levels {
		info.Levels[k] = [4]uint32{l[0], l[1], l[2], 0}
	}
	info.Params[0] = uint32(len(o.levels))
	if o.valid && o.sig == c.sig && len(o.lod) == len(r.instLOD) {
		info.Params[1] = 1
		// An instance whose level changed has another level's meshlets in
		// its words: all visible, so the first phase draws it all.
		for k, pi := range c.jobInst {
			if o.lod[pi] == r.instLOD[pi] {
				continue
			}
			n := 4 * int(c.jobWords[k])
			for len(o.ones) < n {
				o.ones = append(o.ones, 1, 0, 0, 0)
			}
			if err := r.dev.WriteBuffer(o.visible, 4*uint64(c.instBase[pi]), o.ones[:n]); err != nil {
				return err
			}
		}
	}
	o.lod = append(o.lod[:0], r.instLOD...)
	if o.on {
		info.Params[2] = 1
	}
	o.data = append(o.data[:0], make([]byte, gpuHzbInfoSize)...)
	info.Encode(o.data)
	return r.dev.WriteBuffer(o.info, 0, o.data)
}

// encodeOcclusion builds the view's pyramid from the first phase's depth
// and runs the second phase; the prepass then draws what it appended.
func (r *Renderer) encodeOcclusion(ctx *gfx.PassContext, t *viewTargets) {
	o, c, cmds := &t.occ, &r.cull, ctx.Cmds
	for k, l := range o.levels {
		cmds.BeginCompute()
		cmds.SetPipeline(c.hzb)
		cmds.SetBindGroup(0, ctx.FrameGroup)
		cmds.SetBindGroup(1, o.build[k])
		cmds.Dispatch((l[1]+7)/8, (l[2]+7)/8, 1)
		cmds.EndPass()
	}
	r.cullDispatch(ctx, t, c.lateSetup, (c.nJobs+63)/64, 1, 1)
	y, z := c.jobGrid()
	r.cullDispatch(ctx, t, c.cullLate, (c.maxMeshlets+63)/64, y, z)
	o.sig, o.valid = c.sig, true
}

func (o *occlusionTargets) freePyramid(r *Renderer) {
	for _, b := range []*gfx.BufferID{&o.hzb, &o.info, &o.steps} {
		if *b != 0 {
			r.Defer(b.Resource())
			*b = 0
		}
	}
	for _, g := range o.build {
		r.Defer(g.Resource())
	}
	o.build, o.levels = o.build[:0], nil
	o.bw, o.bh, o.w, o.h = 0, 0, 0, 0
	if o.group != 0 {
		r.Defer(o.group.Resource())
		o.group = 0
	}
	o.valid = false
}

func (o *occlusionTargets) free(r *Renderer) {
	o.freePyramid(r)
	if o.visible != 0 {
		r.Defer(o.visible.Resource())
		o.visible, o.visCap = 0, 0
	}
}

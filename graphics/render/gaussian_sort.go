package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

type splatCount struct {
	total, live int
	words       uint32
	revision    uint64
}

type splatSorter struct {
	clouds                       map[gfx.TextureID]splatCount
	layout                       gfx.BindGroupLayoutID
	keys, count, prefix, scatter gfx.PipelineID
}

type splatOrder struct {
	group                      gfx.BindGroupID
	cloud                      gfx.TextureID
	pairs, bins, indices, draw gfx.BufferID
	capacity                   int
}

func (s *splatSorter) free(r *Renderer) {
	for _, id := range []gfx.PipelineID{s.keys, s.count, s.prefix, s.scatter} {
		r.Defer(id.Resource())
	}
	r.Defer(s.layout.Resource())
	*s = splatSorter{}
}

func (b *splatOrder) free(r *Renderer) {
	r.Defer(b.group.Resource())
	for _, id := range []gfx.BufferID{b.pairs, b.bins, b.indices, b.draw} {
		r.Defer(id.Resource())
	}
	*b = splatOrder{}
}

// A draw can consume the complete texture without an index upload only
// if the packet retained the original order, including any alpha holes.
// Subsets and heterogeneous draws use the ordinary transparency path.
func (s *splatSorter) prepare(r *Renderer, p *gfx.FramePacket) bool {
	if len(p.Billboards) < 1024 || r.cfg.NoInstanceCulling {
		return false
	}
	id := p.Billboards[0].PackedCloud
	size, ok := s.clouds[id]
	if !ok || size.total > 1<<24 || size.live != len(p.Billboards) || !r.dev.Caps().Backend.DesktopCompute() ||
		r.limits.MaxStorageBuffersPerShaderStage < 4 || r.limits.MaxComputeWorkgroupStorageSize < 6148 ||
		uint64(size.total)*16 > r.cullLimit() || uint64((size.total+255)/256) > r.limits.MaxComputeWorkgroupsPerDimension ||
		r.checkWorkgroup("packed splats", 256, 1) != nil {
		return false
	}
	for i := range p.Billboards {
		b := &p.Billboards[i]
		if b.PackedCloud != id || b.Layer != 0 || b.Emitter != 0 || b.Look != 0 || b.Center != b.Position ||
			int(b.PackedIndex) >= size.total || i > 0 && b.PackedIndex <= p.Billboards[i-1].PackedIndex {
			return false
		}
	}
	r.compactQuads = true
	r.quadOrder = r.quadOrder[:0]
	group := r.looks.texture(r, &gfx.ParticleLook{Texture: id})
	for j := range p.Views {
		r.quadRuns = append(r.quadRuns, quadRun{key: r.packedKey(), look: group, view: j, deviceCloud: id, size: uint32(size.live)})
	}
	return true
}

func (s *splatSorter) ensure(r *Renderer, b *splatOrder, id gfx.TextureID, n int) error {
	var err error
	if s.layout == 0 {
		desc := layoutSplatSortCompute()
		if s.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
			return err
		}
	}
	if s.scatter == 0 {
		if err = r.computePipelines("splat_sort_compute.wgsl", "trogon.splat.sort", []gfx.BindGroupLayoutID{s.layout}, map[string]*gfx.PipelineID{
			"cs_keys": &s.keys, "cs_count": &s.count, "cs_prefix": &s.prefix, "cs_scatter": &s.scatter,
		}); err != nil {
			clouds := s.clouds
			s.free(r)
			s.clouds = clouds
			return err
		}
	}
	// A stream slot keeps its texture when a page of another size moves in.
	if b.cloud == id && b.group != 0 && b.capacity >= n {
		return nil
	}
	if b.capacity < n {
		b.free(r)
		for _, spec := range []struct {
			out   *gfx.BufferID
			label string
			bytes uint64
			usage gfx.BufferUsage
		}{
			{&b.pairs, "splat.pairs", 16 * uint64(n), 0},
			{&b.bins, "splat.bins", 1024 * uint64(1+(n+255)/256), 0},
			{&b.indices, "splat.indices", 4 * uint64(n), gfx.BufferVertex | gfx.BufferCopySrc},
			{&b.draw, "splat.draw", 32, gfx.BufferIndirect | gfx.BufferCopySrc},
		} {
			*spec.out, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: spec.label, Size: spec.bytes, Usage: gfx.BufferStorage | spec.usage, Tag: gfx.MemInstance})
			if err != nil {
				b.free(r)
				return err
			}
		}
		b.capacity = n
	}
	bindings := splatSortComputeBindings{Camera: r.cur.uniform, LookTexture: id, Pairs: b.pairs, Bins: b.bins, Indices: b.indices, Draw: b.draw}
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "splat.sort", Layout: s.layout, Entries: bindings.entries()})
	if err != nil {
		return err
	}
	r.Defer(b.group.Resource())
	b.cloud, b.group = id, group
	return nil
}

func (s *splatSorter) encode(r *Renderer, ctx *gfx.PassContext) error {
	if len(ctx.Packet.Billboards) == 0 || len(r.quadRuns) == 0 {
		return nil
	}
	id := r.quadRuns[0].deviceCloud
	if id == 0 {
		return nil
	}
	n := s.clouds[id].total
	if n == 0 {
		return gfx.ErrInvalidHandle
	}
	b := &r.cur.splatOrder
	if err := s.ensure(r, b, id, n); err != nil {
		return err
	}
	c := ctx.Cmds
	dispatch := func(pipe gfx.PipelineID, groups uint32) {
		c.BeginCompute()
		c.SetPipeline(pipe)
		c.SetBindGroup(0, b.group)
		c.Dispatch(groups, 1, 1)
		c.EndPass()
	}
	groups := uint32((n + 255) / 256)
	dispatch(s.keys, groups)
	for range 4 {
		dispatch(s.count, groups)
		dispatch(s.prefix, 1)
		dispatch(s.scatter, groups)
	}
	return nil
}

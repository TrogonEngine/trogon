package render

import (
	"encoding/binary"
	"math/bits"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Keep distinct results until all shadow passes have consumed them. The
// working set scales with eligible instances, not the whole scene. Bound
// temporary storage even on devices that allow much larger bindings.
const casterLayerBudget = 32 << 20

type casterLayers struct {
	layout               gfx.BindGroupLayoutID
	pipe                 gfx.PipelineID
	group                gfx.BindGroupID
	uniform, out, args   gfx.BufferID
	outBytes, argBytes   uint64
	extra                uint32            // additional indirect records per row
	rows                 [moonStart]uint32 // row + 1, zero selects the regular path
	data                 []byte
	failed, indirectBase bool
}

func (g *casterLayers) release(r *Renderer) {
	r.Defer(g.group.Resource())
	r.Defer(g.uniform.Resource())
	r.Defer(g.out.Resource())
	r.Defer(g.args.Resource())
	g.group, g.uniform, g.out, g.args = 0, 0, 0, 0
	g.outBytes, g.argBytes = 0, 0
	clear(g.rows[:])
}

func (g *casterLayers) free(r *Renderer) {
	g.release(r)
	r.Defer(g.pipe.Resource())
	r.Defer(g.layout.Resource())
	*g = casterLayers{}
}

func (g *casterLayers) allocate(r *Renderer, outBytes, argBytes uint64) error {
	g.release(r)
	var err error
	if g.pipe == 0 {
		desc := layoutCasterLayersCompute()
		if g.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
			return err
		}
		if err = r.computePipelines("caster_layers_compute.wgsl", "trogon.caster", []gfx.BindGroupLayoutID{g.layout}, map[string]*gfx.PipelineID{"cs_shadow_layers": &g.pipe}); err != nil {
			return err
		}
		g.data = make([]byte, gpuCasterLayersSize)
	}
	for _, b := range []struct {
		dst   *gfx.BufferID
		label string
		size  uint64
		usage gfx.BufferUsage
	}{
		{&g.uniform, "caster.layers", gpuCasterLayersSize, gfx.BufferUniform | gfx.BufferCopyDst},
		{&g.out, "caster.layers.instances", outBytes, gfx.BufferStorage | gfx.BufferVertex},
		{&g.args, "caster.layers.args", argBytes, gfx.BufferStorage | gfx.BufferIndirect | gfx.BufferCopySrc},
	} {
		if *b.dst, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: b.label, Size: b.size, Usage: b.usage, Tag: gfx.MemInstance}); err != nil {
			return err
		}
	}
	s := &r.gpuCasters
	entries := casterLayersComputeBindings{Layers: g.uniform, CasterBlocks: s.blocks, CasterBounds: s.bounds, CasterSource: r.instBuf, CasterOutput: g.out, CasterArgs: g.args}
	g.group, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "caster.layers", Layout: g.layout, Entries: entries.entries()})
	g.outBytes, g.argBytes = outBytes, argBytes
	return err
}

// capacity plans both storage buffers together. Rounding a 17 MiB instance
// stream to 32 MiB would otherwise force serial dispatches even with plenty
// of space for the argument buffer and uniform. Preserve existing capacities
// when replacing the pair so alternating page counts cannot cause churn.
func (g *casterLayers) capacity(out, args, bindingLimit, headroom uint64) (uint64, uint64, bool) {
	budget := min(headroom, uint64(casterLayerBudget)) &^ 3
	limit := min(bindingLimit, budget) &^ 3
	out, args = max(out, g.outBytes), max(args, g.argBytes)
	if out == 0 || args == 0 || max(out, args) > limit || out+args+gpuCasterLayersSize > budget {
		return 0, 0, false
	}
	room := budget - gpuCasterLayersSize
	grow := func(need, current uint64) uint64 {
		if need <= current {
			return current
		}
		return min(limit, uint64(1)<<bits.Len64(need-1))
	}
	nextOut, nextArgs := grow(out, g.outBytes), grow(args, g.argBytes)
	if nextOut+nextArgs > room {
		// Leave some slack for additional pages without consuming all
		// available VRAM. Never spend space needed by the other buffer.
		nextArgs = min(nextArgs, room-out, (args+args/4+3)&^3)
		nextOut = min(nextOut, room-nextArgs, (out+out/4+3)&^3)
	}
	return nextOut, nextArgs, true
}

// The per-frame uniform is written once. Views sharing a submission need
// separate uploads, and conditional pages must reset even on a skipped draw.
func (g *casterLayers) prepare(r *Renderer, ctx *gfx.PassContext, t *viewTargets) error {
	clear(g.rows[:])
	s := &r.gpuCasters
	if !s.singlePass || s.active == 0 || g.failed || len(ctx.Packet.Views) != 1 ||
		r.limits.MaxUniformBufferBindingSize < gpuCasterLayersSize {
		return nil
	}
	var layers [moonStart]int
	n := 0
	add := func(layer int) {
		if t.shadowSkip[layer] == 0 && !r.shadowCache.layers[layer].holds(t, layer) {
			layers[n] = layer
			n++
		}
	}
	for k := range r.sunPageCount(t) {
		add(r.sunPageLayer(k))
	}
	for k := range t.slots {
		add(r.localShadowLayer(t, k))
	}
	if n < 2 || n > len(gpuCasterLayers{}.Views) || uint64(n) > r.limits.MaxComputeWorkgroupsPerDimension {
		return nil
	}
	outBytes := uint64(n) * uint64(s.stats.Candidates) * instanceStride
	g.extra = r.packedShadows.prepare(r)
	argBytes := uint64(n) * uint64(s.active+g.extra) * casterDrawBytes
	if outBytes > g.outBytes || argBytes > g.argBytes {
		var fits bool
		outBytes, argBytes, fits = g.capacity(outBytes, argBytes, r.cullLimit(), r.StreamingHeadroom())
		if !fits && g.extra != 0 {
			g.extra = 0
			outBytes, argBytes, fits = g.capacity(uint64(n)*uint64(s.stats.Candidates)*instanceStride, uint64(n)*uint64(s.active)*casterDrawBytes, r.cullLimit(), r.StreamingHeadroom())
		}
		if !fits {
			return nil
		}
		if err := g.allocate(r, outBytes, argBytes); err != nil {
			g.free(r)
			g.failed = true
			r.log.Warn("render: falling back to per-layer shadow culling", "err", err)
			return nil
		}
	}
	putU32(g.data, s.stats.Candidates)
	putU32(g.data[4:], s.active+g.extra)
	putU32(g.data[12:], s.active)
	jobs := s.active
	if g.extra != 0 {
		if err := r.packedShadows.upload(r); err != nil {
			return err
		}
		jobs += s.stats.PackedGroups
	}
	// With indirect firstInstance the GPU already knows the output base.
	// All batches and rows can then share a zero-offset vertex binding.
	g.indirectBase = r.dev.Caps().Features.Has(gfx.FeatureIndirectFirstInstance)
	putU32(g.data[8:], 0)
	if g.indirectBase {
		putU32(g.data[8:], 1)
	}
	for row, layer := range layers[:n] {
		g.rows[layer] = uint32(row + 1)
		view := gpuShadowPass{ViewProj: t.shadowVP[layer], Reach: t.shadowReach[layer]}
		view.Encode(g.data[16+row*gpuShadowPassSize:])
	}
	if err := r.dev.WriteBuffer(g.uniform, 0, g.data[:16+n*gpuShadowPassSize]); err != nil {
		return err
	}
	c := ctx.Cmds
	c.BeginCompute()
	c.SetPipeline(g.pipe)
	c.SetBindGroup(0, g.group)
	c.Dispatch(jobs, uint32(n), 1)
	c.EndPass()
	s.stats.Dispatches++
	s.stats.Layers += uint32(n)
	return nil
}

func (s *gpuCasterStream) draw(c *gfx.CommandList, b batch, layer int, mesh *mesh, bound gfx.BufferID) gfx.BufferID {
	out, args := s.out, s.args
	first, slot := b.first, b.casterSlot-1
	if row := s.layers.rows[layer]; row != 0 {
		out, args = s.layers.out, s.layers.args
		// Draw.z is the prefix sum of eligible batch sizes.
		if s.layers.indirectBase {
			first = 0
		} else {
			first = (row-1)*s.stats.Candidates + binary.LittleEndian.Uint32(s.blockData[slot*gpuCasterBlockSize+24:])
		}
		slot += (row - 1) * (s.active + s.layers.extra)
	}
	if first != 0 || bound != out {
		c.SetVertexBuffer(1, out, uint64(first)*instanceStride)
	}
	c.SetIndexBuffer(mesh.ibuf, gfx.IndexUint32, 0)
	c.DrawIndexedIndirect(args, uint64(slot)*casterDrawBytes)
	if first != 0 {
		return 0
	}
	return out
}

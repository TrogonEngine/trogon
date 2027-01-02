package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const effectBlock = 256 * instanceStride

// One indirect command at each boundary of the smoke march.
const effectSliceGroup = plumeGroup + 1

type effectPipeline struct {
	layout              gfx.BindGroupLayoutID
	pipe, merge, impact gfx.PipelineID
}

func (s *effectPipeline) free(r *Renderer) {
	r.Defer(s.pipe.Resource())
	r.Defer(s.merge.Resource())
	r.Defer(s.impact.Resource())
	r.Defer(s.layout.Resource())
	*s = effectPipeline{}
}

type effectPart struct {
	block, part int
	material    gfx.MaterialID
	opaque      bool
}

type effectBuffers struct {
	parts                 []effectPart
	pool                  gfx.BufferID
	primary               int
	merge                 int   // first block of the merged draw, or -1
	owners                []int // packet emitter of each 256-slot block
	logical               int
	group                 gfx.BindGroupID
	sources, output, args gfx.BufferID
	capacity, count       int
	staging, submitted    []byte
	near, step            float32
	sliced                bool
}

func (b *effectBuffers) free(r *Renderer) {
	r.Defer(b.group.Resource())
	for _, id := range []gfx.BufferID{b.sources, b.output, b.args} {
		r.Defer(id.Resource())
	}
	*b = effectBuffers{}
}

func (b *effectBuffers) ensure(r *Renderer, n int) error {
	if n <= b.capacity {
		return b.bind(r)
	}
	if err := r.checkWorkgroup("particle simulation", 256, 1); err != nil {
		return err
	}
	// One 256-lane group per block. The shader shares sort keys, two
	// vec4 arrays, curve lengths, UVs and two atomic counters. Indirect firstInstance is zero.
	if !r.dev.Caps().Backend.DesktopCompute() || r.limits.MaxStorageBuffersPerShaderStage < 5 ||
		r.limits.MaxComputeWorkgroupStorageSize < 11520 || uint64(n) > r.limits.MaxComputeWorkgroupsPerDimension ||
		uint64(n) > r.cullLimit()/effectBlock {
		return fmt.Errorf("render: GPU effects need compute and storage for %d emitter blocks: %w", n, gfx.ErrUnsupported)
	}
	s := &r.effects
	var err error
	if s.layout == 0 {
		desc := layoutEffectCompute()
		if s.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
			return err
		}
		if err = r.computePipelines("effect_compute.wgsl", "effects.simulation", []gfx.BindGroupLayoutID{s.layout}, map[string]*gfx.PipelineID{"cs_effects": &s.pipe, "cs_merge": &s.merge, "cs_impact": &s.impact}); err != nil {
			s.free(r)
			return err
		}
	}
	b.free(r)
	for _, alloc := range []struct {
		dst    *gfx.BufferID
		name   string
		stride uint64
		usage  gfx.BufferUsage
	}{
		{&b.sources, "sources", gpuEmitterDataSize, gfx.BufferCopyDst},
		{&b.output, "vertices", effectBlock, gfx.BufferVertex | gfx.BufferCopySrc},
		{&b.args, "draws", 32 * (2 + plumeSlabs) * 9, gfx.BufferIndirect | gfx.BufferCopySrc},
	} {
		*alloc.dst, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "effects." + alloc.name, Size: uint64(n) * alloc.stride, Usage: gfx.BufferStorage | alloc.usage, Tag: gfx.MemInstance})
		if err != nil {
			b.free(r)
			return err
		}
	}
	b.capacity = n
	b.staging = make([]byte, n*gpuEmitterDataSize)
	return b.bind(r)
}

func (b *effectBuffers) bind(r *Renderer) error {
	if b.group != 0 && b.pool == r.plumes.pool {
		return nil
	}
	flow, pool := r.shared.smoke.buffer[0], r.plumes.pool
	if flow == 0 {
		flow = b.sources
	}
	if pool == 0 {
		pool = b.sources
	}
	bindings := effectComputeBindings{FxFlow: flow, FxPool: pool, FxFrame: r.cur.uniform, FxDepth: r.cur.depth, FxSources: b.sources, FxVertices: b.output, FxArgs: b.args}
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "effects", Layout: r.effects.layout, Entries: bindings.entries()})
	if err != nil {
		b.free(r)
		return err
	}
	r.Defer(b.group.Resource())
	b.group, b.pool = group, r.plumes.pool
	return nil
}

func (r *Renderer) emitter(p *gfx.FramePacket, e *gfx.GPUEmitter) (gpuEmitterData, error) {
	var out gpuEmitterData
	if e.Count == 0 || e.Count > gfx.MaxEmitterParticles || e.Lifetime == 0 || e.Lifetime > 1<<24 || uint64(e.Look) > uint64(len(p.Looks)) ||
		!finite(e.Start[:]...) || !finite(e.End[:]...) || !finite(e.Color[:]...) || !finite(e.Velocity[:]...) || !finite(e.Origin[:]...) || !finite(e.Jitter[:]...) || !finite(e.Spread[:]...) || !finite(e.Acceleration[:]...) ||
		!finite(e.Significance, e.Distance, e.FieldSize, e.TrailSeconds, e.Restitution, p.Alpha) || min(e.Start[0], e.Start[1], e.End[0], e.End[1], e.TrailSeconds, e.Significance, e.Distance, e.FieldSize, e.Restitution) < 0 || max(e.Significance, e.Restitution) > 1 {
		return out, fmt.Errorf("render: invalid emitter %d", e.Seed)
	}
	age := float32(-1)
	if p.Tick >= e.StartTick {
		delta := p.Tick - e.StartTick
		if !e.Burst {
			delta %= uint64(e.Lifetime)
		}
		age = (float32(delta) + p.Alpha) / 60
	}
	if !finite(e.SmokeDrag) || e.SmokeDrag < 0 {
		return out, fmt.Errorf("render: invalid particle smoke coupling")
	}
	if e.SmokeDrag > 0 {
		out.FlowBox = r.shared.smoke.box
		out.Flow = mgl32.Vec4{float32(r.cfg.SmokeGrid), e.SmokeDrag}
		if e.SmokeVolume != 0 {
			v, ok := r.plumes.volumes.Get(volumeHandle(e.SmokeVolume))
			if !ok || v.motion == 0 || v.whole == 0 {
				return out, fmt.Errorf("render: particle smoke needs a live ParticleFlow volume")
			}
			out.FlowBox = v.min.Vec4(v.max[0] - v.min[0])
			out.Flow = mgl32.Vec4{float32(v.whole), e.SmokeDrag, v.flowScale, math.Float32frombits(v.motion)}
		}
	}
	out.Source = e.Origin.Vec4(age)
	out.Spread = e.Spread.Vec4(float32(e.Lifetime) / 60)
	out.Velocity = e.Velocity.Vec4(e.Restitution)
	out.Jitter = e.Jitter.Vec4(e.TrailSeconds)
	out.Gravity = e.Acceleration.Vec4(e.FieldSize)
	out.Tint = e.Color
	out.Size = mgl32.Vec4{e.Start[0], e.Start[1], e.End[0], e.End[1]}
	out.Budget = mgl32.Vec4{e.Distance, orOne(e.Significance)}
	out.Control = [4]uint32{e.Seed, e.Count}
	if e.Burst {
		out.Control[2] |= 1
	}
	solids, n := r.effectSolids(p, e)
	out.Budget[3] = float32(n)
	for j, s := range solids[:n] {
		if !finite(s.Center[:]...) || !finite(s.Half[:]...) || !finite(s.Radius) || s.Radius < 0 || s.Radius == 0 && min(s.Half[0], s.Half[1], s.Half[2]) <= 0 {
			return out, fmt.Errorf("render: invalid particle collider %d", j)
		}
		out.Solids[2*j] = s.Center.Vec4(s.Radius)
		out.Solids[2*j+1] = s.Half.Vec4(0)
	}
	if e.DepthCollision && n == 0 {
		out.Control[2] |= 2
	}
	if !finite(e.RibbonPixels) || e.RibbonPixels < 0 || e.RibbonPixels > 0 && !e.Ribbon {
		return out, fmt.Errorf("render: invalid ribbon tolerance")
	}
	if e.Ribbon {
		out.Shading[3] = math.Float32bits(e.RibbonPixels)
		out.Control[2] |= 4
	}
	for i, v := range e.Field {
		if !finite(v[:]...) {
			return out, fmt.Errorf("render: invalid field %d", i)
		}
		out.Field[i] = v.Vec4(0)
	}
	if e.Mesh != 0 {
		m, ok := r.meshes.Get(meshHandle(e.Mesh))
		if !ok || m.joints != 0 || m.extra || m.morphs != nil || e.Ribbon || e.TrailSeconds > 0 || len(m.submeshes) > len(e.Submaterials) {
			return out, fmt.Errorf("render: mesh particle needs a standard rigid mesh with up to eight submeshes")
		}
		for j, part := range m.submeshes {
			id := e.Material
			if e.Submaterials[j] != 0 {
				id = e.Submaterials[j]
			}
			mat, valid := r.material(id)
			if !valid || !mat.builtinPBR() || mat.glass != nil || mat.refractive || mat.customVertex {
				return out, fmt.Errorf("render: particle submesh %d needs a standard PBR material", j)
			}
			if j > 0 {
				out.Parts[j-1] = [4]uint32{part.Count, part.First}
			}
		}
		basis := e.MeshBasis
		if basis == (mgl32.Mat3{}) {
			basis = mgl32.Ident3()
		}
		if !finite(basis[:]...) || abs32(basis.Det()) < 1e-10 || !finite(e.AngularVelocity.Len()) {
			return out, fmt.Errorf("render: invalid mesh particle pose")
		}
		for j := range 3 {
			out.Basis[j] = basis.Col(j).Vec4(e.AngularVelocity[j])
		}
		if e.PreserveOpacity {
			out.Control[2] |= 8
		}
		out.Control[3] = m.submeshes[0].Count
		out.Shading[2] = m.submeshes[0].First
	} else {
		look := lookOf(p, &gfx.Billboard{Look: e.Look})
		out.Look = look.Params
		out.Shading[0] = unorm8(look.Light) | unorm8(look.Scatter)<<8 | unorm8(look.Round)<<16 | probeFor(p, e.Origin)<<24
		if look.Blend == gfx.ParticleAdditive {
			out.Shading[0] |= 1 << 31
		}
		if look.Blend == gfx.ParticlePremultiplied {
			out.Shading[0] |= 1 << 30
		}
		if e.Ribbon {
			out.Shading[0] |= 1 << 29
		}
		out.Shading[1] = r.looks.slot(e.Look)
	}
	return out, nil
}

func impactEmitter(e *gfx.GPUEmitter) gfx.GPUEmitter {
	h := &e.Impact
	return gfx.GPUEmitter{Seed: e.Seed ^ 0x57263, Count: min(e.Count, h.Limit), Lifetime: h.Lifetime, Burst: true, Origin: e.Origin, Color: h.Color, Start: h.Start, End: h.End, Acceleration: h.Acceleration, Jitter: h.Jitter, Look: h.Look}
}

type effectPass struct{ r *Renderer }

func (effectPass) Name() string     { return "particle simulation" }
func (effectPass) OwnTargets() bool { return true }
func (a effectPass) Encode(ctx *gfx.PassContext) error {
	r, p, c := a.r, ctx.Packet, ctx.Cmds
	b := &r.cur.effects
	b.count = 0
	b.parts = b.parts[:0]
	b.owners = b.owners[:0]
	b.sliced, b.step = false, 0
	b.logical = 0
	n := 0
	children := 0
	leader := -1
	var shared gfx.ParticleLook
	for i := range p.GPUEmitters {
		e := &p.GPUEmitters[i]
		if e.Count == 0 || e.Count > gfx.MaxEmitterParticles {
			return fmt.Errorf("render: invalid particle count %d", e.Count)
		}
		if h := &e.Impact; h.Limit > 0 {
			if e.Ribbon || !finite(h.Speed) || h.Speed < 0 || h.Limit > gfx.MaxEmitterParticles {
				return fmt.Errorf("render: invalid impact emitter %d", i)
			}
			children += int((min(h.Limit, e.Count) + 255) / 256)
		}
		if e.ExactSort {
			look := lookOf(p, &gfx.Billboard{Look: e.Look})
			if e.Mesh != 0 || look.Blend == gfx.ParticleAdditive || look.Blend == gfx.ParticleUnseen {
				return fmt.Errorf("render: exact particle sorting requires alpha sprites")
			}
			if leader < 0 {
				leader, shared = n, look
			} else if look.Texture != shared.Texture || r.lookKey(&look) != r.lookKey(&shared) {
				return fmt.Errorf("render: exact particle sorting needs a shared shader, lighting, blend and texture")
			}
		}
		n += int((e.Count + 255) / 256)
	}
	if n == 0 {
		return nil
	}
	primary := n
	n += children
	required := n
	if leader >= 0 {
		required *= 2
	}
	if err := b.ensure(r, required); err != nil {
		return err
	}
	if volumes := r.cur.plumes.draws; len(volumes) > 0 && r.dev.Caps().Features.Has(gfx.FeatureIndirectFirstInstance) {
		near, far := volumes[0].near, volumes[0].far
		for _, v := range volumes[1:] {
			near, far = min(near, v.near), max(far, v.far)
		}
		b.near, b.step = near, (far-near)/plumeSlabs
	}
	b.merge = leader
	b.primary = primary
	child := primary
	b.owners = b.owners[:0]
	b.parts = b.parts[:0]
	for i := range p.GPUEmitters {
		data, err := r.emitter(p, &p.GPUEmitters[i])
		if err != nil {
			return err
		}
		e := &p.GPUEmitters[i]
		data.Events = [4]uint32{uint32(child), min(e.Count, e.Impact.Limit), uint32(primary)}
		child += int((data.Events[1] + 255) / 256)
		for first := uint32(0); first < p.GPUEmitters[i].Count; first += 256 {
			block := len(b.owners)
			b.owners = append(b.owners, i)
			data.Budget[2] = float32(first)
			if e.Mesh == 0 {
				b.parts = append(b.parts, effectPart{block: block})
			} else {
				m, _ := r.meshes.Get(meshHandle(e.Mesh))
				for j := range m.submeshes {
					id := e.Material
					if e.Submaterials[j] != 0 {
						id = e.Submaterials[j]
					}
					mat, _ := r.material(id)
					b.parts = append(b.parts, effectPart{block: block, part: j, material: id, opaque: !mat.blend})
					if j > 0 {
						data.Parts[j-1][2] = uint32((n + block*7 + j) * (plumeSlabs + 2))
					}
				}
			}
			if p.GPUEmitters[i].ExactSort {
				data.Merge = [4]uint32{1, uint32(n), uint32(leader), p.GPUEmitters[i].Seed}
			}
			data.Slabs = mgl32.Vec4{b.near, b.step, float32(n + block*(plumeSlabs+1)), plumeSlabs}
			data.Encode(b.staging[block*gpuEmitterDataSize:])
		}
	}
	for i := range p.GPUEmitters {
		parent := &p.GPUEmitters[i]
		if parent.Impact.Limit == 0 {
			continue
		}
		e := impactEmitter(parent)
		data, err := r.emitter(p, &e)
		if err != nil {
			return err
		}
		data.Velocity[3] = parent.Impact.Speed
		data.Events[3] = 1
		for first := uint32(0); first < e.Count; first += 256 {
			block := len(b.owners)
			b.owners = append(b.owners, i)
			b.parts = append(b.parts, effectPart{block: block})
			data.Budget[2] = float32(first)
			data.Slabs = mgl32.Vec4{b.near, b.step, float32(n + block*(plumeSlabs+1)), plumeSlabs}
			data.Encode(b.staging[block*gpuEmitterDataSize:])
		}
	}
	packed := b.staging[:n*gpuEmitterDataSize]
	if !bytes.Equal(packed, b.submitted) {
		if err := r.dev.WriteBuffer(b.sources, 0, packed); err != nil {
			return err
		}
		b.submitted = append(b.submitted[:0], packed...)
	}
	b.count, b.logical = n, len(p.GPUEmitters)
	c.BeginCompute()
	c.SetPipeline(r.effects.pipe)
	c.SetBindGroup(0, b.group)
	c.Dispatch(uint32(primary), 1, 1)
	c.EndPass()
	if children > 0 {
		c.BeginCompute()
		c.SetPipeline(r.effects.impact)
		c.SetBindGroup(0, b.group)
		c.Dispatch(uint32(children), 1, 1)
		c.EndPass()
	}
	if b.merge >= 0 {
		c.BeginCompute()
		c.SetPipeline(r.effects.merge)
		c.SetBindGroup(0, b.group)
		c.Dispatch(uint32(n), 1, 1)
		c.EndPass()
	}
	return r.drawEffectParts(ctx, false, -1, true)
}

type effectDrawPass struct{ r *Renderer }

func (effectDrawPass) Name() string     { return "particle draws" }
func (effectDrawPass) OwnTargets() bool { return true }
func (a effectDrawPass) Encode(ctx *gfx.PassContext) error {
	if len(ctx.Packet.GPUEmitters) == 0 || a.r.cur.effects.sliced {
		return nil
	}
	return a.r.drawEffects(ctx, false)
}

func (r *Renderer) drawEffects(ctx *gfx.PassContext, accumulating bool) error {
	return r.drawEffectSlice(ctx, accumulating, -1)
}

func (r *Renderer) drawEffectSlice(ctx *gfx.PassContext, accumulating bool, slice int) error {
	return r.drawEffectParts(ctx, accumulating, slice, false)
}

func (r *Renderer) drawEffectParts(ctx *gfx.PassContext, accumulating bool, slice int, opaque bool) error {
	t, c := r.cur, ctx.Cmds
	b := &t.effects
	batch := spriteBatch{r: r, ctx: ctx}
	defer batch.end()
	started := false
	for _, part := range b.parts {
		if part.opaque != opaque {
			continue
		}
		i := part.block
		e := &ctx.Packet.GPUEmitters[b.owners[i]]
		if i >= b.primary {
			child := impactEmitter(e)
			e = &child
		}
		if e.ExactSort && i != b.merge {
			continue
		}
		look := r.looks.quality(ctx.Packet, ctx.ViewIndex, e.Look)
		if e.ExactSort {
			// One merged draw must use the same lighting tier throughout.
			look = lookOf(ctx.Packet, &gfx.Billboard{Look: e.Look})
		}
		if e.Mesh == 0 && look.Blend == gfx.ParticleUnseen {
			continue // heat.go draws it
		}
		additive := e.Mesh == 0 && look.Blend == gfx.ParticleAdditive
		if !opaque && accumulating != (r.frame.OpticalBlend != 0 && !additive) {
			continue
		}
		k := r.lookKey(&look)
		if e.Mesh != 0 {
			mat, _ := r.material(part.material)
			k = r.sceneKey(mat.lit, opaque)
			if opaque {
				k.Depth.Write = true
				k.Depth.Compare = gfx.CompareGreaterEqual
			}
		}
		if accumulating {
			k.Blend, k.SampleCount = gfx.BlendAdditive, 0
		} else if slice < 0 {
			scale := look.Resolution
			if e.Mesh != 0 || e.Ribbon || e.ExactSort {
				scale = gfx.ParticleFull
			}
			var err error
			k, err = batch.begin(k, scale)
			if err != nil {
				return err
			}
		}
		pipe, ok, failed := r.readyFor(k, e.Mesh != 0 && e.MeshBasis.Det() < 0)
		if failed {
			return errBuiltinFailed
		}
		if !ok {
			r.stats.SkippedDraws++
			continue
		}
		if !started && !batch.open {
			started = true
			c.SetBindGroup(0, ctx.FrameGroup)
		}
		group := r.blendedGroup(t, t.litGroup)
		if e.Mesh != 0 {
			if mat, ok := r.material(part.material); ok && !mat.blend {
				group = t.litGroup // it uses the ambient occlusion
			}
		}
		c.SetBindGroup(1, group)
		c.SetPipeline(pipe)
		arg := i
		if slice >= 0 {
			arg = b.count + i*(plumeSlabs+1) + slice
		}
		if e.Mesh != 0 {
			if part.part > 0 {
				arg = (b.count+7*i+part.part)*(plumeSlabs+2) + slice + 1
			}
			m, _ := r.meshes.Get(meshHandle(e.Mesh))
			mat, _ := r.material(part.material)
			c.SetBindGroup(2, mat.group)
			c.SetVertexBuffer(0, m.vbuf, 0)
			c.SetVertexBuffer(1, b.output, uint64(i)*effectBlock)
			c.SetIndexBuffer(m.ibuf, gfx.IndexUint32, 0)
			r.materialRate(c, mat, true)
			c.DrawIndexedIndirect(b.args, uint64(arg)*32)
			r.materialRate(c, mat, false)
		} else {
			c.SetBindGroup(2, r.looks.texture(r, &look))
			c.SetBindGroup(3, r.looks.sceneGroup(t))
			block := i
			if e.ExactSort {
				block = b.count
				arg = b.count*(plumeSlabs+2) + slice + 1
			}
			c.SetVertexBuffer(0, b.output, uint64(block)*effectBlock)
			c.DrawIndirect(b.args, uint64(arg)*32)
		}
	}
	return nil
}

// EffectStats describes the last submitted particle dispatch. PixelArea
// estimates projected quad coverage before occlusion, clipping and masking.
type EffectStats struct{ Visible, PixelArea, Contacts, Admitted, VisibleChildren uint32 }

// ReadEffectStats synchronizes for explicit diagnostics only.
func (r *Renderer) ReadEffectStats(view int) ([]EffectStats, error) {
	d, ok := r.dev.(gfx.BufferReader)
	if !ok || view < 0 || view >= len(r.views) {
		return nil, gfx.ErrUnsupported
	}
	b := &r.views[view].effects
	if b.count == 0 {
		return nil, nil
	}
	raw := make([]byte, b.count*32)
	if err := d.ReadBuffer(b.args, 0, raw); err != nil {
		return nil, err
	}
	out := make([]EffectStats, b.logical)
	for i, owner := range b.owners {
		data := raw[i*32:]
		get := binary.LittleEndian.Uint32
		st := &out[owner]
		if i >= b.primary {
			st.VisibleChildren += get(data[4:])
			continue
		}
		st.Visible += get(data[4:])
		st.PixelArea += min(^uint32(0)-st.PixelArea, get(data[20:]))
		st.Contacts += get(data[24:])
		st.Admitted += get(data[28:])
	}
	return out, nil
}

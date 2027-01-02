package render

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	shadowRangeIndices = 512 * 3
	maxShadowRanges    = 1024
	maxRangeModels     = 32
	// One extra projection for the jittered primary camera. Use the
	// same conservative five-plane test and indirect command format.
	maxRangeViews = maxShadowProjections + 1
)

// Partition the original index stream without reordering triangles or
// duplicating vertex buffers. Bounds are built only at static mesh upload.
func shadowRangeBounds(m *gfx.MeshData) []shadowBox {
	stride := m.Format.Floats()
	result := make([]shadowBox, 0, (len(m.Indices)+shadowRangeIndices-1)/shadowRangeIndices)
	for at := 0; at < len(m.Indices); at += shadowRangeIndices {
		inf := float32(math.Inf(1))
		lo, hi := mgl32.Vec3{inf, inf, inf}, mgl32.Vec3{-inf, -inf, -inf}
		for _, index := range m.Indices[at:min(at+shadowRangeIndices, len(m.Indices))] {
			i := int(index) * stride
			for k := range 3 {
				x := m.Vertices[i+k]
				lo[k], hi[k] = min(lo[k], x), max(hi[k], x)
			}
		}
		box := shadowBox{lo.Add(hi).Mul(.5), hi.Sub(lo).Mul(.5)}
		if !box.valid() {
			return nil
		}
		result = append(result, box)
	}
	return result
}

type shadowRanges struct {
	layout                    gfx.BindGroupLayoutID
	pipe                      gfx.PipelineID
	group                     gfx.BindGroupID
	input, args               gfx.BufferID
	data                      []byte
	draws                     []gfx.IndexRange
	boxes                     []shadowBox
	rows                      [maxShadowProjections]uint32
	camera                    [maxRangeModels]cameraRange
	cameraCount               int
	resident                  [maxRangeModels]gfx.MeshID
	supported, active, failed bool
	direct                    bool
	counted                   bool
}

type cameraRange struct {
	first uint32 // instance slot in the sorted draws
	span  gfx.IndexRange
}

// cameraBindings belongs to one physical depth or opaque pass. A direct
// draw can select its packed instance range with firstInstance, keeping
// the same slot-1 binding across material, mesh and pipeline changes.
type cameraBindings struct {
	vertices, indices, instances gfx.BufferID
}

// Only the primary depth and opaque passes use the camera row. In
// particular, reflected views and probes can see different triangles.
func (r *Renderer) drawCameraBatch(b batch, m *mesh, mode drawMode, customVertex bool, bound *cameraBindings) {
	g := &r.shadowRanges
	if g.active && mode == drawCulled && b.count == 1 && len(m.ranges) != 0 {
		for _, entry := range g.camera[:g.cameraCount] {
			if entry.first != b.first {
				continue
			}
			c := &r.cmds
			r.bindShape(b, m)
			if m.shared.size != 0 {
				bound.bind(r, m)
			} else {
				*bound = cameraBindings{}
				c.SetVertexBuffer(0, m.vbuf, 0)
				c.SetVertexBuffer(1, r.instBuf, uint64(b.first)*instanceStride)
				c.SetIndexBuffer(m.ibuf, gfx.IndexUint32, 0)
			}
			g.draw(c, 0, entry.span)
			return
		}
	}
	// Indirect commands own their instance addressing. A custom vertex
	// shader can also observe a batch-relative builtin(instance_index).
	if customVertex || mode == drawLate || b.cameraSlot != 0 || (mode == drawCulled && b.job >= 0 && r.cull.active) {
		*bound = cameraBindings{}
		r.drawBatch(b, m, mode)
		return
	}
	r.bindShape(b, m)
	first, base := bound.bind(r, m)
	span := batchRange(b, m)
	r.cmds.DrawIndexed(span.Count+b.extraIndices, b.count, first+span.First, base, b.first)
}

func (bound *cameraBindings) bind(r *Renderer, m *mesh) (uint32, int32) {
	c := &r.cmds
	v, i, first, base := r.geometry(m)
	if bound.vertices != v {
		c.SetVertexBuffer(0, v, 0)
		bound.vertices = v
	}
	if bound.instances != r.instBuf {
		c.SetVertexBuffer(1, r.instBuf, 0)
		bound.instances = r.instBuf
	}
	if bound.indices != i {
		c.SetIndexBuffer(i, gfx.IndexUint32, 0)
		bound.indices = i
	}
	return first, base
}

// The offset of a counted span addresses the count word. Its first
// command starts four bytes later. Each model reserves an extra slot.
func (g *shadowRanges) draw(c *gfx.CommandList, row uint32, span gfx.IndexRange) {
	offset := uint64(row+span.First) * casterDrawBytes
	if g.counted {
		c.MultiDrawIndexedIndirectCount(g.args, offset, span.Count)
	} else {
		c.MultiDrawIndexedIndirect(g.args, offset, span.Count)
	}
}

func (g *shadowRanges) free(r *Renderer) {
	r.Defer(g.group.Resource())
	r.Defer(g.input.Resource())
	r.Defer(g.args.Resource())
	r.Defer(g.pipe.Resource())
	r.Defer(g.layout.Resource())
	*g = shadowRanges{}
}

// A dynamic prefix holds five planes per page and a model matrix and
// parameters per mesh. The tail holds immutable pairs of local bounds.
const rangeModelBytes = 96 // matrix, range parameters, instance address
const rangeBoxesOffset = 16 + maxRangeViews*80 + maxRangeModels*rangeModelBytes
const rangeInputBytes = rangeBoxesOffset + 32*maxShadowRanges
const rangeArgsBytes = maxRangeViews * (maxShadowRanges + maxRangeModels) * casterDrawBytes

func (g *shadowRanges) init(r *Renderer) error {
	desc := layoutShadowRangeCompute()
	var err error
	if g.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
		return err
	}
	entry := "cs_ranges"
	if g.counted {
		entry = "cs_compact_ranges"
	}
	if err = r.computePipelines("shadow_range_compute.wgsl", "trogon.shadow.ranges", []gfx.BindGroupLayoutID{g.layout}, map[string]*gfx.PipelineID{entry: &g.pipe}); err != nil {
		return err
	}
	if g.input, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "shadow.ranges", Size: rangeInputBytes, Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemInstance}); err != nil {
		return err
	}
	if g.args, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "shadow.rangeDraws", Size: rangeArgsBytes, Usage: gfx.BufferStorage | gfx.BufferIndirect | gfx.BufferCopySrc, Tag: gfx.MemInstance}); err != nil {
		return err
	}
	b := shadowRangeComputeBindings{RangeInput: g.input, RangeArgs: g.args}
	g.group, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "shadow.ranges", Layout: g.layout, Entries: b.entries()})
	return err
}

// Keep the entire interval between the first and last visible blocks.
// Internal gaps cost triangles but never add draws or change index order.
func trimShadowSpan(boxes []shadowBox, planes *casterFrustum, span gfx.IndexRange) gfx.IndexRange {
	first, end := 0, len(boxes)
	for first < end && !boxes[first].intersects(planes) {
		first++
	}
	if first == end {
		return gfx.IndexRange{}
	}
	for end > first+1 && !boxes[end-1].intersects(planes) {
		end--
	}
	offset := uint32(first * shadowRangeIndices)
	return gfx.IndexRange{First: span.First + offset, Count: min(span.Count, uint32(end*shadowRangeIndices)) - offset}
}

func (g *shadowRanges) prepare(r *Renderer, ctx *gfx.PassContext, t *viewTargets) {
	g.active = false
	g.cameraCount = 0
	g.boxes = g.boxes[:0]
	// One buffer for this submission. Other views, probes and GPU
	// conditional pages continue to use their regular caster path.
	if (!g.supported && !g.direct) || g.failed || len(ctx.Packet.Views) != 1 || r.cfg.NoInstanceCulling {
		return
	}
	var n int
	var layers [maxShadowProjections]int
	add := func(layer int) {
		if !r.shadowCache.layers[layer].holds(t, layer) {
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
	for k := range t.moon.cascades {
		add(moonStart + k)
	}
	if n == 0 || (!g.direct && n < 6) {
		return
	}
	g.draws = slices.Grow(g.draws[:0], len(r.depthBatches))[:len(r.depthBatches)]
	clear(g.draws)
	modelsOffset := 16 + (n+1)*80
	var keys [maxRangeModels]gfx.MeshID
	var sources [maxRangeModels]*mesh
	// Counted draws compact visible neighbors into a single index range.
	if g.group == 0 {
		g.counted = r.packedShadows.enabled && r.limits.MaxComputeWorkgroupStorageSize >= (maxShadowRanges+64)*4
	}
	models, count, stride := 0, 0, 0
	for i, b := range r.depthBatches {
		if models == maxRangeModels {
			break
		}
		if b.count != 1 || b.cameraSlot != 0 || b.casterSlot != 0 || b.morphed || b.fading {
			continue
		}
		mat, m, ok := r.batchObjects(b)
		if !ok || len(m.ranges) == 0 || mat.noCast || !mat.rigid || mat.customVertex || count+len(m.ranges) > maxShadowRanges {
			continue
		}
		transform := &ctx.Packet.Instances[r.order[b.first]].Transform
		if _, _, rigid := r.RigidBounds(b.mesh); !rigid || !affineShadow(transform) {
			continue
		}
		if g.direct {
			// One CPU transform per block, reused across every shadow page.
			// Leave displaced geometry and combined submeshes untouched.
			if mat.margin != 0 || b.extraIndices != 0 {
				continue
			}
			g.draws[i] = gfx.IndexRange{First: uint32(count), Count: uint32(len(m.ranges))}
			for _, local := range m.ranges {
				g.boxes = append(g.boxes, transformShadowBox(transform, local.center, local.half))
			}
			count += len(m.ranges)
			continue
		}
		if g.data == nil {
			g.data = make([]byte, rangeInputBytes)
		}
		g.draws[i] = gfx.IndexRange{First: uint32(stride), Count: uint32(len(m.ranges))}
		if !b.shadowOnly && !mat.blend && b.job < 0 && !r.stereo.on && mat.opacity != impostorSuffix && r.batchInView(b, t) {
			g.camera[g.cameraCount] = cameraRange{first: b.first, span: g.draws[i]}
			g.cameraCount++
		}
		keys[models], sources[models] = b.mesh, m
		dst := g.data[modelsOffset+models*rangeModelBytes:]
		putFloats(dst, transform[:])
		putF32(dst[64:], float32(count))
		putF32(dst[68:], mat.margin)
		// Keep integer addresses bit-exact, including slots above 2^24.
		// The shared arena requires indirect firstInstance support.
		putU32(dst[72:], m.shared.firstIndex)
		putU32(dst[76:], m.sharedBase())
		putU32(dst[80:], 0)
		putU32(dst[84:], uint32(len(m.ranges)))
		putU32(dst[88:], m.submeshes[0].Count)
		putU32(dst[92:], uint32(stride))
		if m.shared.size != 0 {
			putU32(dst[80:], b.first)
		}
		models++
		count += len(m.ranges)
		stride += len(m.ranges)
		if g.counted {
			stride++
		}
	}
	if g.direct || count < 64 {
		return
	}
	if g.group == 0 {
		if r.StreamingHeadroom() < rangeInputBytes+rangeArgsBytes {
			return
		}
		if err := g.init(r); err != nil {
			g.free(r)
			g.failed = true
			r.log.Warn("render: falling back to full shadow meshes", "err", err)
			return
		}
	}
	putF32(g.data, float32(stride))
	putF32(g.data[4:], float32(rangeBoxesOffset/16))
	putF32(g.data[8:], float32(modelsOffset/16))
	putF32(g.data[12:], shadowRangeIndices)
	writePlanes := func(i int, vp mgl32.Mat4) {
		for j, p := range casterPlanes(vp) {
			dst := g.data[16+i*80+j*16:]
			putFloats(dst, p.normal[:])
			putF32(dst[12:], p.offset)
		}
	}
	for i, layer := range layers[:n] {
		g.rows[layer] = uint32(i * stride)
		writePlanes(i, t.shadowVP[layer])
	}
	if g.cameraCount != 0 {
		// Match the raster projection including TAA jitter, not the
		// unjittered sphere frustum. Keep near-plane clipping in hardware.
		writePlanes(n, r.frame.ViewProj)
		for i := range g.cameraCount {
			g.camera[i].span.First += uint32(n * stride)
		}
		n++
	}
	// A different draw order or a recycled mesh handle invalidates the
	// static tail. Keep the old identity until the upload succeeds.
	if keys != g.resident {
		dst := g.data[rangeBoxesOffset:]
		for i, m := range sources[:models] {
			for k, local := range m.ranges {
				putFloats(dst, local.center[:])
				putF32(dst[12:], float32(i))
				putFloats(dst[16:], local.half[:])
				remaining := m.submeshes[0].Count - uint32(k*shadowRangeIndices)
				putF32(dst[28:], float32(min(shadowRangeIndices, remaining)))
				dst = dst[32:]
			}
		}
		if err := r.dev.WriteBuffer(g.input, rangeBoxesOffset, g.data[rangeBoxesOffset:rangeBoxesOffset+count*32]); err != nil {
			g.resident = [maxRangeModels]gfx.MeshID{}
			return
		}
		g.resident = keys
	}
	if err := r.dev.WriteBuffer(g.input, 0, g.data[:modelsOffset+models*rangeModelBytes]); err != nil {
		return
	}
	c := ctx.Cmds
	c.BeginCompute()
	c.SetPipeline(g.pipe)
	c.SetBindGroup(0, g.group)
	groups := (count + 63) / 64
	if g.counted {
		groups = models
	}
	c.Dispatch(uint32(groups), uint32(n), 1)
	c.EndPass()
	g.active = true
}

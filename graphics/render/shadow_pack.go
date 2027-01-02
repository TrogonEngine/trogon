package render

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A second, bounded copy of rigid meshes permits one vertex/index binding
// for solid shadow draws. Keep the full vertices for material, motion,
// ray and readback paths. The free list counts position strides.
const (
	shadowPositionStride = 3 * 4
	shadowPackBytes      = 32 << 20
	shadowPackLimit      = 2 << 20
	packedLanes          = 256
	packedExtraBlocks    = 4096
)

type shadowMeshRange struct {
	start, size uint32
	firstIndex  uint32
}

type shadowPack struct {
	byMaterial map[sharedShadowKey]int
	lists      []sharedShadowList
	bindings   []casterBinding
	meshArena
	full      meshArena
	enabled   bool
	remaining []shadowRemainder
	cpuCount  int
	cpuBounds []float32
	cpuMask   []byte
	pipe      gfx.PipelineID
	positions []byte
	records   []gpuCasterBlock
	large     []packedBatch
	headers   []gpuCasterBlock
}

func (s *shadowPack) init(r *Renderer) bool {
	return s.meshArena.init(r, "shadow.packed.mesh", shadowPositionStride)
}

// Additional uploads are restricted to synchronous mesh publication. Keep
// the byte budget of streamed uploads and the dynamic mesh lifetime intact.
func (s *shadowPack) add(r *Renderer, u *MeshUpload, m *mesh) {
	if !s.enabled || u.offset != 0 || m.dynamic || m.morphs != nil || m.joints != 0 || m.cut {
		return
	}
	stride := meshVertexStride
	if m.extra {
		stride = extraStride
	}
	v, i := u.vertices, u.indices
	if len(v) == 0 || len(v)%stride != 0 || len(i) == 0 || len(i)%4 != 0 {
		return
	}
	// Favor the compact path under a tight memory budget. Large meshes with
	// per-range culling only need the full layout.
	if len(m.ranges) == 0 {
		m.packed = s.addPositions(r, v, i, stride)
	}
	if len(v) <= fullMeshLimit && len(i) <= fullMeshLimit-len(v) && s.full.init(r, "mesh.shared", sharedUnit) {
		m.shared = s.full.upload(r, v, i, sharedUnit)
	}
}

func (s *shadowPack) addPositions(r *Renderer, v, i []byte, stride int) shadowMeshRange {
	n := len(v) / stride * shadowPositionStride
	if n > shadowPackLimit || len(i) > shadowPackLimit-n || !s.init(r) {
		return shadowMeshRange{}
	}
	s.positions = slices.Grow(s.positions[:0], n)[:n]
	for at := 0; at < n; at += shadowPositionStride {
		copy(s.positions[at:at+shadowPositionStride], v[:shadowPositionStride])
		v = v[stride:]
	}
	return s.meshArena.upload(r, s.positions, i, shadowPositionStride)
}

func (s *shadowPack) close(r *Renderer) {
	if s.full.geometry != 0 {
		r.Defer(s.full.geometry.Resource())
	}
	if s.geometry != 0 {
		r.Defer(s.geometry.Resource())
	}
	*s = shadowPack{}
}

func packedShadowKey() gfx.PipelineKey {
	key := shadowKey(false)
	key.Shader = packedShadowShader
	return key
}

type packedBatch struct {
	slot, firstIndex, baseVertex uint32
}

// Small batches emit one indexed command per visible instance. Large
// batches keep their instancing and existing cooperative compaction.
// One dispatch prepares both, with no readback between lights.
func (s *shadowPack) prepare(r *Renderer) uint32 {
	stream := &r.gpuCasters
	if !s.enabled || s.geometry == 0 || r.shadowCache.customShader {
		return 0
	}
	room := min(packedExtraBlocks, len(stream.blockData)/gpuCasterBlockSize-int(stream.active))
	if room < packedLanes || int(stream.active) > room {
		return 0
	}
	pipe, ok, _ := r.ready(packedShadowKey())
	if !ok {
		return 0
	}
	s.pipe = pipe
	s.remaining = s.remaining[:0]
	s.cpuCount, s.cpuBounds = 0, s.cpuBounds[:0]
	s.records = s.records[:0]
	s.large = s.large[:0]
	clear(s.byMaterial)
	s.lists = s.lists[:0]
	for i, b := range r.depthBatches {
		// Camera compaction has its own buffer. Only per-instance LOD changes
		// the geometry that this independent shadow job must draw.
		if b.cameraSlot&cameraLODFlag != 0 || b.fading || b.morphed || b.count == 0 || (r.shadowRanges.active && r.shadowRanges.draws[i].Count != 0) {
			s.keep(i, b)
			continue
		}
		mat, m, ok := r.batchObjects(b)
		if !ok || mat.noCast {
			continue
		}
		if s.collect(i, b, mat, m) {
			continue
		}
		if mat.margin != 0 || mat.glass != nil || m.packed.size == 0 || mat.casterKey(false) != shadowKey(false) {
			s.keep(i, b)
			continue
		}
		index := batchRange(b, m)
		first := index.First + m.packed.firstIndex
		if b.casterSlot != 0 {
			s.large = append(s.large, packedBatch{b.casterSlot - 1, first, m.packed.start})
			continue
		}
		if b.count >= casterLanes {
			s.keep(i, b)
			continue
		}
		if int(b.count) > room-len(s.records) {
			return 0
		}
		s.appendRecords(r, b, index.Count+b.extraIndices, first, m.packed.start)
	}
	n := uint32(len(s.records))
	groups := (n + packedLanes - 1) / packedLanes
	size := n + groups
	if size < packedLanes || size+stream.active > uint32(room) || uint64(stream.active+groups) > r.limits.MaxComputeWorkgroupsPerDimension {
		return 0
	}
	s.headers = s.headers[:0]
	for offset := uint32(0); offset < n; offset += packedLanes {
		count := min(n-offset, uint32(packedLanes))
		arg := stream.active + offset + uint32(len(s.headers))
		s.headers = append(s.headers, gpuCasterBlock{Span: [4]uint32{offset, count, arg, 0}})
	}
	// Reserve a private copy of the large jobs. Per-layer fallbacks
	// still use the original mesh buffers and their unmodified ranges.
	s.materialLists(r, uint32(room)-stream.active)
	return uint32(len(s.headers)+len(s.records)) + stream.active
}

func (s *shadowPack) appendRecords(r *Renderer, b batch, count, first, base uint32) {
	for slot := b.first; slot < b.first+b.count; slot++ {
		bound := r.spheres[r.order[slot]]
		s.records = append(s.records, gpuCasterBlock{
			Span: [4]uint32{math.Float32bits(bound[0]), math.Float32bits(bound[1]), math.Float32bits(bound[2]), math.Float32bits(bound[3])},
			Draw: [4]uint32{count, first, base, slot},
		})
	}
}

func (s *shadowPack) upload(r *Renderer) error {
	stream := &r.gpuCasters
	start := int(stream.active) * gpuCasterBlockSize
	data := stream.blockData[start:]
	base := stream.active + uint32(len(s.headers))
	for _, job := range s.headers {
		job.Span[0] += base
		job.Encode(data)
		data = data[gpuCasterBlockSize:]
	}
	for _, rec := range s.records {
		rec.Encode(data)
		data = data[gpuCasterBlockSize:]
	}
	// Place the packed large draws after the counted lists. Preserve
	// the original span and output instance prefix in each GPU job.
	copy(data[:start], stream.blockData[:start])
	first := base + uint32(len(s.records))
	for i, b := range s.large {
		job := data[int(b.slot)*gpuCasterBlockSize:]
		putU32(job[12:], first+uint32(i))
		putU32(job[20:], b.firstIndex)
		putU32(job[28:], b.baseVertex)
	}
	end := len(stream.blockData) - len(data) + start
	stream.stats.PackedCandidates += uint32(len(s.records))
	stream.stats.PackedGroups = uint32(len(s.headers))
	return r.dev.WriteBuffer(stream.blocks, uint64(start), stream.blockData[start:end])
}

func (s *shadowPack) draw(r *Renderer, layer int) {
	g := &r.gpuCasters.layers
	c := &r.cmds
	row := (g.rows[layer] - 1) * (r.gpuCasters.active + g.extra)
	c.SetPipeline(s.pipe)
	c.SetBindGroup(2, r.defMat.group)
	c.SetVertexBuffer(0, s.geometry, 0)
	c.SetIndexBuffer(s.geometry, gfx.IndexUint32, 0)
	c.SetVertexBuffer(1, r.instBuf, 0)
	regular := len(s.headers) - len(s.bindings)
	for _, h := range s.headers[:regular] {
		c.MultiDrawIndexedIndirectCount(g.args, uint64(row+h.Span[2])*casterDrawBytes, h.Span[1])
	}
	if len(s.large) != 0 {
		c.SetVertexBuffer(1, g.out, 0)
		c.MultiDrawIndexedIndirect(g.args, uint64(row+g.extra)*casterDrawBytes, uint32(len(s.large)))
	}
	if len(s.bindings) > 0 {
		c.SetVertexBuffer(0, s.full.geometry, 0)
		c.SetIndexBuffer(s.full.geometry, gfx.IndexUint32, 0)
		c.SetVertexBuffer(1, r.instBuf, 0)
		for i, b := range s.bindings {
			h := s.headers[regular+i]
			c.SetPipeline(b.pipe)
			c.SetBindGroup(2, b.group)
			c.MultiDrawIndexedIndirectCount(g.args, uint64(row+h.Span[2])*casterDrawBytes, h.Span[1])
		}
	}
}

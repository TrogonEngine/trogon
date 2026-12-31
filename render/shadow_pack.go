package render

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// A second, bounded copy of rigid meshes permits one vertex/index binding
// for solid shadow draws. Keep the full vertices for material, motion,
// ray and readback paths. The free list counts position strides.
const (
	shadowPositionStride = 3 * 4
	shadowPackBytes      = 32 << 20
	shadowPackLimit      = 512 << 10
	packedLanes          = 256
	packedExtraBlocks    = 4096
)

type shadowMeshRange struct {
	start, size uint32
	firstIndex  uint32
}

type shadowPack struct {
	enabled   bool
	geometry  gfx.BufferID
	free      []shadowMeshRange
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
	if s.geometry != 0 {
		return true
	}
	if r.StreamingHeadroom() < shadowPackBytes {
		return false
	}
	id, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "shadow.packed.mesh", Size: shadowPackBytes, Usage: gfx.BufferIndex | gfx.BufferVertex | gfx.BufferCopyDst, Tag: gfx.MemMesh})
	if err != nil {
		s.enabled = false
		return false
	}
	s.geometry = id
	s.free = []shadowMeshRange{{size: shadowPackBytes / shadowPositionStride}}
	return true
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
	if len(v) == 0 || len(v)%stride != 0 || len(i) == 0 {
		return
	}
	n := len(v) / stride * shadowPositionStride
	if n > shadowPackLimit || len(i) > shadowPackLimit-n || !s.init(r) {
		return
	}
	size := uint32((n + len(i) + shadowPositionStride - 1) / shadowPositionStride)
	for j, f := range s.free {
		if size > f.size {
			continue
		}
		// Both rigid layouts start with three float32 position components.
		// Copy their bits once at publication, with no unpacking per frame.
		s.positions = slices.Grow(s.positions[:0], n)[:n]
		for at := 0; at < n; at += shadowPositionStride {
			copy(s.positions[at:at+shadowPositionStride], v[:shadowPositionStride])
			v = v[stride:]
		}
		offset := uint64(f.start) * shadowPositionStride
		if r.dev.WriteBuffer(s.geometry, offset, s.positions) != nil || r.dev.WriteBuffer(s.geometry, offset+uint64(n), i) != nil {
			return
		}
		m.packed = shadowMeshRange{start: f.start, size: size, firstIndex: uint32(offset+uint64(n)) / 4}
		f.start += size
		f.size -= size
		if f.size == 0 {
			s.free = slices.Delete(s.free, j, j+1)
		} else {
			s.free[j] = f
		}
		return
	}
}

// Ordered queue writes to a reclaimed range follow all previous submissions,
// just like updates of the shared instance buffer.
func (s *shadowPack) remove(f shadowMeshRange) {
	if f.size == 0 {
		return
	}
	f.firstIndex = 0
	j := 0
	for j < len(s.free) && s.free[j].start < f.start {
		j++
	}
	if j < len(s.free) && f.start+f.size == s.free[j].start {
		f.size += s.free[j].size
		s.free = slices.Delete(s.free, j, j+1)
	}
	if j > 0 && s.free[j-1].start+s.free[j-1].size == f.start {
		s.free[j-1].size += f.size
		return
	}
	s.free = slices.Insert(s.free, j, f)
}

func (s *shadowPack) close(r *Renderer) {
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
	for i, b := range r.depthBatches {
		if b.cameraSlot != 0 || b.fading || b.morphed || b.count == 0 || (r.shadowRanges.active && r.shadowRanges.draws[i].Count != 0) {
			s.keep(i, b)
			continue
		}
		mat, m, ok := r.batchObjects(b)
		if !ok || mat.noCast || mat.margin != 0 || mat.glass != nil || m.packed.size == 0 || mat.casterKey(false) != shadowKey(false) {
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
		for slot := b.first; slot < b.first+b.count; slot++ {
			bound := r.spheres[r.order[slot]]
			s.records = append(s.records, gpuCasterBlock{
				Span: [4]uint32{math.Float32bits(bound[0]), math.Float32bits(bound[1]), math.Float32bits(bound[2]), math.Float32bits(bound[3])},
				Draw: [4]uint32{index.Count + b.extraIndices, first, m.packed.start, slot},
			})
		}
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
	return size + stream.active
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
	for _, h := range s.headers {
		c.MultiDrawIndexedIndirectCount(g.args, uint64(row+h.Span[2])*casterDrawBytes, h.Span[1])
	}
	if len(s.large) != 0 {
		c.SetVertexBuffer(1, g.out, 0)
		c.MultiDrawIndexedIndirect(g.args, uint64(row+g.extra)*casterDrawBytes, uint32(len(s.large)))
	}
}

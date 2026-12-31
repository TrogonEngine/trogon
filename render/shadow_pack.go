package render

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// A second, bounded copy of rigid meshes permits one vertex/index binding
// for all rigid shadow draws in the same depth pipeline. The individual mesh buffers still serve
// material, motion, ray and readback paths. Units are whole vertex strides.
const (
	shadowPackBytes   = 32 << 20
	shadowPackLimit   = 512 << 10
	packedLanes       = 256
	packedExtraBlocks = 4096
)

type shadowMeshRange struct {
	start, size uint32
	firstIndex  uint32
}

type shadowPack struct {
	enabled   bool
	geometry  gfx.BufferID
	free      []shadowMeshRange
	remaining []int
	buckets   []packBucket
	headers   []gpuCasterBlock
	used      int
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
	s.free = []shadowMeshRange{{size: shadowPackBytes / meshVertexStride}}
	return true
}

// Additional uploads are restricted to synchronous mesh publication. Keep
// the byte budget of streamed uploads and the dynamic mesh lifetime intact.
func (s *shadowPack) add(r *Renderer, u *MeshUpload, m *mesh) {
	if !s.enabled || u.offset != 0 || m.dynamic || m.morphs != nil || m.joints != 0 || m.extra || m.cut {
		return
	}
	v, i := u.vertices, u.indices
	if len(v) == 0 || len(i) == 0 || len(v) > shadowPackLimit || len(i) > shadowPackLimit-len(v) || !s.init(r) {
		return
	}
	size := uint32((len(v) + len(i) + meshVertexStride - 1) / meshVertexStride)
	for j, f := range s.free {
		if size > f.size {
			continue
		}
		offset := uint64(f.start) * meshVertexStride
		// Failed writes have no readers. Leave the range free, with the
		// mesh's normal buffers still valid for all draws.
		if r.dev.WriteBuffer(s.geometry, offset, v) != nil || r.dev.WriteBuffer(s.geometry, offset+uint64(len(v)), i) != nil {
			return
		}
		m.packed = shadowMeshRange{start: f.start, size: size, firstIndex: uint32(offset+uint64(len(v))) / 4}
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

type packBucket struct {
	pipe    gfx.PipelineID
	records []gpuCasterBlock
}

// prepare partitions solid draws by depth pipeline once per frame.
// A zero result leaves the original depth list intact for all pages.
// Each group reserves a full record for the count so the next group
// and the next row stay on the original 20-byte stride.
func (s *shadowPack) prepare(r *Renderer) uint32 {
	stream := &r.gpuCasters
	if !s.enabled || s.geometry == 0 || r.shadowCache.customShader {
		return 0
	}
	room := min(packedExtraBlocks, len(stream.blockData)/gpuCasterBlockSize-int(stream.active))
	if room < packedLanes {
		return 0
	}
	s.remaining = s.remaining[:0]
	s.used = 0
	size := 0
	for i, b := range r.depthBatches {
		if b.casterSlot != 0 || b.cameraSlot != 0 || b.fading || b.morphed || b.count == 0 ||
			b.count >= casterLanes || (r.shadowRanges.active && r.shadowRanges.draws[i].Count != 0) {
			s.remaining = append(s.remaining, i)
			continue
		}
		mat, m, ok := r.batchObjects(b)
		if !ok || mat.noCast || mat.margin != 0 || mat.glass != nil || m.packed.size == 0 {
			s.remaining = append(s.remaining, i)
			continue
		}
		key := r.meshKey(m, mat.casterKey(false), b)
		if key.Shader != shadowShader {
			s.remaining = append(s.remaining, i)
			continue
		}
		pipe, ok, _ := r.ready(key)
		if !ok {
			s.remaining = append(s.remaining, i)
			continue
		}
		k := 0
		for k < s.used && s.buckets[k].pipe != pipe {
			k++
		}
		if k == s.used {
			if k == len(s.buckets) {
				s.buckets = append(s.buckets, packBucket{})
			}
			bucket := &s.buckets[k]
			bucket.pipe = pipe
			bucket.records = bucket.records[:0]
			s.used++
		}
		bucket := &s.buckets[k]
		index := batchRange(b, m)
		for slot := b.first; slot < b.first+b.count; slot++ {
			if len(bucket.records)%packedLanes == 0 {
				size++
			}
			size++
			if size > room {
				return 0
			}
			bound := r.spheres[r.order[slot]]
			record := gpuCasterBlock{
				Span: [4]uint32{math.Float32bits(bound[0]), math.Float32bits(bound[1]), math.Float32bits(bound[2]), math.Float32bits(bound[3])},
				Draw: [4]uint32{index.Count + b.extraIndices, index.First + m.packed.firstIndex, m.packed.start, slot},
			}
			bucket.records = append(bucket.records, record)
		}
	}
	if size < packedLanes {
		return 0
	}
	s.headers = s.headers[:0]
	offset := uint32(0)
	for k := range s.used {
		bucket := &s.buckets[k]
		for remaining := len(bucket.records); remaining > 0; remaining -= packedLanes {
			count := uint32(min(remaining, packedLanes))
			arg := stream.active + offset + uint32(len(s.headers))
			s.headers = append(s.headers, gpuCasterBlock{Span: [4]uint32{offset, count, arg, 0}})
			offset += count
		}
	}
	if uint64(stream.active)+uint64(len(s.headers)) > r.limits.MaxComputeWorkgroupsPerDimension {
		return 0
	}
	return uint32(size)
}

// The first stream.active records are the existing large batches. Append
// group headers followed by bounds and draw ranges. The dispatch's X
// coordinate selects the batch or header and Y selects the page.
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
	for k := range s.used {
		stream.stats.PackedCandidates += uint32(len(s.buckets[k].records))
		for _, rec := range s.buckets[k].records {
			rec.Encode(data)
			data = data[gpuCasterBlockSize:]
		}
	}
	stream.stats.PackedGroups = uint32(len(s.headers))
	return r.dev.WriteBuffer(stream.blocks, uint64(start), stream.blockData[start:len(stream.blockData)-len(data)])
}

func (s *shadowPack) draw(r *Renderer, layer int) {
	g := &r.gpuCasters.layers
	c := &r.cmds
	row := (g.rows[layer] - 1) * (r.gpuCasters.active + g.extra)
	j := 0
	for k := range s.used {
		bucket := &s.buckets[k]
		c.SetPipeline(bucket.pipe)
		c.SetBindGroup(2, r.defMat.group)
		if k == 0 {
			c.SetVertexBuffer(0, s.geometry, 0)
			c.SetIndexBuffer(s.geometry, gfx.IndexUint32, 0)
			c.SetVertexBuffer(1, r.instBuf, 0)
		}
		for left := len(bucket.records); left > 0; left -= packedLanes {
			h := s.headers[j].Span
			c.MultiDrawIndexedIndirectCount(g.args, uint64(row+h[2])*casterDrawBytes, h[1])
			j++
		}
	}
}

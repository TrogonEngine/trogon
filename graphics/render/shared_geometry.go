package render

import (
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A 192-byte unit aligns both 48- and 64-byte vertices. Native draws can
// select a vertex by its signed base index without rebinding the buffer.
// Keep the original buffers for readback, custom shaders and other passes.
const (
	sharedUnit      = 4 * meshVertexStride
	fullMeshLimit   = 16 << 20
	largeArenaBytes = 2 * shadowPackBytes
)

type meshArena struct {
	geometry gfx.BufferID
	free     []shadowMeshRange
	failed   bool
}

func (s *meshArena) init(r *Renderer, label string, unit uint32) bool {
	if s.geometry != 0 {
		return true
	}
	if s.failed {
		return false
	}
	room := r.StreamingHeadroom()
	if room < shadowPackBytes {
		return false
	}
	// Keep at least three quarters of the reported room available to
	// textures and targets when growing beyond the compact budget.
	size := uint64(shadowPackBytes)
	if r.limits.MaxBufferSize >= largeArenaBytes && room >= 4*largeArenaBytes {
		size = largeArenaBytes
	}
	desc := gfx.BufferDesc{Label: label, Size: size, Usage: gfx.BufferVertex | gfx.BufferIndex | gfx.BufferCopyDst, Tag: gfx.MemMesh}
	id, err := r.dev.CreateBuffer(&desc)
	if err != nil && desc.Size > shadowPackBytes {
		desc.Size = shadowPackBytes
		id, err = r.dev.CreateBuffer(&desc)
	}
	if err != nil {
		s.failed = true
		return false
	}
	s.geometry = id
	s.free = []shadowMeshRange{{size: uint32(desc.Size) / unit}}
	return true
}

// Commit the range only after both writes succeed. No public draw can
// reference a failed or partially populated allocation.
func (s *meshArena) upload(r *Renderer, v, idx []byte, unit uint32) shadowMeshRange {
	size := (uint32(len(v)+len(idx)) + unit - 1) / unit
	for j, f := range s.free {
		if size > f.size {
			continue
		}
		offset := uint64(f.start) * uint64(unit)
		indices := offset + uint64(len(v))
		if r.dev.WriteBuffer(s.geometry, offset, v) != nil || r.dev.WriteBuffer(s.geometry, indices, idx) != nil {
			break
		}
		if size == f.size {
			s.free = slices.Delete(s.free, j, j+1)
		} else {
			s.free[j].start += size
			s.free[j].size -= size
		}
		return shadowMeshRange{start: f.start, size: size, firstIndex: uint32(indices / 4)}
	}
	return shadowMeshRange{}
}

// Ordered queue writes to a reclaimed range follow all previous submissions,
// just like updates of the shared instance buffer.
func (s *meshArena) remove(f shadowMeshRange) {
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

// sharedBase is in vertices of the pipeline's active layout.
func (m *mesh) sharedBase() uint32 {
	if m.extra {
		return m.shared.start * (sharedUnit / extraStride)
	}
	return m.shared.start * (sharedUnit / meshVertexStride)
}

func (r *Renderer) geometry(m *mesh) (gfx.BufferID, gfx.BufferID, uint32, int32) {
	if m.shared.size != 0 {
		id := r.packedShadows.full.geometry
		return id, id, m.shared.firstIndex, int32(m.sharedBase())
	}
	return m.vbuf, m.ibuf, 0, 0
}

package render

import (
	"encoding/binary"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Packed leaves reference two words: a shared cloud header and a PLY
// index. The GPU copies the original compressed stream into ray coverage.
// Editable leaves carry their axes, tint and optional SH coefficients.
type raySplatRef struct {
	cloud gfx.TextureID
	index uint32
}
type raySplatTree struct {
	root     uint32
	refs     []raySplatRef
	editable []gfx.Billboard
	bands    []mgl32.Vec3
}

func (s *raySplatTree) changed(p *gfx.FramePacket) bool {
	n, edit := 0, 0
	for i := range p.Billboards {
		q := &p.Billboards[i]
		if q.GaussianDepth <= 0 {
			continue
		}
		if n >= len(s.refs) || s.refs[n] != (raySplatRef{q.PackedCloud, q.PackedIndex}) {
			return true
		}
		if q.PackedCloud == 0 {
			if edit >= len(s.editable) || s.editable[edit] != *q {
				return true
			}
			edit++
		}
		n++
	}
	return n != len(s.refs) || edit > 0 && !slices.Equal(s.bands, p.GaussianSH)
}

func (s *raySplatTree) pack(c *rayCoverage, r *Renderer, p *gfx.FramePacket) bool {
	s.root = 0
	s.refs = s.refs[:0]
	s.editable = s.editable[:0]
	s.bands = s.bands[:0]
	var b bvhBuilder
	var indices []int
	bytes := uint64(len(c.data))
	for i := range p.Billboards {
		q := &p.Billboards[i]
		if q.GaussianDepth <= 0 {
			continue
		}
		radius := 3 * max(q.HalfSize[0], q.HalfSize[1], q.GaussianDepth)
		if !finite(radius) || !finite(q.Position[:]...) || min(q.HalfSize[0], q.HalfSize[1]) <= 0 {
			return false
		}
		extent := mgl32.Vec3{radius, radius, radius}
		b.lo = append(b.lo, q.Position.Sub(extent))
		b.hi = append(b.hi, q.Position.Add(extent))
		indices = append(indices, i)
		s.refs = append(s.refs, raySplatRef{q.PackedCloud, q.PackedIndex})
		bytes += 8
		if q.PackedCloud == 0 {
			sh := q.GaussianSH
			if sh.Count != 0 && (!completeSH(int(sh.Count)) || uint64(sh.Count)+uint64(sh.First) > uint64(len(p.GaussianSH))) {
				return false
			}
			bytes += 64 + 12*uint64(sh.Count)
			s.editable = append(s.editable, *q)
		} else if int(q.PackedIndex) >= r.splatSort.clouds[q.PackedCloud].total {
			return false
		}
	}
	if len(indices) == 0 {
		return true
	}
	b.build(8)
	bytes += uint64(len(b.nodes)) * 32
	for k := range c.active {
		bytes += 4 * uint64(k.cloud.words)
	}
	if bytes > min(r.cullLimit(), uint64(math.MaxInt), uint64(math.MaxUint32)) {
		return false
	}
	if len(s.editable) > 0 {
		s.bands = append(s.bands, p.GaussianSH...)
	}
	s.root = uint32(len(c.data) / 4)
	var visit func(uint32)
	visit = func(i uint32) {
		node := b.nodes[i]
		start := len(c.data)
		c.data = appendFloats(c.data, node.lo[0], node.lo[1], node.lo[2], 0, node.hi[0], node.hi[1], node.hi[2], 0)
		putU32(c.data[start+28:], node.count)
		if node.count == 0 {
			visit(node.leftOrFirst)
			visit(node.leftOrFirst + 1)
		} else {
			for _, j := range b.order[node.leftOrFirst:][:node.count] {
				q := &p.Billboards[indices[j]]
				if q.PackedCloud != 0 {
					c.data = binary.LittleEndian.AppendUint32(c.data, c.active[r.rayCloud(q.PackedCloud)])
					c.data = binary.LittleEndian.AppendUint32(c.data, q.PackedIndex)
					continue
				}
				c.data = binary.LittleEndian.AppendUint32(c.data, 0)
				c.data = binary.LittleEndian.AppendUint32(c.data, q.GaussianSH.Count)
				c.data = appendFloats(c.data, q.Position[:]...)
				c.data = appendFloats(c.data, q.HalfSize[0], q.HalfSize[1], q.GaussianDepth)
				c.data = appendFloats(c.data, q.Right[:]...)
				c.data = appendFloats(c.data, q.Up[:]...)
				c.data = appendFloats(c.data, q.Color[:]...)
				for k := range q.GaussianSH.Count {
					c.data = appendFloats(c.data, p.GaussianSH[q.GaussianSH.First+k][:]...)
				}
			}
		}
		putU32(c.data[start+12:], uint32((len(c.data)-start)/4))
	}
	visit(0)
	return true
}

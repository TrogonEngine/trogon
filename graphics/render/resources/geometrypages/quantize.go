package geometrypages

import (
	"encoding/binary"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// All pages of an object share one 16-bit lattice, including collapse
// destinations. Independent per-page bounds would split shared edges.
type lattice struct{ low, extent mgl32.Vec3 }

func meshLattice(m *gfx.MeshData) lattice {
	lo := mgl32.Vec3(m.Vertices[:3])
	hi := lo
	for j := 0; j < len(m.Vertices); j += m.Format.Floats() {
		for k := range 3 {
			lo[k] = min(lo[k], m.Vertices[j+k])
			hi[k] = max(hi[k], m.Vertices[j+k])
		}
	}
	return lattice{lo, hi.Sub(lo)}
}
func (l lattice) write(dst []byte) {
	for i := range 3 {
		binary.LittleEndian.PutUint32(dst[4*i:], math.Float32bits(l.low[i]))
		binary.LittleEndian.PutUint32(dst[12+4*i:], math.Float32bits(l.extent[i]))
	}
}
func (l *lattice) read(src []byte) bool {
	for i := range 3 {
		l.low[i] = math.Float32frombits(binary.LittleEndian.Uint32(src[4*i:]))
		l.extent[i] = math.Float32frombits(binary.LittleEndian.Uint32(src[12+4*i:]))
		if !finite(l.low[i]) || !finite(l.extent[i]) || l.extent[i] < 0 {
			return false
		}
	}
	return finite(l.low.Len()) && finite(l.extent.Len())
}
func (l lattice) pack(dst []byte, p mgl32.Vec3) []byte {
	for k, x := range p {
		var q uint16
		if l.extent[k] != 0 {
			q = uint16(min(65535, max(0, math.Round(65535*(float64(x)-float64(l.low[k]))/float64(l.extent[k])))))
		}
		dst = binary.LittleEndian.AppendUint16(dst, q)
	}
	return dst
}
func (l lattice) point(src []byte) (p mgl32.Vec3) {
	for k := range p {
		p[k] = float32(float64(l.low[k]) + float64(binary.LittleEndian.Uint16(src[k*2:]))*float64(l.extent[k])/65535)
	}
	return p
}

func packedSize(f gfx.MeshFormat, n, indices int) int {
	stride := 12
	if f != gfx.MeshPosNormal {
		stride += 16 + 4*(f.Floats()-12)
	}
	width := 2
	if n > 65536 {
		width = 4
	}
	return stride*n + width*indices
}
func (l lattice) encode(dst []byte, m *gfx.MeshData, links []collapse) []byte {
	b := binary.LittleEndian
	stride := m.Format.Floats()
	for off := 0; off < len(m.Vertices); off += stride {
		v := m.Vertices[off : off+stride]
		dst = l.pack(dst, mgl32.Vec3(v[:3]))
		for j := 3; j < stride; j++ {
			if j < 6 || j >= 8 && j < 12 {
				q := int16(math.Round(32767 * float64(max(-1, min(1, v[j])))))
				dst = b.AppendUint16(dst, uint16(q))
			} else {
				dst = b.AppendUint32(dst, math.Float32bits(v[j]))
			}
		}
	}
	for _, i := range m.Indices {
		if len(m.Vertices)/stride <= 65536 {
			dst = b.AppendUint16(dst, uint16(i))
		} else {
			dst = b.AppendUint32(dst, i)
		}
	}
	dst = b.AppendUint32(dst, uint32(len(links)))
	for _, v := range links {
		dst = b.AppendUint32(dst, v.index)
		dst = l.pack(dst, v.target)
	}
	return dst
}

// The caller checks packedSize plus the fixed count and skin fields before
// allocating vertex slices. Validate the variable-length links separately.
func (l lattice) decode(src []byte, m *gfx.MeshData, blend bool) ([]byte, []collapse, bool) {
	b := binary.LittleEndian
	stride := m.Format.Floats()
	n := len(m.Vertices) / stride
	for off := 0; off < len(m.Vertices); off += stride {
		v := m.Vertices[off : off+stride]
		p := l.point(src)
		copy(v, p[:])
		src = src[6:]
		for j := 3; j < stride; j++ {
			if j < 6 || j >= 8 && j < 12 {
				v[j] = max(-1, float32(int16(b.Uint16(src)))/32767)
				src = src[2:]
			} else {
				v[j] = math.Float32frombits(b.Uint32(src))
				src = src[4:]
				if !finite(v[j]) {
					return nil, nil, false
				}
			}
		}
	}
	for j := range m.Indices {
		if n <= 65536 {
			m.Indices[j] = uint32(b.Uint16(src))
			src = src[2:]
		} else {
			m.Indices[j] = b.Uint32(src)
			src = src[4:]
		}
		if m.Indices[j] >= uint32(n) {
			return nil, nil, false
		}
	}
	count := b.Uint32(src)
	src = src[4:]
	if count > uint32(n) || int(count) > len(src)/10 {
		return nil, nil, false
	}
	var links []collapse
	var prev uint32
	for j := range count {
		idx := b.Uint32(src)
		if idx >= uint32(n) || j > 0 && idx <= prev {
			return nil, nil, false
		}
		if blend {
			links = append(links, collapse{idx, l.point(src[4:])})
		}
		prev = idx
		src = src[10:]
	}
	return src, links, true
}

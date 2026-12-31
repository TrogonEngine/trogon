package usd

import (
	"encoding/binary"
	"fmt"
)

// Crate records carry their own sizes and pointers. Unwind only a
// deliberate parse error, leaving programming errors visible to tests.
type invalidCrate struct{ message string }

func reject(msg string) { panic(invalidCrate{msg}) }

type cursor struct {
	data []byte
	pos  int
}

func (r *cursor) take(n int) []byte {
	if n < 0 || n > len(r.data)-r.pos {
		reject("truncated record")
	}
	p := r.pos
	r.pos += n
	return r.data[p:r.pos]
}
func (r *cursor) byte() byte  { return r.take(1)[0] }
func (r *cursor) u16() uint16 { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *cursor) u32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *cursor) u64() uint64 { return binary.LittleEndian.Uint64(r.take(8)) }
func (r *cursor) size(limit int) int {
	n := r.u64()
	if n > uint64(limit) {
		reject(fmt.Sprintf("count %d exceeds %d", n, limit))
	}
	return int(n)
}
func (r *cursor) relative() {
	pos := int64(r.pos)
	delta := int64(r.u64())
	if delta < -pos || delta > int64(len(r.data))-pos {
		reject("invalid relative offset")
	}
	r.pos = int(pos + delta)
}

// A USD FastCompression payload has one LZ4 block for any file within
// the viewer's size limit. Integer streams give an upper bound on the
// expanded length, while byte streams give the exact length.
func (r *cursor) block(limit int) []byte {
	in := cursor{data: r.take(r.size(len(r.data)))}
	if in.byte() != 0 {
		reject("unsupported multi-chunk block")
	}
	out := make([]byte, 0, limit)
	length := func(n int) int {
		if n == 15 {
			for {
				extra := int(in.byte())
				n += extra
				if n > limit {
					reject("oversized LZ4 sequence")
				}
				if extra != 255 {
					break
				}
			}
		}
		return n
	}
	for in.pos < len(in.data) {
		cmd := in.byte()
		n := length(int(cmd >> 4))
		if n > limit-len(out) {
			reject("excess LZ4 literals")
		}
		out = append(out, in.take(n)...)
		if in.pos == len(in.data) {
			break
		}
		distance := int(in.u16())
		n = 4 + length(int(cmd&15))
		if distance == 0 || distance > len(out) || n > limit-len(out) {
			reject("invalid LZ4 match")
		}
		// Matches can overlap the newly appended bytes.
		for range n {
			out = append(out, out[len(out)-distance])
		}
	}
	return out
}

// Crate int64 arrays use wider literals than the int32 streams used
// for topology. Keep the running sum unsigned to support wraparound.
func (r *cursor) integers64(n int) []int64 {
	codeBytes := (n + 3) / 4
	b := cursor{data: r.block(8 + codeBytes + 8*n)}
	common := b.u64()
	codes := b.take(codeBytes)
	values := make([]int64, n)
	var prev uint64
	for i := range values {
		switch (codes[i/4] >> ((i % 4) * 2)) & 3 {
		case 0:
			prev += common
		case 1:
			prev += uint64(int16(b.u16()))
		case 2:
			prev += uint64(int32(b.u32()))
		case 3:
			prev += b.u64()
		}
		values[i] = int64(prev)
	}
	if b.pos != len(b.data) {
		reject("trailing 64-bit integer data")
	}
	return values
}

// Two bits per delta select the common delta or a signed 8/16/32-bit
// literal. Accumulate in uint32 so wraparound is identical on Wasm.
func (r *cursor) integers(n int) []int32 {
	codeBytes := (n + 3) / 4
	b := cursor{data: r.block(4 + codeBytes + 4*n)}
	common := b.u32()
	codes := b.take(codeBytes)
	a := make([]int32, n)
	var prev uint32
	for i := range a {
		switch (codes[i/4] >> (2 * (i % 4))) & 3 {
		case 0:
			prev += common
		case 1:
			prev += uint32(int8(b.byte()))
		case 2:
			prev += uint32(int16(b.u16()))
		case 3:
			prev += b.u32()
		}
		a[i] = int32(prev)
	}
	if b.pos != len(b.data) {
		reject("trailing integer data")
	}
	return a
}

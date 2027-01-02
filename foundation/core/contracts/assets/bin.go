package assets

import (
	"encoding/binary"
	"fmt"
	"math"
)

// enc appends little-endian values to a buffer.
type enc struct{ b []byte }

func (e *enc) u8(v uint8)   { e.b = append(e.b, v) }
func (e *enc) u16(v uint16) { e.b = binary.LittleEndian.AppendUint16(e.b, v) }
func (e *enc) u32(v uint32) { e.b = binary.LittleEndian.AppendUint32(e.b, v) }
func (e *enc) u64(v uint64) { e.b = binary.LittleEndian.AppendUint64(e.b, v) }
func (e *enc) bool(v bool) {
	if v {
		e.u8(1)
	} else {
		e.u8(0)
	}
}

// f32 writes a float in canonical form: every NaN as one quiet NaN and -0
// as +0, so equal values encode to equal bytes.
func (e *enc) f32(v float32) { e.u32(math.Float32bits(canonF32(v))) }
func (e *enc) guid(g GUID)   { e.b = append(e.b, g[:]...) }
func (e *enc) str(s string)  { e.u32(uint32(len(s))); e.b = append(e.b, s...) }
func (e *enc) bytes(p []byte) {
	e.u32(uint32(len(p)))
	e.b = append(e.b, p...)
}

func canonF32(v float32) float32 {
	if v != v {
		return math.Float32frombits(0x7fc00000)
	}
	if v == 0 {
		return 0
	}
	return v
}

// dec reads little-endian values, checking every read against the input.
// After the first failure every read returns zero and err stays set.
type dec struct {
	b      []byte
	off    int
	err    error
	maxStr int
}

func (d *dec) fail(format string, args ...any) {
	if d.err == nil {
		d.err = fmt.Errorf("%w: %s", ErrCorrupt, fmt.Sprintf(format, args...))
	}
}

func (d *dec) take(n int) []byte {
	if d.err != nil {
		return nil
	}
	if n < 0 || len(d.b)-d.off < n {
		d.fail("truncated at offset %d (need %d bytes)", d.off, n)
		return nil
	}
	p := d.b[d.off : d.off+n]
	d.off += n
	return p
}

func (d *dec) u8() uint8 {
	if p := d.take(1); p != nil {
		return p[0]
	}
	return 0
}

func (d *dec) u16() uint16 {
	if p := d.take(2); p != nil {
		return binary.LittleEndian.Uint16(p)
	}
	return 0
}

func (d *dec) u32() uint32 {
	if p := d.take(4); p != nil {
		return binary.LittleEndian.Uint32(p)
	}
	return 0
}

func (d *dec) u64() uint64 {
	if p := d.take(8); p != nil {
		return binary.LittleEndian.Uint64(p)
	}
	return 0
}

func (d *dec) bool() bool {
	switch v := d.u8(); v {
	case 0:
		return false
	case 1:
		return true
	default:
		d.fail("bool byte %d", v)
		return false
	}
}

func (d *dec) f32() float32 { return canonF32(math.Float32frombits(d.u32())) }

func (d *dec) guid() GUID {
	var g GUID
	copy(g[:], d.take(16))
	return g
}

// count reads a uint32 count and checks it against limit and against the
// bytes left, given each item takes at least minSize bytes.
func (d *dec) count(what string, limit, minSize int) int {
	u := d.u32()
	if d.err != nil {
		return 0
	}
	// Compared before the conversion: a large count is negative in a 32-bit
	// int.
	if int64(u) > int64(limit) {
		d.err = fmt.Errorf("%w: %d %s (limit %d)", ErrLimit, u, what, limit)
		return 0
	}
	n := int(u)
	if minSize > 0 && n > (len(d.b)-d.off)/minSize {
		d.fail("%d %s do not fit in %d bytes", n, what, len(d.b)-d.off)
		return 0
	}
	return n
}

func (d *dec) str() string {
	n := d.count("string bytes", d.maxStr, 1)
	return string(d.take(n))
}

func (d *dec) bytes(limit int) []byte {
	n := d.count("bytes", limit, 1)
	p := d.take(n)
	if p == nil {
		return nil
	}
	return append([]byte(nil), p...)
}

// end fails unless every byte was read.
func (d *dec) end() {
	if d.err == nil && d.off != len(d.b) {
		d.fail("%d trailing bytes", len(d.b)-d.off)
	}
}

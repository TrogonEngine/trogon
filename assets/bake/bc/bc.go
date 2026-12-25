// Package bc encodes and decodes the block-compressed texture formats of
// the bake format: BC1, BC4, BC5 and BC7 (mode 6 only).
//
// Decision 0003 is open; this follows its working assumption (option A):
// pure-Go BC1/4/5 plus single-mode BC7, in the bake library.
//
// The encoders use integer arithmetic only, so their output is the same
// on every CPU and a CI double-bake can compare bytes (§15.15, rule W9).
// They favour speed and determinism over the last decibel: endpoints come
// from the colour bounding box, oriented along the colours' correlation
// and either inset or not, whichever fits the block better, and every
// texel then takes its nearest palette entry.
//
// The decoders exist for tests and for the loader's fallback on a device
// without BC support. The BC7 decoder reads mode 6 blocks only, which is
// every block this encoder writes.
package bc

import (
	"encoding/binary"
	"fmt"

	"github.com/trogonengine/trogon/core/contracts/assets"
)

// Encode compresses a w by h RGBA8 image (4 bytes a texel, rows packed)
// into format f. BC1 ignores alpha (opaque colour); BC4 encodes red; BC5
// red and green. Edges that do not fill a block are padded by repeating
// the last row and column.
func Encode(f assets.TextureFormat, rgba []byte, w, h int) ([]byte, error) {
	if w <= 0 || h <= 0 || len(rgba) != 4*w*h {
		return nil, fmt.Errorf("bc: %d bytes for a %dx%d RGBA8 image", len(rgba), w, h)
	}
	var enc func(dst []byte, px *[64]byte)
	switch f {
	case assets.TexBC1, assets.TexBC1SRGB:
		enc = encodeBC1
	case assets.TexBC4:
		enc = func(dst []byte, px *[64]byte) { encodeBC4(dst, px, 0) }
	case assets.TexBC5:
		enc = func(dst []byte, px *[64]byte) { encodeBC4(dst, px, 0); encodeBC4(dst[8:], px, 1) }
	case assets.TexBC7, assets.TexBC7SRGB:
		enc = encodeBC7Mode6
	default:
		return nil, fmt.Errorf("bc: %s is not a block format", f)
	}
	bw, bh := (w+3)/4, (h+3)/4
	size := f.BlockBytes()
	out := make([]byte, bw*bh*size)
	var px [64]byte
	for by := range bh {
		for bx := range bw {
			for y := range 4 {
				sy := min(by*4+y, h-1)
				for x := range 4 {
					sx := min(bx*4+x, w-1)
					copy(px[(y*4+x)*4:], rgba[(sy*w+sx)*4:(sy*w+sx)*4+4])
				}
			}
			enc(out[(by*bw+bx)*size:], &px)
		}
	}
	return out, nil
}

// Decode expands a w by h image in block format f to RGBA8. Channels a
// format does not store read as 0, alpha as 255.
func Decode(f assets.TextureFormat, data []byte, w, h int) ([]byte, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("bc: %dx%d image", w, h)
	}
	if int64(len(data)) != f.MipBytes(uint32(w), uint32(h)) || !f.Compressed() {
		return nil, fmt.Errorf("bc: %d bytes for a %dx%d %s image", len(data), w, h, f)
	}
	bw, bh := (w+3)/4, (h+3)/4
	size := f.BlockBytes()
	out := make([]byte, 4*w*h)
	var px [64]byte
	for by := range bh {
		for bx := range bw {
			b := data[(by*bw+bx)*size:]
			px = [64]byte{}
			switch f {
			case assets.TexBC1, assets.TexBC1SRGB:
				decodeBC1(&px, b)
			case assets.TexBC4:
				decodeBC4(&px, b, 0)
				setAlpha(&px)
			case assets.TexBC5:
				decodeBC4(&px, b, 0)
				decodeBC4(&px, b[8:], 1)
				setAlpha(&px)
			case assets.TexBC7, assets.TexBC7SRGB:
				if err := decodeBC7(&px, b); err != nil {
					return nil, fmt.Errorf("bc: block %d,%d: %w", bx, by, err)
				}
			}
			for y := range 4 {
				for x := range 4 {
					if sx, sy := bx*4+x, by*4+y; sx < w && sy < h {
						copy(out[(sy*w+sx)*4:], px[(y*4+x)*4:(y*4+x)*4+4])
					}
				}
			}
		}
	}
	return out, nil
}

func setAlpha(px *[64]byte) {
	for i := 3; i < 64; i += 4 {
		px[i] = 255
	}
}

func sq(x int) int { return x * x }

// orient returns the low and high corner of the bounding box of the first
// n channels of the block, with each channel's ends swapped where it falls
// as the reference channel (the one with the widest range) rises, so the
// segment between the corners follows the colours' main direction. With
// inset, the box shrinks by 1/16 of its size on each side, which suits
// noisy blocks, whose extremes are outliers; smooth ramps fit better
// without it.
func orient(px *[64]byte, n int, inset bool) (lo, hi [4]int) {
	var sum [4]int
	for c := range n {
		lo[c], hi[c] = 255, 0
	}
	for i := range 16 {
		for c := range n {
			v := int(px[i*4+c])
			lo[c], hi[c] = min(lo[c], v), max(hi[c], v)
			sum[c] += v
		}
	}
	ref := 0
	for c := 1; c < n; c++ {
		if hi[c]-lo[c] > hi[ref]-lo[ref] {
			ref = c
		}
	}
	var cov [4]int
	for i := range 16 {
		d := 16*int(px[i*4+ref]) - sum[ref]
		for c := range n {
			cov[c] += d * (16*int(px[i*4+c]) - sum[c])
		}
	}
	for c := range n {
		if inset {
			d := (hi[c] - lo[c]) >> 4
			lo[c] += d
			hi[c] -= d
		}
		if cov[c] < 0 {
			lo[c], hi[c] = hi[c], lo[c]
		}
	}
	return lo, hi
}

// --- BC1 ---

func to565(c [4]int) uint16 {
	r := (c[0]*31 + 127) / 255
	g := (c[1]*63 + 127) / 255
	b := (c[2]*31 + 127) / 255
	return uint16(r<<11 | g<<5 | b)
}

func from565(v uint16) [3]int {
	r, g, b := int(v>>11&31), int(v>>5&63), int(v&31)
	return [3]int{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2}
}

func bc1Palette(c0, c1 uint16) (p [4][3]int, opaque bool) {
	a, b := from565(c0), from565(c1)
	p[0], p[1] = a, b
	if c0 > c1 {
		for i := range 3 {
			p[2][i] = (2*a[i] + b[i]) / 3
			p[3][i] = (a[i] + 2*b[i]) / 3
		}
		return p, true
	}
	for i := range 3 {
		p[2][i] = (a[i] + b[i]) / 2
	}
	return p, false
}

func encodeBC1(dst []byte, px *[64]byte) {
	var best [8]byte
	bestErr := -1
	for _, inset := range [2]bool{false, true} {
		var cand [8]byte
		if e := encodeBC1With(cand[:], px, inset); bestErr < 0 || e < bestErr {
			best, bestErr = cand, e
		}
	}
	copy(dst, best[:])
}

// encodeBC1With encodes one block and returns its squared error.
func encodeBC1With(dst []byte, px *[64]byte, inset bool) int {
	lo, hi := orient(px, 3, inset)
	c0, c1 := to565(hi), to565(lo)
	if c0 < c1 {
		c0, c1 = c1, c0
	}
	binary.LittleEndian.PutUint16(dst, c0)
	binary.LittleEndian.PutUint16(dst[2:], c1)
	p, _ := bc1Palette(c0, c1)
	var idx uint32
	total := 0
	for i := range 16 {
		best, bestD := 0, 1<<30
		n := 4
		if c0 == c1 {
			n = 1
		}
		for k := range n {
			d := sq(int(px[i*4])-p[k][0]) + sq(int(px[i*4+1])-p[k][1]) + sq(int(px[i*4+2])-p[k][2])
			if d < bestD {
				best, bestD = k, d
			}
		}
		idx |= uint32(best) << (2 * i)
		total += bestD
	}
	binary.LittleEndian.PutUint32(dst[4:], idx)
	return total
}

func decodeBC1(px *[64]byte, b []byte) {
	c0, c1 := binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:])
	p, opaque := bc1Palette(c0, c1)
	idx := binary.LittleEndian.Uint32(b[4:])
	for i := range 16 {
		k := idx >> (2 * i) & 3
		px[i*4], px[i*4+1], px[i*4+2], px[i*4+3] = byte(p[k][0]), byte(p[k][1]), byte(p[k][2]), 255
		if !opaque && k == 3 {
			px[i*4], px[i*4+1], px[i*4+2], px[i*4+3] = 0, 0, 0, 0
		}
	}
}

// --- BC4 and BC5 ---

func bc4Palette(r0, r1 int) (p [8]int) {
	p[0], p[1] = r0, r1
	if r0 > r1 {
		for i := 1; i <= 6; i++ {
			p[i+1] = ((7-i)*r0 + i*r1 + 3) / 7
		}
		return p
	}
	for i := 1; i <= 4; i++ {
		p[i+1] = ((5-i)*r0 + i*r1 + 2) / 5
	}
	p[6], p[7] = 0, 255
	return p
}

// encodeBC4 encodes channel c of the block in the eight-value mode.
func encodeBC4(dst []byte, px *[64]byte, c int) {
	lo, hi := 255, 0
	for i := range 16 {
		v := int(px[i*4+c])
		lo, hi = min(lo, v), max(hi, v)
	}
	dst[0], dst[1] = byte(hi), byte(lo)
	var idx uint64
	if hi > lo {
		p := bc4Palette(hi, lo)
		for i := range 16 {
			v := int(px[i*4+c])
			best, bestD := 0, 1<<30
			for k := range 8 {
				if d := sq(v - p[k]); d < bestD {
					best, bestD = k, d
				}
			}
			idx |= uint64(best) << (3 * i)
		}
	}
	for i := range 6 {
		dst[2+i] = byte(idx >> (8 * i))
	}
}

func decodeBC4(px *[64]byte, b []byte, c int) {
	p := bc4Palette(int(b[0]), int(b[1]))
	var idx uint64
	for i := range 6 {
		idx |= uint64(b[2+i]) << (8 * i)
	}
	for i := range 16 {
		px[i*4+c] = byte(p[idx>>(3*i)&7])
	}
}

// --- BC7 mode 6 ---

// bc7Weights4 are the interpolation weights of 4-bit BC7 indices, out of 64.
const bc7Weights4 = "\x00\x04\x09\x0d\x11\x15\x1a\x1e\x22\x26\x2b\x2f\x33\x37\x3c\x40"

type bits128 struct{ lo, hi uint64 }

func (b *bits128) put(pos, n int, v uint64) {
	v &= 1<<n - 1
	if pos >= 64 {
		b.hi |= v << (pos - 64)
		return
	}
	b.lo |= v << pos
	if pos+n > 64 {
		b.hi |= v >> (64 - pos)
	}
}

func (b *bits128) get(pos, n int) uint64 {
	var v uint64
	if pos >= 64 {
		v = b.hi >> (pos - 64)
	} else {
		v = b.lo >> pos
		if pos+n > 64 {
			v |= b.hi << (64 - pos)
		}
	}
	return v & (1<<n - 1)
}

// quantize7 picks the 7-bit values and shared p-bit for one endpoint that
// best reproduce its 8-bit channels; the endpoint expands to (v<<1)|p.
func quantize7(e [4]int) (q [4]int, p int) {
	bestErr := 1 << 30
	for pb := range 2 {
		var c [4]int
		err := 0
		for i := range 4 {
			v := (e[i] - pb + 1) >> 1
			v = min(max(v, 0), 127)
			c[i] = v
			err += sq(e[i] - (v<<1 | pb))
		}
		if err < bestErr {
			bestErr, q, p = err, c, pb
		}
	}
	return q, p
}

func bc7Palette(e0, e1 [4]int) (pal [16][4]int) {
	for k := range 16 {
		w := int(bc7Weights4[k])
		for c := range 4 {
			pal[k][c] = ((64-w)*e0[c] + w*e1[c] + 32) >> 6
		}
	}
	return pal
}

func encodeBC7Mode6(dst []byte, px *[64]byte) {
	var best [16]byte
	bestErr := -1
	for _, inset := range [2]bool{false, true} {
		var cand [16]byte
		if e := encodeBC7With(cand[:], px, inset); bestErr < 0 || e < bestErr {
			best, bestErr = cand, e
		}
	}
	copy(dst, best[:])
}

// encodeBC7With encodes one mode 6 block and returns its squared error.
func encodeBC7With(dst []byte, px *[64]byte, inset bool) int {
	lo, hi := orient(px, 4, inset)
	q0, p0 := quantize7(lo)
	q1, p1 := quantize7(hi)
	var e0, e1 [4]int
	for c := range 4 {
		e0[c], e1[c] = q0[c]<<1|p0, q1[c]<<1|p1
	}
	pal := bc7Palette(e0, e1)
	var idx [16]int
	total := 0
	for i := range 16 {
		bestD := 1 << 30
		for k := range 16 {
			d := 0
			for c := range 4 {
				d += sq(int(px[i*4+c]) - pal[k][c])
			}
			if d < bestD {
				idx[i], bestD = k, d
			}
		}
		total += bestD
	}
	// The anchor texel's index has an implicit top bit of 0.
	if idx[0] >= 8 {
		q0, q1, p0, p1 = q1, q0, p1, p0
		for i := range idx {
			idx[i] = 15 - idx[i]
		}
	}
	var b bits128
	b.put(0, 7, 1<<6)
	pos := 7
	for c := range 4 {
		b.put(pos, 7, uint64(q0[c]))
		b.put(pos+7, 7, uint64(q1[c]))
		pos += 14
	}
	b.put(pos, 1, uint64(p0))
	b.put(pos+1, 1, uint64(p1))
	pos += 2
	b.put(pos, 3, uint64(idx[0]))
	pos += 3
	for i := 1; i < 16; i++ {
		b.put(pos, 4, uint64(idx[i]))
		pos += 4
	}
	binary.LittleEndian.PutUint64(dst, b.lo)
	binary.LittleEndian.PutUint64(dst[8:], b.hi)
	return total
}

func decodeBC7(px *[64]byte, blk []byte) error {
	b := bits128{binary.LittleEndian.Uint64(blk), binary.LittleEndian.Uint64(blk[8:])}
	if b.get(0, 7) != 1<<6 {
		return fmt.Errorf("BC7 mode other than 6 (first byte %#02x)", blk[0])
	}
	var q0, q1 [4]int
	pos := 7
	for c := range 4 {
		q0[c] = int(b.get(pos, 7))
		q1[c] = int(b.get(pos+7, 7))
		pos += 14
	}
	p0, p1 := int(b.get(pos, 1)), int(b.get(pos+1, 1))
	pos += 2
	var e0, e1 [4]int
	for c := range 4 {
		e0[c], e1[c] = q0[c]<<1|p0, q1[c]<<1|p1
	}
	pal := bc7Palette(e0, e1)
	for i := range 16 {
		n := 4
		if i == 0 {
			n = 3
		}
		k := int(b.get(pos, n))
		pos += n
		for c := range 4 {
			px[i*4+c] = byte(pal[k][c])
		}
	}
	return nil
}

package texcodec

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

// ASTC, LDR profile, as the Khronos Data Format Specification (section
// "ASTC compressed texture image formats") defines it. A block is 128
// bits, little-endian; weights are stored from the top bit down.

// The quantization levels of integer sequence encoding (ISE), in the
// order block modes and endpoint quantization index them.
var iseLevels = [21]int{2, 3, 4, 5, 6, 8, 10, 12, 16, 20, 24, 32, 40, 48, 64, 80, 96, 128, 160, 192, 256}

// iseShape returns the plain bits, and whether a trit or a quint goes
// with them, of quantization level q.
func iseShape(q int) (b int, trit, quint bool) {
	n := iseLevels[q]
	switch {
	case n%3 == 0:
		return bits.Len(uint(n/3)) - 1, true, false
	case n%5 == 0:
		return bits.Len(uint(n/5)) - 1, false, true
	}
	return bits.Len(uint(n)) - 1, false, false
}

// iseBits returns the length of a sequence of n values at level q.
func iseBits(n, q int) int {
	b, t, qu := iseShape(q)
	switch {
	case t:
		return n*b + (8*n+4)/5
	case qu:
		return n*b + (7*n+2)/3
	}
	return n * b
}

// tritDecode and quintDecode unpack the 8-bit and 7-bit blocks of 5 trits
// and 3 quints; tritEncode and quintEncode invert them.
var tritDecode, quintDecode, tritEncode, quintEncode = buildISETables()

func buildISETables() (tritDecode [256][5]uint8, quintDecode [128][3]uint8, tritEncode [243]uint8, quintEncode [125]uint8) {
	bit := func(v, i int) int { return v >> i & 1 }
	for t := 255; t >= 0; t-- {
		var c, t3, t4 int
		switch {
		case t>>2&7 == 7:
			c, t4, t3 = (t>>5&7)<<2|t&3, 2, 2
		case t>>5&3 == 3:
			c, t4, t3 = t&31, 2, bit(t, 7)
		default:
			c, t4, t3 = t&31, bit(t, 7), t>>5&3
		}
		var t0, t1, t2 int
		switch {
		case c&3 == 3:
			t2, t1, t0 = 2, bit(c, 4), bit(c, 3)<<1|(bit(c, 2)&^bit(c, 3))
		case c>>2&3 == 3:
			t2, t1, t0 = 2, 2, c&3
		default:
			t2, t1, t0 = bit(c, 4), c>>2&3, bit(c, 1)<<1|(bit(c, 0)&^bit(c, 1))
		}
		tritDecode[t] = [5]uint8{uint8(t0), uint8(t1), uint8(t2), uint8(t3), uint8(t4)}
		tritEncode[t0+3*t1+9*t2+27*t3+81*t4] = uint8(t)
	}
	for q := 127; q >= 0; q-- {
		var q0, q1, q2 int
		if q>>1&3 == 3 && q>>5&3 == 0 {
			q2 = bit(q, 0)<<2 | (bit(q, 4)&^bit(q, 0))<<1 | bit(q, 3)&^bit(q, 0)
			q1, q0 = 4, 4
		} else {
			var c int
			if q>>1&3 == 3 {
				q2 = 4
				c = (q>>3&3)<<3 | (^q>>5&3)<<1 | q&1
			} else {
				q2 = q >> 5 & 3
				c = q & 31
			}
			if c&7 == 5 {
				q1, q0 = 4, c>>3&3
			} else {
				q1, q0 = c>>3&3, c&7
			}
		}
		quintDecode[q] = [3]uint8{uint8(q0), uint8(q1), uint8(q2)}
		quintEncode[q0+5*q1+25*q2] = uint8(q)
	}
	return
}

// bits128 is an ASTC block as two little-endian words.
type bits128 [2]uint64

func (b *bits128) get(pos, n int) int {
	if n == 0 {
		return 0
	}
	var v uint64
	if pos >= 64 {
		v = b[1] >> (pos - 64)
	} else {
		v = b[0] >> pos
		if pos+n > 64 {
			v |= b[1] << (64 - pos)
		}
	}
	return int(v & (1<<n - 1))
}

func (b *bits128) put(pos, n, v int) {
	if n == 0 {
		return
	}
	u := uint64(v) & (1<<n - 1)
	if pos >= 64 {
		b[1] |= u << (pos - 64)
		return
	}
	b[0] |= u << pos
	if pos+n > 64 {
		b[1] |= u >> (64 - pos)
	}
}

func (b *bits128) reversed() bits128 {
	return bits128{bits.Reverse64(b[1]), bits.Reverse64(b[0])}
}

// iseRead decodes n values of level q starting at bit pos; bits past
// pos+iseBits(n, q) read as 0.
func iseRead(blk *bits128, pos, n, q int, out []int) {
	b, trit, quint := iseShape(q)
	end := pos + iseBits(n, q)
	read := func(k int) int {
		if k <= 0 {
			return 0
		}
		k = min(k, end-pos)
		if k <= 0 {
			return 0
		}
		v := blk.get(pos, k)
		pos += k
		return v
	}
	switch {
	case trit:
		for g := 0; g < n; g += 5 {
			var m [5]int
			var t int
			for i, tb := range [5][2]int{{0, 2}, {2, 2}, {4, 1}, {5, 2}, {7, 1}} {
				m[i] = read(b)
				t |= read(tb[1]) << tb[0]
			}
			for i := range min(5, n-g) {
				out[g+i] = int(tritDecode[t][i])<<b | m[i]
			}
		}
	case quint:
		for g := 0; g < n; g += 3 {
			var m [3]int
			var t int
			for i, tb := range [3][2]int{{0, 3}, {3, 2}, {5, 2}} {
				m[i] = read(b)
				t |= read(tb[1]) << tb[0]
			}
			for i := range min(3, n-g) {
				out[g+i] = int(quintDecode[t][i])<<b | m[i]
			}
		}
	default:
		for i := range n {
			out[i] = read(b)
		}
	}
}

// iseWrite encodes n values of level q at bit pos.
func iseWrite(blk *bits128, pos, n, q int, vals []int) {
	b, trit, quint := iseShape(q)
	end := pos + iseBits(n, q)
	write := func(k, v int) {
		k = min(k, end-pos)
		if k > 0 {
			blk.put(pos, k, v)
			pos += k
		}
	}
	at := func(i int) int {
		if i < n {
			return vals[i]
		}
		return 0
	}
	switch {
	case trit:
		for g := 0; g < n; g += 5 {
			idx := 0
			for i := 4; i >= 0; i-- {
				idx = idx*3 + at(g+i)>>b
			}
			t := int(tritEncode[idx])
			for i, tb := range [5][2]int{{0, 2}, {2, 2}, {4, 1}, {5, 2}, {7, 1}} {
				write(b, at(g+i)&(1<<b-1))
				write(tb[1], t>>tb[0])
			}
		}
	case quint:
		for g := 0; g < n; g += 3 {
			idx := at(g)>>b + 5*(at(g+1)>>b) + 25*(at(g+2)>>b)
			t := int(quintEncode[idx])
			for i, tb := range [3][2]int{{0, 3}, {3, 2}, {5, 2}} {
				write(b, at(g+i)&(1<<b-1))
				write(tb[1], t>>tb[0])
			}
		}
	default:
		for i := range n {
			write(b, vals[i])
		}
	}
}

// colorUnquant[q] maps an ISE value of level q (q >= 4, six levels or
// more) to 0..255; weightUnquant[q] maps one of level q <= 11 to 0..64.
var colorUnquant, weightUnquant = buildUnquantTables()

// unquantPattern expands the bits of m (a = bit 0, b = bit 1, ...) into
// the pattern, most significant bit first.
func unquantPattern(pattern string, m int) int {
	v := 0
	for _, ch := range pattern {
		v <<= 1
		if ch != '0' {
			v |= m >> (ch - 'a') & 1
		}
	}
	return v
}

func buildUnquantTables() (colorUnquant [21][]int, weightUnquant [12][]int) {
	colorTrit := map[int]struct {
		p string
		c int
	}{1: {"", 204}, 2: {"b000b0bb0", 93}, 3: {"cb000cbcb", 44}, 4: {"dcb000dcb", 22}, 5: {"edcb000ed", 11}, 6: {"fedcb000f", 5}}
	colorQuint := map[int]struct {
		p string
		c int
	}{1: {"", 113}, 2: {"b0000bb00", 54}, 3: {"cb0000cbc", 26}, 4: {"dcb0000dc", 13}, 5: {"edcb0000e", 6}}
	weightTrit := map[int]struct {
		p string
		c int
	}{1: {"", 50}, 2: {"b000b0b", 23}, 3: {"cb000cb", 11}}
	weightQuint := map[int]struct {
		p string
		c int
	}{1: {"", 28}, 2: {"b0000b0", 13}}
	replicate := func(v, b, to int) int {
		out := 0
		for got := 0; got < to; got += b {
			out = out<<b | v
		}
		return out >> ((to+b-1)/b*b - to)
	}
	for q := range iseLevels {
		b, trit, quint := iseShape(q)
		n := iseLevels[q]
		col, wt := make([]int, n), make([]int, n)
		for v := range n {
			d, m := v>>b, v&(1<<b-1)
			a := m & 1
			switch {
			case !trit && !quint:
				col[v] = replicate(v, b, 8)
				wt[v] = replicate(v, b, 6)
			case b == 0:
				wt[v] = d * 64 / (n - 1) // QUANT_3 and QUANT_5: 0, 32, 64 and 0, 16 ... 64
			default:
				var cp, wp struct {
					p string
					c int
				}
				if trit {
					cp, wp = colorTrit[b], weightTrit[b]
				} else {
					cp, wp = colorQuint[b], weightQuint[b]
				}
				t := d*cp.c + unquantPattern(cp.p, m)
				A := a * 0x1FF
				t ^= A
				col[v] = A&0x80 | t>>2
				if wp.c != 0 {
					t = d*wp.c + unquantPattern(wp.p, m)
					A = a * 0x7F
					t ^= A
					wt[v] = A&0x20 | t>>2
				}
			}
			if wt[v] > 32 && (b > 0 || !trit && !quint) {
				wt[v]++
			}
		}
		if q >= 4 {
			colorUnquant[q] = col
		}
		if q <= 11 {
			weightUnquant[q] = wt
		}
	}
	return
}

// blockMode is a decoded block mode: the weight grid, its level, and
// whether the block has two weight planes.
type blockMode struct {
	gw, gh int
	q      int
	dual   bool
}

// decodeBlockMode decodes the 11-bit block mode of a 2D block; ok is
// false for a reserved or invalid one.
func decodeBlockMode(m int) (bm blockMode, ok bool) {
	r := m >> 4 & 1
	h := m >> 9 & 1
	d := m >> 10 & 1
	a := m >> 5 & 3
	if m&3 != 0 {
		r |= (m & 3) << 1
		b := m >> 7 & 3
		switch m >> 2 & 3 {
		case 0:
			bm.gw, bm.gh = b+4, a+2
		case 1:
			bm.gw, bm.gh = b+8, a+2
		case 2:
			bm.gw, bm.gh = a+2, b+8
		case 3:
			b &= 1
			if m&0x100 != 0 {
				bm.gw, bm.gh = b+2, a+2
			} else {
				bm.gw, bm.gh = a+2, b+6
			}
		}
	} else {
		r |= (m >> 2 & 3) << 1
		if m>>2&3 == 0 {
			return bm, false
		}
		b := m >> 9 & 3
		switch m >> 7 & 3 {
		case 0:
			bm.gw, bm.gh = 12, a+2
		case 1:
			bm.gw, bm.gh = a+2, 12
		case 2:
			bm.gw, bm.gh = a+6, b+6
			d, h = 0, 0
		case 3:
			switch m >> 5 & 3 {
			case 0:
				bm.gw, bm.gh = 6, 10
			case 1:
				bm.gw, bm.gh = 10, 6
			default:
				return bm, false
			}
		}
	}
	bm.q = r - 2 + 6*h
	bm.dual = d != 0
	n := bm.gw * bm.gh * (d + 1)
	wb := iseBits(n, bm.q)
	return bm, n <= 64 && wb >= 24 && wb <= 96
}

var errHDR = errors.New("HDR endpoint mode")

// decodeASTC decodes one block of bw by bh texels into px, row-major.
func decodeASTC(src []byte, bw, bh int, srgb bool, px [][4]byte) error {
	blk := bits128{binary.LittleEndian.Uint64(src), binary.LittleEndian.Uint64(src[8:])}
	mode := blk.get(0, 11)
	if mode&0x1FF == 0x1FC {
		if mode&0x200 != 0 {
			return errHDR
		}
		c := [4]byte{byte(blk.get(72, 8)), byte(blk.get(88, 8)), byte(blk.get(104, 8)), byte(blk.get(120, 8))}
		for i := range bw * bh {
			px[i] = c
		}
		return nil
	}
	bm, ok := decodeBlockMode(mode)
	if !ok {
		return errors.New("reserved block mode")
	}
	if bm.gw > bw || bm.gh > bh {
		return errors.New("weight grid larger than the block")
	}
	parts := blk.get(11, 2) + 1
	if bm.dual && parts == 4 {
		return errors.New("dual plane with four partitions")
	}
	planes := 1
	if bm.dual {
		planes = 2
	}
	nw := bm.gw * bm.gh * planes
	below := 128 - iseBits(nw, bm.q)
	var cems [4]int
	config := 17
	seed := 0
	if parts == 1 {
		cems[0] = blk.get(13, 4)
	} else {
		config = 29
		seed = blk.get(13, 10)
		field := blk.get(23, 6)
		if field&3 == 0 {
			for i := range parts {
				cems[i] = field >> 2
			}
		} else {
			extra := 3*parts - 4
			below -= extra
			all := field>>2 | blk.get(below, extra)<<4
			base := field&3 - 1
			for i := range parts {
				cems[i] = (base+all>>i&1)<<2 | all>>(parts+2*i)&3
			}
		}
	}
	ccs := -1
	if bm.dual {
		below -= 2
		ccs = blk.get(below, 2)
	}
	nv := 0
	for i := range parts {
		nv += 2 * (cems[i]>>2 + 1)
	}
	if nv > 18 {
		return errors.New("more than 18 endpoint values")
	}
	cq := -1
	for q := len(iseLevels) - 1; q >= 4; q-- {
		if iseBits(nv, q) <= below-config {
			cq = q
			break
		}
	}
	if cq < 0 {
		return errors.New("no room for the endpoints")
	}
	var vals [18]int
	iseRead(&blk, config, nv, cq, vals[:nv])
	var ends [4][2][4]int
	for i, at := 0, 0; i < parts; i++ {
		n := 2 * (cems[i]>>2 + 1)
		v := vals[at : at+n]
		for k := range v {
			v[k] = colorUnquant[cq][v[k]]
		}
		if err := endpoints(cems[i], v, &ends[i]); err != nil {
			return err
		}
		at += n
	}
	var raw [64]int
	rev := blk.reversed()
	iseRead(&rev, 0, nw, bm.q, raw[:nw])
	for i := range nw {
		raw[i] = weightUnquant[bm.q][raw[i]]
	}
	small := bw*bh < 31
	for y := range bh {
		for x := range bw {
			w0, w1 := infill(raw[:nw], bw, bh, bm.gw, bm.gh, planes, x, y)
			p := 0
			if parts > 1 {
				p = partitionOf(seed, x, y, parts, small)
			}
			var c [4]byte
			for k := range 4 {
				w := w0
				if k == ccs {
					w = w1
				}
				c[k] = byte(interpolate(ends[p][0][k], ends[p][1][k], w, srgb))
			}
			px[y*bw+x] = c
		}
	}
	return nil
}

// interpolate blends two 8-bit endpoints by weight w (0..64) in 16 bits,
// as the LDR profile decodes to UNORM8.
func interpolate(e0, e1, w int, srgb bool) int {
	var c0, c1 int
	if srgb {
		c0, c1 = e0<<8|0x80, e1<<8|0x80
	} else {
		c0, c1 = e0<<8|e0, e1<<8|e1
	}
	return (c0*(64-w) + c1*w + 32) >> 6 >> 8
}

// infill returns the weights of texel (x, y) of each plane, bilinearly
// interpolated from the gw by gh grid.
func infill(raw []int, bw, bh, gw, gh, planes, x, y int) (w0, w1 int) {
	ds := (1024 + bw/2) / (bw - 1)
	dt := (1024 + bh/2) / (bh - 1)
	gs := (ds*x*(gw-1) + 32) >> 6
	gt := (dt*y*(gh-1) + 32) >> 6
	js, fs := gs>>4, gs&15
	jt, ft := gt>>4, gt&15
	w11 := (fs*ft + 8) >> 4
	w10 := ft - w11
	w01 := fs - w11
	w00 := 16 - fs - ft + w11
	v0 := js + jt*gw
	at := func(i, p int) int {
		if i < gw*gh {
			return raw[i*planes+p]
		}
		return 0
	}
	plane := func(p int) int {
		return (at(v0, p)*w00 + at(v0+1, p)*w01 + at(v0+gw, p)*w10 + at(v0+gw+1, p)*w11 + 8) >> 4
	}
	w0 = plane(0)
	if planes == 2 {
		w1 = plane(1)
	}
	return w0, w1
}

// endpoints decodes the endpoint pair of an LDR mode from its unquantized
// values.
func endpoints(cem int, v []int, e *[2][4]int) error {
	transfer := func(a, b *int) {
		*b = *b>>1 | *a&0x80
		*a = *a >> 1 & 0x3F
		if *a&0x20 != 0 {
			*a -= 0x40
		}
	}
	contract := func(r, g, b, a int) [4]int { return [4]int{(r + b) >> 1, (g + b) >> 1, b, a} }
	clampAll := func(c [4]int) [4]int {
		for k := range c {
			c[k] = clamp8(c[k])
		}
		return c
	}
	switch cem {
	case 0:
		e[0], e[1] = [4]int{v[0], v[0], v[0], 255}, [4]int{v[1], v[1], v[1], 255}
	case 1:
		l0 := v[0]>>2 | v[1]&0xC0
		l1 := min(l0+v[1]&0x3F, 255)
		e[0], e[1] = [4]int{l0, l0, l0, 255}, [4]int{l1, l1, l1, 255}
	case 4:
		e[0], e[1] = [4]int{v[0], v[0], v[0], v[2]}, [4]int{v[1], v[1], v[1], v[3]}
	case 5:
		transfer(&v[1], &v[0])
		transfer(&v[3], &v[2])
		e[0] = [4]int{v[0], v[0], v[0], v[2]}
		e[1] = clampAll([4]int{v[0] + v[1], v[0] + v[1], v[0] + v[1], v[2] + v[3]})
	case 6:
		e[0] = [4]int{v[0] * v[3] >> 8, v[1] * v[3] >> 8, v[2] * v[3] >> 8, 255}
		e[1] = [4]int{v[0], v[1], v[2], 255}
	case 8, 12:
		a0, a1 := 255, 255
		if cem == 12 {
			a0, a1 = v[6], v[7]
		}
		if v[1]+v[3]+v[5] >= v[0]+v[2]+v[4] {
			e[0], e[1] = [4]int{v[0], v[2], v[4], a0}, [4]int{v[1], v[3], v[5], a1}
		} else {
			e[0], e[1] = contract(v[1], v[3], v[5], a1), contract(v[0], v[2], v[4], a0)
		}
	case 9, 13:
		transfer(&v[1], &v[0])
		transfer(&v[3], &v[2])
		transfer(&v[5], &v[4])
		a0, a1 := 255, 255
		if cem == 13 {
			transfer(&v[7], &v[6])
			a0, a1 = v[6], v[6]+v[7]
		}
		if v[1]+v[3]+v[5] >= 0 {
			e[0] = [4]int{v[0], v[2], v[4], a0}
			e[1] = [4]int{v[0] + v[1], v[2] + v[3], v[4] + v[5], a1}
		} else {
			e[0] = contract(v[0]+v[1], v[2]+v[3], v[4]+v[5], a1)
			e[1] = contract(v[0], v[2], v[4], a0)
		}
		e[0], e[1] = clampAll(e[0]), clampAll(e[1])
	case 10:
		e[0] = [4]int{v[0] * v[3] >> 8, v[1] * v[3] >> 8, v[2] * v[3] >> 8, v[4]}
		e[1] = [4]int{v[0], v[1], v[2], v[5]}
	default:
		return errHDR
	}
	return nil
}

// partitionOf returns the partition of texel (x, y) in a block of parts
// partitions with the given seed (the spec's selection function, 2D).
func partitionOf(seed, x, y, parts int, small bool) int {
	if small {
		x, y = x<<1, y<<1
	}
	seed += (parts - 1) * 1024
	rnum := hash52(uint32(seed))
	s := [12]uint32{
		rnum & 0xF, rnum >> 4 & 0xF, rnum >> 8 & 0xF, rnum >> 12 & 0xF,
		rnum >> 16 & 0xF, rnum >> 20 & 0xF, rnum >> 24 & 0xF, rnum >> 28 & 0xF,
		rnum >> 18 & 0xF, rnum >> 22 & 0xF, rnum >> 26 & 0xF, (rnum>>30 | rnum<<2) & 0xF,
	}
	for i := range s {
		s[i] *= s[i]
	}
	var sh1, sh2 uint32
	if seed&1 != 0 {
		sh1 = 5
		if seed&2 != 0 {
			sh1 = 4
		}
		sh2 = 5
		if parts == 3 {
			sh2 = 6
		}
	} else {
		sh1 = 5
		if parts == 3 {
			sh1 = 6
		}
		sh2 = 5
		if seed&2 != 0 {
			sh2 = 4
		}
	}
	sh3 := sh2
	if seed&0x10 != 0 {
		sh3 = sh1
	}
	for i := range 8 {
		if i&1 == 0 {
			s[i] >>= sh1
		} else {
			s[i] >>= sh2
		}
	}
	for i := 8; i < 12; i++ {
		s[i] >>= sh3
	}
	ux, uy := uint32(x), uint32(y)
	a := (s[0]*ux + s[1]*uy + rnum>>14) & 0x3F
	b := (s[2]*ux + s[3]*uy + rnum>>10) & 0x3F
	c := (s[4]*ux + s[5]*uy + rnum>>6) & 0x3F
	d := (s[6]*ux + s[7]*uy + rnum>>2) & 0x3F
	if parts < 4 {
		d = 0
	}
	if parts < 3 {
		c = 0
	}
	switch {
	case a >= b && a >= c && a >= d:
		return 0
	case b >= c && b >= d:
		return 1
	case c >= d:
		return 2
	}
	return 3
}

func hash52(p uint32) uint32 {
	p ^= p >> 15
	p *= 0xEEDE0891
	p ^= p >> 5
	p += p << 16
	p ^= p >> 7
	p ^= p >> 3
	p ^= p << 6
	p ^= p >> 17
	return p
}

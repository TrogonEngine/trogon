package texcodec

import (
	"encoding/binary"
	"math"
)

// noFit is an error that every real fit beats, with room to add to it.
const noFit = math.MaxInt / 2

// ETC2 and EAC, as the Khronos Data Format Specification (section
// "ETC2 compressed texture image formats") defines them. A block is
// big-endian; its texels are indexed column by column (i = 4x + y).

var etc1Modifiers = [8][2]int{{2, 8}, {5, 17}, {9, 29}, {13, 42}, {18, 60}, {24, 80}, {33, 106}, {47, 183}}

// etcDistances are the T and H mode distances.
var etcDistances = [8]int{3, 6, 11, 16, 23, 32, 41, 64}

var eacModifiers = [16][8]int{
	{-3, -6, -9, -15, 2, 5, 8, 14},
	{-3, -7, -10, -13, 2, 6, 9, 12},
	{-2, -5, -8, -13, 1, 4, 7, 12},
	{-2, -4, -6, -13, 1, 3, 5, 12},
	{-3, -6, -8, -12, 2, 5, 7, 11},
	{-3, -7, -9, -11, 2, 6, 8, 10},
	{-4, -7, -8, -11, 3, 6, 7, 10},
	{-3, -5, -8, -11, 2, 4, 7, 10},
	{-2, -6, -8, -10, 1, 5, 7, 9},
	{-2, -5, -8, -10, 1, 4, 7, 9},
	{-2, -4, -8, -10, 1, 3, 7, 9},
	{-2, -5, -7, -10, 1, 4, 6, 9},
	{-3, -4, -7, -10, 2, 3, 6, 9},
	{-1, -2, -3, -10, 0, 1, 2, 9},
	{-4, -6, -8, -9, 3, 5, 7, 8},
	{-3, -5, -7, -9, 2, 4, 6, 8},
}

func ext4(v uint32) int { return int(v<<4 | v) }
func ext5(v int) int    { return v<<3 | v>>2 }
func ext6(v uint32) int { return int(v<<2 | v>>4) }
func ext7(v uint32) int { return int(v<<1 | v>>6) }

// sign3 sign-extends a 3-bit two's complement value.
func sign3(v uint32) int { return int(v^4) - 4 }

// texel returns the row-major position of ETC texel i.
func texel(i int) int { return (i&3)*4 + i>>2 }

type rgb = [3]int

func addRGB(c rgb, d int) rgb { return rgb{clamp8(c[0] + d), clamp8(c[1] + d), clamp8(c[2] + d)} }

func dist(c rgb, p [4]byte) int {
	return sq(c[0]-int(p[0])) + sq(c[1]-int(p[1])) + sq(c[2]-int(p[2]))
}

// decodeETC2RGB decodes an 8-byte ETC2 RGB block; alpha is 255.
func decodeETC2RGB(b []byte, px [][4]byte) {
	hi, lo := binary.BigEndian.Uint32(b), binary.BigEndian.Uint32(b[4:])
	set := func(i int, c rgb) { px[texel(i)] = [4]byte{byte(c[0]), byte(c[1]), byte(c[2]), 255} }
	idx := func(i int) int { return int(lo>>(16+i)&1)<<1 | int(lo>>i&1) }
	var c1, c2 rgb
	if hi&2 != 0 {
		r, g, bl := int(hi>>27&31), int(hi>>19&31), int(hi>>11&31)
		dr, dg, db := sign3(hi>>24&7), sign3(hi>>16&7), sign3(hi>>8&7)
		switch {
		case r+dr < 0 || r+dr > 31: // T mode
			c1 = rgb{ext4(hi>>27&3<<2 | hi>>24&3), ext4(hi >> 20 & 15), ext4(hi >> 16 & 15)}
			c2 = rgb{ext4(hi >> 12 & 15), ext4(hi >> 8 & 15), ext4(hi >> 4 & 15)}
			d := etcDistances[hi>>2&3<<1|hi&1]
			paint := [4]rgb{c1, addRGB(c2, d), c2, addRGB(c2, -d)}
			for i := range 16 {
				set(i, paint[idx(i)])
			}
			return
		case g+dg < 0 || g+dg > 31: // H mode
			r1, g1, b1 := hi>>27&15, hi>>24&7<<1|hi>>20&1, hi>>19&1<<3|hi>>15&7
			r2, g2, b2 := hi>>11&15, hi>>7&15, hi>>3&15
			k := hi>>2&1<<2 | hi&1<<1
			if r1<<8|g1<<4|b1 >= r2<<8|g2<<4|b2 {
				k |= 1
			}
			d := etcDistances[k]
			c1, c2 = rgb{ext4(r1), ext4(g1), ext4(b1)}, rgb{ext4(r2), ext4(g2), ext4(b2)}
			paint := [4]rgb{addRGB(c1, d), addRGB(c1, -d), addRGB(c2, d), addRGB(c2, -d)}
			for i := range 16 {
				set(i, paint[idx(i)])
			}
			return
		case bl+db < 0 || bl+db > 31: // planar mode
			o := rgb{ext6(hi >> 25 & 63), ext7(hi>>24&1<<6 | hi>>17&63), ext6(hi>>16&1<<5 | hi>>11&3<<3 | hi>>7&7)}
			h := rgb{ext6(hi>>2&31<<1 | hi&1), ext7(lo >> 25 & 127), ext6(lo >> 19 & 63)}
			v := rgb{ext6(lo >> 13 & 63), ext7(lo >> 6 & 127), ext6(lo & 63)}
			for y := range 4 {
				for x := range 4 {
					var c rgb
					for k := range 3 {
						c[k] = clamp8((x*(h[k]-o[k]) + y*(v[k]-o[k]) + 4*o[k] + 2) >> 2)
					}
					px[y*4+x] = [4]byte{byte(c[0]), byte(c[1]), byte(c[2]), 255}
				}
			}
			return
		}
		c1 = rgb{ext5(r), ext5(g), ext5(bl)}
		c2 = rgb{ext5(r + dr), ext5(g + dg), ext5(bl + db)}
	} else {
		c1 = rgb{ext4(hi >> 28 & 15), ext4(hi >> 20 & 15), ext4(hi >> 12 & 15)}
		c2 = rgb{ext4(hi >> 24 & 15), ext4(hi >> 16 & 15), ext4(hi >> 8 & 15)}
	}
	t := [2][2]int{etc1Modifiers[hi>>5&7], etc1Modifiers[hi>>2&7]}
	base := [2]rgb{c1, c2}
	flip := hi&1 != 0
	for i := range 16 {
		x, y := i>>2, i&3
		s := x >> 1
		if flip {
			s = y >> 1
		}
		k := idx(i)
		m := t[s][k&1]
		if k&2 != 0 {
			m = -m
		}
		set(i, addRGB(base[s], m))
	}
}

// encodeETC2RGB encodes 16 texels (row-major) as the ETC2 RGB block that
// decodes closest among the candidates of each mode.
func encodeETC2RGB(dst []byte, px [][4]byte) {
	var best [8]byte
	bestErr := noFit
	try := func(b [8]byte, err int) {
		if err < bestErr {
			best, bestErr = b, err
		}
	}
	try(etc1Block(px))
	if bestErr > 0 {
		try(planarBlock(px))
	}
	if bestErr > 0 {
		try(thBlock(px))
	}
	copy(dst, best[:])
}

func putBlock(hi, lo uint32) (b [8]byte) {
	binary.BigEndian.PutUint32(b[:], hi)
	binary.BigEndian.PutUint32(b[4:], lo)
	return b
}

// subTexels lists the ETC texel indices (4x + y) of each sub-block.
var subTexels = func() (s [2][2][8]int) {
	for flip := range 2 {
		var n [2]int
		for i := range 16 {
			x, y := i>>2, i&3
			k := x >> 1
			if flip == 1 {
				k = y >> 1
			}
			s[flip][k][n[k]] = i
			n[k]++
		}
	}
	return s
}()

// subSums returns the channel sums of a sub-block's 8 texels.
func subSums(px [][4]byte, texels *[8]int) (s rgb) {
	for _, i := range texels {
		p := px[texel(i)]
		for k := range 3 {
			s[k] += int(p[k])
		}
	}
	return s
}

type subChoice struct {
	q     rgb // quantized base
	table int
	err   int
	idx   [8]int
}

// evalSub gives each texel of a sub-block its nearest modifier of table t
// around base colour c, and returns the error, the indices and the sum of
// the chosen modifiers. It stops early past limit.
func evalSub(px [][4]byte, texels *[8]int, c rgb, t, limit int) (err int, idx [8]int, msum int) {
	m := etc1Modifiers[t]
	mods := [4]int{m[0], m[1], -m[0], -m[1]}
	pal := [4]rgb{addRGB(c, mods[0]), addRGB(c, mods[1]), addRGB(c, mods[2]), addRGB(c, mods[3])}
	for j, i := range texels {
		p := px[texel(i)]
		bi, bd := 0, dist(pal[0], p)
		for k := 1; k < 4; k++ {
			if d := dist(pal[k], p); d < bd {
				bi, bd = k, d
			}
		}
		idx[j] = bi
		msum += mods[bi]
		err += bd
		if err >= limit {
			return err, idx, msum
		}
	}
	return err, idx, msum
}

func expandBase(q rgb, bits int) (e rgb) {
	for k := range 3 {
		if bits == 4 {
			e[k] = q[k]<<4 | q[k]
		} else {
			e[k] = ext5(q[k])
		}
	}
	return e
}

// quantizeSum quantizes the mean of 8 texels (given as their sum) to bits.
func quantizeSum(s, bits int) int {
	return min(max((s*(1<<bits-1)+127*8)/(255*8), 0), 1<<bits-1)
}

// fitSub searches each table for a sub-block's base colour (bits wide,
// kept within [lo, hi]): it starts from the quantized average and moves
// it by the mean modifier the texels chose, until it settles; then it
// tries the neighbours of the best along grey.
func fitSub(px [][4]byte, texels *[8]int, bits int, lo, hi rgb) subChoice {
	sum := subSums(px, texels)
	limit := func(q rgb) rgb {
		for k := range 3 {
			q[k] = min(max(q[k], lo[k]), hi[k])
		}
		return q
	}
	best := subChoice{err: noFit}
	try := func(q rgb, t int) int {
		err, idx, msum := evalSub(px, texels, expandBase(q, bits), t, best.err)
		if err < best.err {
			best = subChoice{q, t, err, idx}
		}
		return msum
	}
	for t := range etc1Modifiers {
		q := limit(rgb{quantizeSum(sum[0], bits), quantizeSum(sum[1], bits), quantizeSum(sum[2], bits)})
		for range 3 {
			msum := try(q, t)
			n := limit(rgb{quantizeSum(sum[0]-msum, bits), quantizeSum(sum[1]-msum, bits), quantizeSum(sum[2]-msum, bits)})
			if n == q {
				break
			}
			q = n
		}
	}
	q, t := best.q, best.table
	for _, d := range [2]int{-1, 1} {
		if n := limit(rgb{q[0] + d, q[1] + d, q[2] + d}); n != q {
			try(n, t)
		}
	}
	return best
}

func etcIndexBits(lo *uint32, i, k int) {
	*lo |= uint32(k>>1)<<(16+i) | uint32(k&1)<<i
}

// etc1Block fits the individual and differential modes with both flips.
func etc1Block(px [][4]byte) ([8]byte, int) {
	var best [8]byte
	bestErr := noFit
	full4, full5 := rgb{15, 15, 15}, rgb{31, 31, 31}
	for flip := range 2 {
		subs := &subTexels[flip]
		// Individual mode: two 4-bit colours.
		s := [2]subChoice{fitSub(px, &subs[0], 4, rgb{}, full4), fitSub(px, &subs[1], 4, rgb{}, full4)}
		if e := s[0].err + s[1].err; e < bestErr {
			hi := uint32(s[0].q[0]<<28|s[1].q[0]<<24|s[0].q[1]<<20|s[1].q[1]<<16|s[0].q[2]<<12|s[1].q[2]<<8|s[0].table<<5|s[1].table<<2) | uint32(flip)
			var lo uint32
			for k := range 2 {
				for j, i := range subs[k] {
					etcIndexBits(&lo, i, s[k].idx[j])
				}
			}
			best, bestErr = putBlock(hi, lo), e
		}
		// Differential mode: a 5-bit colour and a second within -4..3 of
		// it. Fit either sub-block freely and the other within reach.
		for first := range 2 {
			f := fitSub(px, &subs[first], 5, rgb{}, full5)
			var lo, hi rgb
			for k := range 3 {
				if first == 0 {
					lo[k], hi[k] = max(f.q[k]-4, 0), min(f.q[k]+3, 31)
				} else {
					lo[k], hi[k] = max(f.q[k]-3, 0), min(f.q[k]+4, 31)
				}
			}
			o := fitSub(px, &subs[1-first], 5, lo, hi)
			s := [2]subChoice{f, o}
			if first == 1 {
				s = [2]subChoice{o, f}
			}
			if e := s[0].err + s[1].err; e < bestErr {
				d := rgb{s[1].q[0] - s[0].q[0], s[1].q[1] - s[0].q[1], s[1].q[2] - s[0].q[2]}
				hi := uint32(s[0].q[0]<<27|(d[0]&7)<<24|s[0].q[1]<<19|(d[1]&7)<<16|s[0].q[2]<<11|(d[2]&7)<<8|s[0].table<<5|s[1].table<<2) | 2 | uint32(flip)
				var lo uint32
				for k := range 2 {
					for j, i := range subs[k] {
						etcIndexBits(&lo, i, s[k].idx[j])
					}
				}
				best, bestErr = putBlock(hi, lo), e
			}
		}
	}
	return best, bestErr
}

// planarBlock fits the planar mode by least squares, per channel.
func planarBlock(px [][4]byte) ([8]byte, int) {
	var o, h, v [3]int
	for c := range 3 {
		var sum, sx, sy int
		for y := range 4 {
			for x := range 4 {
				p := int(px[y*4+x][c])
				sum += p
				sx += (2*x - 3) * p
				sy += (2*y - 3) * p
			}
		}
		// In 640ths: O = Σp/16 - 1.5(Sx+Sy)/40, H = O + 4Sx/40.
		o640 := 40*sum - 24*(sx+sy)
		top := 63
		if c == 1 {
			top = 127
		}
		q := func(v640 int) int { return min(max(divRound(v640*top, 640*255), 0), top) }
		o[c], h[c], v[c] = q(o640), q(o640+64*sx), q(o640+64*sy)
	}
	hi := uint32(o[0]<<25|o[1]>>6<<24|(o[1]&63)<<17|o[2]>>5<<16|(o[2]>>3&3)<<11|(o[2]&7)<<7|h[0]>>1<<2) | 2 | uint32(h[0]&1)
	lo := uint32(h[1]<<25 | h[2]<<19 | v[0]<<13 | v[1]<<6 | v[2])
	// R and G must not overflow; B must.
	if o[0]>>2+sign3(uint32(o[0]&3<<1|o[1]>>6)) < 0 {
		hi |= 1 << 31
	}
	if (o[1]&63)>>2+sign3(uint32((o[1]&3)<<1|o[2]>>5)) < 0 {
		hi |= 1 << 23
	}
	if o[2]>>3&3+o[2]&7>>1 >= 4 {
		hi |= 7 << 13
	} else {
		hi |= 1 << 10
	}
	b := putBlock(hi, lo)
	return b, blockError(b[:], px)
}

func divRound(a, b int) int {
	if a >= 0 {
		return (a + b/2) / b
	}
	return -((-a + b/2) / b)
}

// blockError decodes an ETC2 RGB block and returns its squared error.
func blockError(b []byte, px [][4]byte) int {
	var d [16][4]byte
	decodeETC2RGB(b, d[:])
	e := 0
	for i := range 16 {
		e += dist(rgb{int(d[i][0]), int(d[i][1]), int(d[i][2])}, px[i])
	}
	return e
}

// thBlock fits the T and H modes to a two-cluster split of the block.
func thBlock(px [][4]byte) ([8]byte, int) {
	var cl [2]rgb
	if !twoClusters(px, &cl) {
		return [8]byte{}, noFit
	}
	var q [2]rgb
	for k := range 2 {
		q[k] = rgb{quantize(cl[k][0], 4), quantize(cl[k][1], 4), quantize(cl[k][2], 4)}
	}
	var best [8]byte
	bestErr := noFit
	ext := func(c rgb) rgb { return rgb{c[0]<<4 | c[0], c[1]<<4 | c[1], c[2]<<4 | c[2]} }
	// T mode: one cluster is a single colour, the other a centre ± d.
	for single := range 2 {
		c1, c2 := q[single], q[1-single]
		e1, e2 := ext(c1), ext(c2)
		for di, d := range etcDistances {
			paint := [4]rgb{e1, addRGB(e2, d), e2, addRGB(e2, -d)}
			err, lo := paintFit(px, &paint, bestErr)
			if err >= bestErr {
				continue
			}
			hi := uint32(c1[0]>>2<<27|(c1[0]&3)<<24|c1[1]<<20|c1[2]<<16|c2[0]<<12|c2[1]<<8|c2[2]<<4|di>>1<<2) | 2 | uint32(di&1)
			if c1[0]>>2+c1[0]&3 >= 4 {
				hi |= 7 << 29
			} else {
				hi |= 1 << 26
			}
			best, bestErr = putBlock(hi, lo), err
		}
	}
	// H mode: both clusters are a centre ± d. The order of the colours
	// carries the distance's low bit.
	for di := range etcDistances {
		c1, c2 := q[0], q[1]
		v1, v2 := c1[0]<<8|c1[1]<<4|c1[2], c2[0]<<8|c2[1]<<4|c2[2]
		if (v1 >= v2) != (di&1 == 1) {
			c1, c2, v1, v2 = c2, c1, v2, v1
		}
		if (v1 >= v2) != (di&1 == 1) {
			continue // equal colours cannot carry a 0 bit
		}
		d := etcDistances[di]
		e1, e2 := ext(c1), ext(c2)
		paint := [4]rgb{addRGB(e1, d), addRGB(e1, -d), addRGB(e2, d), addRGB(e2, -d)}
		err, lo := paintFit(px, &paint, bestErr)
		if err >= bestErr {
			continue
		}
		hi := uint32(c1[0]<<27|c1[1]>>1<<24|(c1[1]&1)<<20|c1[2]>>3<<19|(c1[2]&7)<<15|c2[0]<<11|c2[1]<<7|c2[2]<<3|di>>2<<2) | 2 | uint32(di>>1&1)
		if c1[0]+sign3(uint32(c1[1]>>1)) < 0 {
			hi |= 1 << 31
		}
		if (c1[1]&1)<<1|c1[2]>>3+(c1[2]&7)>>1 >= 4 {
			hi |= 7 << 21
		} else {
			hi |= 1 << 18
		}
		best, bestErr = putBlock(hi, lo), err
	}
	return best, bestErr
}

// paintFit gives each texel its nearest paint colour and returns the
// error and the index bits; it stops early past limit.
func paintFit(px [][4]byte, paint *[4]rgb, limit int) (int, uint32) {
	var lo uint32
	err := 0
	for i := range 16 {
		p := px[texel(i)]
		bi, bd := 0, dist(paint[0], p)
		for k := 1; k < 4; k++ {
			if d := dist(paint[k], p); d < bd {
				bi, bd = k, d
			}
		}
		err += bd
		if err >= limit {
			return err, 0
		}
		etcIndexBits(&lo, i, bi)
	}
	return err, lo
}

// twoClusters splits the texels in two along the axis of greatest spread
// and refines the split with two rounds of k-means. It reports false for
// a block of one colour.
func twoClusters(px [][4]byte, cl *[2]rgb) bool {
	lo, hi := rgb{255, 255, 255}, rgb{}
	for _, p := range px[:16] {
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], int(p[k])), max(hi[k], int(p[k]))
		}
	}
	if lo == hi {
		return false
	}
	// Seed with the texels at the extremes of the widest channel's axis,
	// weighted by every channel's range.
	axis := rgb{hi[0] - lo[0], hi[1] - lo[1], hi[2] - lo[2]}
	proj := func(p [4]byte) int { return axis[0]*int(p[0]) + axis[1]*int(p[1]) + axis[2]*int(p[2]) }
	minP, maxP := noFit, -1
	for _, p := range px[:16] {
		v := proj(p)
		if v < minP {
			minP, cl[0] = v, rgb{int(p[0]), int(p[1]), int(p[2])}
		}
		if v > maxP {
			maxP, cl[1] = v, rgb{int(p[0]), int(p[1]), int(p[2])}
		}
	}
	for range 3 {
		var sum [2]rgb
		var n [2]int
		for _, p := range px[:16] {
			k := 0
			if dist(cl[1], p) < dist(cl[0], p) {
				k = 1
			}
			n[k]++
			for c := range 3 {
				sum[k][c] += int(p[c])
			}
		}
		for k := range 2 {
			if n[k] > 0 {
				for c := range 3 {
					cl[k][c] = (sum[k][c] + n[k]/2) / n[k]
				}
			}
		}
	}
	return true
}

// decodeEACAlpha decodes an 8-bit EAC block into channel c.
func decodeEACAlpha(b []byte, px [][4]byte, c int) {
	v := binary.BigEndian.Uint64(b)
	base, mul, tab := int(v>>56), int(v>>52&15), &eacModifiers[v>>48&15]
	for i := range 16 {
		px[texel(i)][c] = byte(clamp8(base + tab[v>>(45-3*i)&7]*mul))
	}
}

// eac11 returns the 11-bit value of an EAC R11 index.
func eac11(base, mul, mod int) int {
	if mul == 0 {
		return min(max(base*8+4+mod, 0), 2047)
	}
	return min(max(base*8+4+mod*mul*8, 0), 2047)
}

// decodeEAC11 decodes an unsigned R11 block into channel c, rounded to 8
// bits.
func decodeEAC11(b []byte, px [][4]byte, c int) {
	v := binary.BigEndian.Uint64(b)
	base, mul, tab := int(v>>56), int(v>>52&15), &eacModifiers[v>>48&15]
	for i := range 16 {
		px[texel(i)][c] = byte((eac11(base, mul, tab[v>>(45-3*i)&7])*255 + 1023) / 2047)
	}
}

// eacFit searches the tables, multipliers and bases of an EAC block for
// the 16 targets (8- or 11-bit) and writes the best. value maps (base,
// multiplier, modifier) to the decoded value in the targets' range; step is
// how far one unit of base moves it.
func eacFit(dst []byte, target *[16]int, value func(base, mul, mod int) int, step int) {
	lo, hi := target[0], target[0]
	for _, t := range target {
		lo, hi = min(lo, t), max(hi, t)
	}
	bestErr := noFit
	var best uint64
	for ti := range eacModifiers {
		tab := &eacModifiers[ti]
		span := tab[7] - tab[3]
		m0 := divRound(hi-lo, span*step)
		for mul := max(m0-1, 0); mul <= min(m0+1, 15); mul++ {
			if mul == 0 && step == 1 {
				continue // 8-bit EAC has no fine multiplier
			}
			// The base that centres the table's range on the targets'.
			m := mul * step
			if mul == 0 {
				m = 1
			}
			mid := divRound((lo+hi)-(tab[3]+tab[7])*m, 2*step)
			for base := mid - 1; base <= mid+1; base++ {
				if base < 0 || base > 255 {
					continue
				}
				var dec [8]int
				for k := range 8 {
					dec[k] = value(base, mul, tab[k])
				}
				err := 0
				var idx uint64
				for i := range 16 {
					t := target[texel(i)]
					bk, bd := 0, sq(dec[0]-t)
					for k := 1; k < 8; k++ {
						if d := sq(dec[k] - t); d < bd {
							bk, bd = k, d
						}
					}
					err += bd
					idx |= uint64(bk) << (45 - 3*i)
				}
				if err < bestErr {
					bestErr, best = err, uint64(base)<<56|uint64(mul)<<52|uint64(ti)<<48|idx
				}
			}
		}
		if bestErr == 0 {
			break
		}
	}
	binary.BigEndian.PutUint64(dst, best)
}

func encodeEACAlpha(dst []byte, px [][4]byte, c int) {
	var t [16]int
	for i := range 16 {
		t[i] = int(px[i][c])
	}
	eacFit(dst, &t, func(base, mul, mod int) int { return clamp8(base + mod*mul) }, 1)
}

func encodeEAC11(dst []byte, px [][4]byte, c int) {
	var t [16]int
	for i := range 16 {
		t[i] = (int(px[i][c])*2047 + 127) / 255
	}
	eacFit(dst, &t, eac11, 8)
}

func quantize(v, bits int) int { return (v*(1<<bits-1) + 127) / 255 }

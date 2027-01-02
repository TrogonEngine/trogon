package texcodec

import (
	"encoding/binary"
	"sync"
)

// colorNearest[q][x] is the ISE value of level q (q >= 4) whose
// unquantized endpoint is nearest x; weightNearest[q][w] likewise for a
// weight 0..64.
// modeFor[gw][gh][q] is the block mode of a single-plane weight grid,
// or 0 for none.
var colorNearest, weightNearest, modeFor = buildEncoderTables()

func buildEncoderTables() (colorNearest [21][256]uint8, weightNearest [12][65]uint8, modeFor [13][13][12]uint16) {
	for q := 4; q < len(iseLevels); q++ {
		for x := range 256 {
			best, bd := 0, 1<<30
			for v, u := range colorUnquant[q] {
				if d := sq(u - x); d < bd {
					best, bd = v, d
				}
			}
			colorNearest[q][x] = uint8(best)
		}
	}
	for q := range weightUnquant {
		for x := range 65 {
			best, bd := 0, 1<<30
			for v, u := range weightUnquant[q] {
				if d := sq(u - x); d < bd {
					best, bd = v, d
				}
			}
			weightNearest[q][x] = uint8(best)
		}
	}
	for m := 2047; m > 0; m-- {
		if m&0x1FF == 0x1FC {
			continue
		}
		if bm, ok := decodeBlockMode(m); ok && !bm.dual {
			modeFor[bm.gw][bm.gh][bm.q] = uint16(m)
		}
	}
	return
}

// The endpoint modes the encoder writes, by number of channels.
var cemOf = [5]int{1: 0, 2: 4, 3: 8, 4: 12}

// astcConfig is one way to spend a block's bits: a weight grid at a
// weight level, which leaves room for endpoints at level cq.
type astcConfig struct {
	gw, gh, wq, mode int
	cq               [5]int // by channel count; -1 when the endpoints do not fit
	// For a grid smaller than the block: each texel's four grid points
	// and their infill weights (sixteenths), and each grid point's total.
	taps  [][4][2]int
	total []int
}

type astcEncoder struct {
	n       int
	srgb    bool
	configs []*astcConfig
}

var (
	astcEncodersMu sync.Mutex
	astcEncoders   = map[[2]int]*astcEncoder{}
)

// newASTCEncoder returns the (shared, read-only) encoder of n by n blocks.
func newASTCEncoder(n int, srgb bool) *astcEncoder {
	key := [2]int{n, 0}
	if srgb {
		key[1] = 1
	}
	astcEncodersMu.Lock()
	defer astcEncodersMu.Unlock()
	if e := astcEncoders[key]; e != nil {
		return e
	}
	e := &astcEncoder{n: n, srgb: srgb, configs: astcConfigs(n)}
	astcEncoders[key] = e
	return e
}

// astcConfigs lists the candidate configurations of n by n blocks: every
// weight level on the full grid, and the three finest levels on square
// and near-square grids down to half the block.
func astcConfigs(n int) []*astcConfig {
	var out []*astcConfig
	for g := n; g >= max(2, n/2); g-- {
		for _, dims := range [][2]int{{g, g}, {g, g - 1}, {g - 1, g}} {
			gw, gh := dims[0], dims[1]
			if gh < 2 || gw < 2 || (gw != gh && g != n) {
				continue
			}
			var grid []*astcConfig
			for wq := 11; wq >= 0; wq-- {
				m := int(modeFor[gw][gh][wq])
				if m == 0 {
					continue
				}
				c := &astcConfig{gw: gw, gh: gh, wq: wq, mode: m}
				room := 128 - 17 - iseBits(gw*gh, wq)
				fits := false
				for ch := 1; ch <= 4; ch++ {
					c.cq[ch] = -1
					nv := 2 * ch
					for q := len(iseLevels) - 1; q >= 4; q-- {
						if iseBits(nv, q) <= room {
							c.cq[ch], fits = q, true
							break
						}
					}
				}
				if fits {
					grid = append(grid, c)
				}
			}
			if gw != n || gh != n {
				grid = grid[:min(len(grid), 3)]
				for _, c := range grid {
					c.taps = make([][4][2]int, n*n)
					c.total = make([]int, gw*gh)
					for y := range n {
						for x := range n {
							t := gridTaps(n, gw, gh, x, y)
							c.taps[y*n+x] = t
							for _, p := range t {
								if p[1] > 0 {
									c.total[p[0]] += p[1]
								}
							}
						}
					}
				}
			}
			out = append(out, grid...)
		}
	}
	return out
}

// gridTaps returns the grid points and sixteenths infill blends for
// texel (x, y), as [infill] weighs them.
func gridTaps(n, gw, gh, x, y int) [4][2]int {
	ds := (1024 + n/2) / (n - 1)
	gs := (ds*x*(gw-1) + 32) >> 6
	gt := (ds*y*(gh-1) + 32) >> 6
	js, fs := gs>>4, gs&15
	jt, ft := gt>>4, gt&15
	w11 := (fs*ft + 8) >> 4
	v0 := js + jt*gw
	t := [4][2]int{{v0, 16 - fs - ft + w11}, {v0 + 1, fs - w11}, {v0 + gw, ft - w11}, {v0 + gw + 1, w11}}
	for i := range t {
		if t[i][0] >= gw*gh {
			t[i] = [2]int{0, 0}
		}
	}
	return t
}

// astcFit is a candidate encoding of a block.
type astcFit struct {
	err     int
	cfg     *astcConfig
	colors  [8]int // ISE values
	weights [64]int
	texelW  [64]int // decoded texel weights, 0..64
}

// encode writes one block of n by n texels.
func (e *astcEncoder) encode(dst []byte, px [][4]byte) {
	n := e.n * e.n
	first := px[0]
	uniform, opaque, gray := true, true, true
	for _, p := range px[:n] {
		uniform = uniform && p == first
		opaque = opaque && p[3] == 255
		gray = gray && p[0] == p[1] && p[1] == p[2]
	}
	if uniform {
		binary.LittleEndian.PutUint64(dst, 0xFFFFFFFFFFFFFDFC)
		var hi uint64
		for k := range 4 {
			hi |= uint64(first[k]) * 257 << (16 * k)
		}
		binary.LittleEndian.PutUint64(dst[8:], hi)
		return
	}
	// The channels the endpoints carry: luminance (in R) and alpha for a
	// grey block, RGB for an opaque one, else RGBA.
	var chans []int
	switch {
	case gray && opaque:
		chans = []int{0}
	case gray:
		chans = []int{0, 3}
	case opaque:
		chans = []int{0, 1, 2}
	default:
		chans = []int{0, 1, 2, 3}
	}
	e0, e1 := principalEnds(px[:n], chans)
	best := astcFit{err: noFit}
	for _, c := range e.configs {
		if c.cq[len(chans)] < 0 {
			continue
		}
		e.fit(px[:n], chans, c, e0, e1, &best)
	}
	// Refit the endpoints to the chosen weights by least squares, once.
	if r0, r1, ok := refit(px[:n], chans, best.texelW[:n]); ok {
		e.fit(px[:n], chans, best.cfg, r0, r1, &best)
	}
	var blk bits128
	c := best.cfg
	blk.put(0, 11, c.mode)
	blk.put(13, 4, cemOf[len(chans)])
	iseWrite(&blk, 17, 2*len(chans), c.cq[len(chans)], best.colors[:2*len(chans)])
	var wb bits128
	iseWrite(&wb, 0, c.gw*c.gh, c.wq, best.weights[:c.gw*c.gh])
	r := wb.reversed()
	blk[0] |= r[0]
	blk[1] |= r[1]
	binary.LittleEndian.PutUint64(dst, blk[0])
	binary.LittleEndian.PutUint64(dst[8:], blk[1])
}

// fit quantizes endpoints e0 and e1 (per channel 0..255) and the weights
// for config c, and replaces best if the result decodes closer.
func (e *astcEncoder) fit(px [][4]byte, chans []int, c *astcConfig, e0, e1 [4]int, best *astcFit) {
	nc := len(chans)
	cq := c.cq[nc]
	var f astcFit
	f.cfg = c
	// Values in the endpoint mode's order: (lo, hi) per channel.
	for i, ch := range chans {
		f.colors[2*i] = int(colorNearest[cq][e0[ch]])
		f.colors[2*i+1] = int(colorNearest[cq][e1[ch]])
	}
	var u [8]int
	unq := func() {
		for i := range 2 * nc {
			u[i] = colorUnquant[cq][f.colors[i]]
		}
	}
	unq()
	if nc >= 3 && u[1]+u[3]+u[5] < u[0]+u[2]+u[4] {
		// Keep the direct modes out of blue contraction: swap the ends.
		for i := 0; i < 2*nc; i += 2 {
			f.colors[i], f.colors[i+1] = f.colors[i+1], f.colors[i]
		}
		unq()
	}
	var ends [2][4]int
	_ = endpoints(cemOf[nc], u[:2*nc], &ends)
	// Ideal weights in 1/16ths of 0..64, projected on the decoded line.
	var axis [4]int
	l2 := 0
	for _, ch := range chans {
		axis[ch] = ends[1][ch] - ends[0][ch]
		l2 += axis[ch] * axis[ch]
	}
	n := len(px)
	var ideal [64]int
	for i, p := range px {
		if l2 == 0 {
			break
		}
		d := 0
		for _, ch := range chans {
			d += (int(p[ch]) - ends[0][ch]) * axis[ch]
		}
		ideal[i] = min(max(divRound(d*1024, l2), 0), 1024)
	}
	ng := c.gw * c.gh
	wu := weightUnquant[c.wq]
	if c.taps == nil {
		for i := range n {
			f.weights[i] = int(weightNearest[c.wq][(ideal[i]+8)>>4])
			f.texelW[i] = wu[f.weights[i]]
		}
	} else {
		var acc [64]int
		for i := range n {
			for _, t := range c.taps[i] {
				acc[t[0]] += t[1] * ideal[i]
			}
		}
		var gw [64]int
		for j := range ng {
			w := 0
			if c.total[j] > 0 {
				w = divRound(acc[j], c.total[j]*16)
			}
			f.weights[j] = int(weightNearest[c.wq][min(max(w, 0), 64)])
			gw[j] = wu[f.weights[j]]
		}
		for i := range n {
			s := 8
			for _, t := range c.taps[i] {
				s += gw[t[0]] * t[1]
			}
			f.texelW[i] = s >> 4
		}
	}
	for i, p := range px {
		w := f.texelW[i]
		for k := range 4 {
			f.err += sq(interpolate(ends[0][k], ends[1][k], w, e.srgb) - int(p[k]))
		}
		if f.err >= best.err {
			return
		}
	}
	*best = f
}

// principalEnds returns endpoints on the principal axis of the block's
// colours over chans, spanning the texels' projections. The texels must
// differ in one of chans. Integer arithmetic keeps it the same on every CPU.
func principalEnds(px [][4]byte, chans []int) (e0, e1 [4]int) {
	n := int64(len(px))
	var sum [4]int64
	for _, p := range px {
		for _, c := range chans {
			sum[c] += int64(p[c])
		}
	}
	// Covariance times n².
	var cov [4][4]int64
	for _, p := range px {
		var d [4]int64
		for _, c := range chans {
			d[c] = n*int64(p[c]) - sum[c]
		}
		for _, a := range chans {
			for _, b := range chans {
				cov[a][b] += d[a] * d[b]
			}
		}
	}
	// Squaring the matrix brings every row to the main axis, except for a
	// channel the axis does not touch, whose row fades. The channel with the
	// largest variance left is never such a one, which a fixed start vector
	// for a power iteration could not promise.
	normalize(&cov, chans)
	for range 3 {
		var next [4][4]int64
		for _, a := range chans {
			for _, b := range chans {
				for _, c := range chans {
					next[a][b] += cov[a][c] * cov[c][b] >> axisBits
				}
			}
		}
		cov = next
		normalize(&cov, chans)
	}
	best := chans[0]
	for _, c := range chans {
		if cov[c][c] > cov[best][best] {
			best = c
		}
	}
	var v [4]int64
	l2 := int64(0)
	for _, c := range chans {
		v[c] = cov[best][c] >> (axisBits - 12)
		l2 += v[c] * v[c]
	}
	tmin, tmax := int64(1)<<62, -int64(1)<<62
	for _, p := range px {
		t := int64(0)
		for _, c := range chans {
			t += (n*int64(p[c]) - sum[c]) * v[c]
		}
		tmin, tmax = min(tmin, t), max(tmax, t)
	}
	for _, c := range chans {
		den := n * l2
		e0[c] = clamp8(int(divRound64(sum[c]*l2+v[c]*tmin, den)))
		e1[c] = clamp8(int(divRound64(sum[c]*l2+v[c]*tmax, den)))
	}
	for c := range 4 {
		if !hasChan(chans, c) {
			e0[c], e1[c] = 255, 255
		}
	}
	return e0, e1
}

// axisBits is the precision of the matrices of [principalEnds].
const axisBits = 20

// normalize scales a covariance matrix so that its largest variance, which
// no other element exceeds, is 1<<axisBits.
func normalize(m *[4][4]int64, chans []int) {
	big := int64(0)
	for _, c := range chans {
		big = max(big, m[c][c])
	}
	for _, a := range chans {
		for _, b := range chans {
			m[a][b] = m[a][b] * (1 << axisBits) / big
		}
	}
}

func hasChan(chans []int, c int) bool {
	for _, x := range chans {
		if x == c {
			return true
		}
	}
	return false
}

func divRound64(a, b int64) int64 {
	if a >= 0 {
		return (a + b/2) / b
	}
	return -((-a + b/2) / b)
}

// refit solves, per channel, the least-squares endpoints for texel
// weights w (0..64).
func refit(px [][4]byte, chans []int, w []int) (e0, e1 [4]int, ok bool) {
	var a, b, c int64
	for _, x := range w {
		x := int64(x)
		a += (64 - x) * (64 - x)
		b += (64 - x) * x
		c += x * x
	}
	det := a*c - b*b
	if det == 0 {
		return e0, e1, false
	}
	for _, ch := range chans {
		var d0, d1 int64
		for i, p := range px {
			x := int64(w[i])
			d0 += (64 - x) * int64(p[ch])
			d1 += x * int64(p[ch])
		}
		// e = (64 times) the solution of [a b; b c] e = 64 d.
		e0[ch] = clamp8(int(divRound64(64*(c*d0-b*d1), det)))
		e1[ch] = clamp8(int(divRound64(64*(a*d1-b*d0), det)))
	}
	for k := range 4 {
		if !hasChan(chans, k) {
			e0[k], e1[k] = 255, 255
		}
	}
	return e0, e1, true
}

package bake

import (
	"context"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// A MaterialX graph becomes a graph of scalars. What only depends on images
// and constants is worked out per texel here and stored in the material's
// textures. The rest becomes the nodes of a [gfx.SurfaceGraph].

type mxOp uint8

const (
	mxConst mxOp = iota
	mxImage      // in: s, t
	mxU          // the UVs of MaterialX: V goes up
	mxV
	mxWorldX
	mxWorldY
	mxWorldZ
	mxFaceX
	mxFaceY
	mxFaceZ
	mxFacing
	mxRed
	mxGreen
	mxBlue
	mxNoise // the renderer's noise, from 0 to 1
	mxAdd
	mxSub
	mxMul
	mxDiv // zero for a division by zero
	mxMin
	mxMax
	mxPow // of a base over a millionth
	mxStep
	mxMix // from in 0 to in 1 by in 2
	mxAbs
	mxFract
	mxSin
	mxLn
	mxAtan2
	mxAcos
)

// mxPixel names the operations that a surface graph has too.
var mxPixel = map[mxOp]string{
	mxWorldX: "world_x", mxWorldY: "world_y", mxWorldZ: "world_z", mxFaceX: "surface_x", mxFaceY: "surface_y", mxFaceZ: "surface_z",
	mxFacing: "facing", mxRed: "vertex_r", mxGreen: "vertex_g", mxBlue: "vertex_b", mxNoise: "noise",
	mxAdd: "add", mxSub: "subtract", mxMul: "multiply", mxDiv: "divide", mxMin: "min", mxMax: "max", mxPow: "power", mxStep: "step", mxMix: "mix",
	mxAbs: "abs", mxFract: "fract", mxSin: "sin",
}

func (op mxOp) arity() int {
	switch {
	case op == mxImage || op == mxAtan2 || op >= mxNoise && op <= mxStep:
		return 2
	case op == mxMix:
		return 3
	case op >= mxAbs:
		return 1
	}
	return 0
}

// mxBitmap is a decoded image with one way of reading it.
type mxBitmap struct {
	name         string
	w, h         int
	pix          []byte
	table        [256]float64 // the linear value of a colour channel
	wrapU, wrapV string
	nearest      bool
}

// mxExpr is one scalar. Equal expressions are the same pointer.
type mxExpr struct {
	mxKey
	id     int
	pixel  bool // depends on something other than images and UVs
	images bool
	uv     bool
}

type mxKey struct {
	op    mxOp
	k     float64 // a constant, or the UV set
	in    [3]*mxExpr
	image *mxBitmap
	ch    int
}

type mxExprs struct{ all map[mxKey]*mxExpr }

func (x *mxExprs) intern(k mxKey) *mxExpr {
	if e := x.all[k]; e != nil {
		return e
	}
	if x.all == nil {
		x.all = map[mxKey]*mxExpr{}
	}
	e := &mxExpr{mxKey: k, id: len(x.all), pixel: k.op >= mxWorldX && k.op <= mxNoise, images: k.op == mxImage, uv: k.op == mxU || k.op == mxV}
	for _, a := range k.in {
		if a != nil {
			e.pixel, e.images, e.uv = e.pixel || a.pixel, e.images || a.images, e.uv || a.uv
		}
	}
	x.all[k] = e
	return e
}

func (x *mxExprs) num(v float64) *mxExpr {
	if !(math.Abs(v) <= math.MaxFloat32) {
		v = 0
	}
	return x.intern(mxKey{op: mxConst, k: v + 0}) // no negative zero
}

func (e *mxExpr) is(v float64) bool { return e.op == mxConst && e.k == v }

// op builds an operation, or its result if that is known.
func (x *mxExprs) op(op mxOp, in ...*mxExpr) *mxExpr {
	k := mxKey{op: op}
	constant := len(in) > 0
	var v [3]float64
	for i, a := range in {
		k.in[i], v[i] = a, a.k
		constant = constant && a.op == mxConst
	}
	if constant && op != mxNoise {
		return x.num(mxEval(op, v[0], v[1], v[2]))
	}
	switch {
	case op == mxAdd && in[0].is(0), op == mxMul && in[0].is(1), op == mxMul && in[1].is(0):
		return in[1]
	case (op == mxAdd || op == mxSub) && in[1].is(0), (op == mxMul || op == mxDiv || op == mxPow) && in[1].is(1), op == mxMul && in[0].is(0),
		op == mxMix && (in[2].is(0) || in[0] == in[1]):
		return in[0]
	case op == mxMix && in[2].is(1):
		return in[1]
	case op == mxSub && in[0] == in[1]:
		return x.num(0)
	}
	return x.intern(k)
}

func (x *mxExprs) add(a, b *mxExpr) *mxExpr { return x.op(mxAdd, a, b) }
func (x *mxExprs) sub(a, b *mxExpr) *mxExpr { return x.op(mxSub, a, b) }
func (x *mxExprs) mul(a, b *mxExpr) *mxExpr { return x.op(mxMul, a, b) }
func (x *mxExprs) div(a, b *mxExpr) *mxExpr { return x.op(mxDiv, a, b) }
func (x *mxExprs) min(a, b *mxExpr) *mxExpr { return x.op(mxMin, a, b) }
func (x *mxExprs) max(a, b *mxExpr) *mxExpr { return x.op(mxMax, a, b) }
func (x *mxExprs) mix(a, b, t *mxExpr) *mxExpr {
	return x.op(mxMix, a, b, t)
}
func (x *mxExprs) clamp(a, lo, hi *mxExpr) *mxExpr { return x.min(x.max(a, lo), hi) }
func (x *mxExprs) floor(a *mxExpr) *mxExpr         { return x.sub(a, x.op(mxFract, a)) }
func (x *mxExprs) sqrt(a *mxExpr) *mxExpr          { return x.op(mxPow, a, x.num(.5)) }
func (x *mxExprs) dot(a, b []*mxExpr) *mxExpr {
	sum := x.num(0)
	for i := range a {
		sum = x.add(sum, x.mul(a[i], b[i]))
	}
	return sum
}

// rebuild copies e, with every expression that change replaces.
func (x *mxExprs) rebuild(e *mxExpr, memo map[*mxExpr]*mxExpr, change func(*mxExpr) *mxExpr) *mxExpr {
	if e == nil {
		return nil
	}
	if out := memo[e]; out != nil {
		return out
	}
	out := change(e)
	if out == nil {
		k := e.mxKey
		n := e.op.arity()
		for i := range n {
			k.in[i] = x.rebuild(e.in[i], memo, change)
		}
		switch {
		case k == e.mxKey:
			out = e
		case e.op == mxImage:
			out = x.intern(k)
		default:
			out = x.op(e.op, k.in[:n]...)
		}
	}
	memo[e] = out
	return out
}

// walk visits e and all it depends on, each once, the inputs first.
func (e *mxExpr) walk(seen map[*mxExpr]bool, visit func(*mxExpr)) {
	if e == nil || seen[e] {
		return
	}
	seen[e] = true
	for _, a := range e.in {
		a.walk(seen, visit)
	}
	visit(e)
}

// mxEval works out one operation. Every product is rounded by itself: a
// processor that fuses it with a sum would give other bytes.
func mxEval(op mxOp, a, b, t float64) float64 {
	var v float64
	switch op {
	case mxAdd:
		v = a + b
	case mxSub:
		v = a - b
	case mxMul:
		v = mul(a, b)
	case mxDiv:
		if b != 0 {
			v = a / b
		}
	case mxMin:
		v = min(a, b)
	case mxMax:
		v = max(a, b)
	case mxPow:
		v = math.Pow(max(a, 1e-6), b)
	case mxStep:
		if b >= a {
			v = 1
		}
	case mxMix:
		v = a + mul(b-a, t)
	case mxAbs:
		v = math.Abs(a)
	case mxFract:
		v = a - math.Floor(a)
	case mxSin:
		v = math.Sin(a)
	case mxLn:
		v = math.Log(max(a, 1e-6))
	case mxAtan2:
		v = math.Atan2(a, b)
	case mxAcos:
		v = math.Acos(min(1, max(-1, a)))
	}
	if !(math.Abs(v) <= math.MaxFloat32) {
		return 0
	}
	return v
}

func mxWrap(i, n int, mode string) int {
	if mode == "mirror" {
		i = ((i % (2 * n)) + 2*n) % (2 * n)
		return min(i, 2*n-1-i)
	}
	return ((i % n) + n) % n
}

// sample reads a channel with linear filtering. t goes up from the bottom.
func (m *mxBitmap) sample(s, t float64, ch int) float64 {
	x, y := mul(s, float64(m.w))-.5, mul(1-t, float64(m.h))-.5
	if !(math.Abs(x) < 1e9 && math.Abs(y) < 1e9) {
		return 0
	}
	if m.nearest {
		x, y = math.Floor(x+.5), math.Floor(y+.5)
	}
	// Rounding must not blur an image that is copied texel by texel.
	x0, y0 := math.Floor(x+1e-6), math.Floor(y+1e-6)
	fx, fy := max(0, x-x0), max(0, y-y0)
	if fx < 1e-6 {
		fx = 0
	}
	if fy < 1e-6 {
		fy = 0
	}
	at := func(i, j int) float64 {
		v := m.pix[4*(mxWrap(j, m.h, m.wrapV)*m.w+mxWrap(i, m.w, m.wrapU))+ch]
		if ch == 3 {
			return float64(v) / 255
		}
		return m.table[v]
	}
	i, j := int(x0), int(y0)
	row := func(j int) float64 {
		a := at(i, j)
		if fx == 0 {
			return a
		}
		return a + mul(at(i+1, j)-a, fx)
	}
	a := row(j)
	if fy == 0 {
		return a
	}
	return a + mul(row(j+1)-a, fy)
}

// mxProgram works out several expressions at many points at once.
type mxProgram struct {
	steps []*mxExpr
	slot  map[*mxExpr]int
	out   []int
}

func newMXProgram(exprs ...*mxExpr) *mxProgram {
	p := &mxProgram{slot: map[*mxExpr]int{}}
	seen := map[*mxExpr]bool{}
	for _, e := range exprs {
		e.walk(seen, func(e *mxExpr) {
			p.slot[e] = len(p.steps)
			p.steps = append(p.steps, e)
		})
		p.out = append(p.out, p.slot[e])
	}
	return p
}

// run returns the values of every step at the points; out says which of
// them are the results. What only the renderer knows is zero.
func (p *mxProgram) run(u, v []float64, buf [][]float64) [][]float64 {
	if buf == nil {
		buf = make([][]float64, len(p.steps))
		for i := range buf {
			buf[i] = make([]float64, len(u))
		}
	}
	for i, e := range p.steps {
		dst := buf[i][:len(u)]
		var in [3][]float64
		for k := range e.op.arity() {
			in[k] = buf[p.slot[e.in[k]]]
		}
		switch e.op {
		case mxConst:
			for j := range dst {
				dst[j] = e.k
			}
		case mxU:
			copy(dst, u)
		case mxV:
			copy(dst, v)
		case mxImage:
			for j := range dst {
				dst[j] = e.image.sample(in[0][j], in[1][j], e.ch)
			}
		default:
			var a, b, t float64
			for j := range dst {
				if in[0] != nil {
					a = in[0][j]
				}
				if in[1] != nil {
					b = in[1][j]
				}
				if in[2] != nil {
					t = in[2][j]
				}
				dst[j] = mxEval(e.op, a, b, t)
			}
		}
	}
	return buf
}

// texels works out expressions over one repeat of a texture and hands each
// row to store, several at a time. The UVs repeat scale times per unit. n by
// n points are averaged in each texel.
func (p *mxProgram) texels(ctx context.Context, w, h, n int, scale float64, store func(y int, values [][]float64)) error {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(h, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			// Short runs of points keep the values of all steps in the cache.
			const run = 256
			us, vs := make([]float64, w*n), make([]float64, run)
			for i := range us {
				us[i] = (float64(i) + .5) / float64(w*n) / scale
			}
			buf := make([][]float64, len(p.steps))
			for i := range buf {
				buf[i] = make([]float64, run)
			}
			sum := make([][]float64, len(p.out))
			for i := range sum {
				sum[i] = make([]float64, w)
			}
			for ctx.Err() == nil {
				y := int(next.Add(1)) - 1
				if y >= h {
					return
				}
				for _, s := range sum {
					clear(s)
				}
				for k := range n {
					v := 1 - (float64(y*n+k)+.5)/float64(h*n)/scale
					for i := range vs {
						vs[i] = v
					}
					for from := 0; from < len(us); from += run {
						part := us[from:min(len(us), from+run)]
						p.run(part, vs[:len(part)], buf)
						for i, s := range sum {
							for j, x := range buf[p.out[i]][:len(part)] {
								s[(from+j)/n] += x
							}
						}
					}
				}
				for _, s := range sum {
					for x := range s {
						s[x] /= float64(n * n)
					}
				}
				store(y, sum)
			}
		})
	}
	wg.Wait()
	return ctx.Err()
}

// mxPoints are scattered over the unit square (Halton's sequence, bases 2
// and 3).
func mxPoints(n int) (u, v []float64) {
	radical := func(i, base int) float64 {
		x, f := 0.0, 1.0
		for ; i > 0; i /= base {
			f /= float64(base)
			x += mul(f, float64(i%base))
		}
		return x
	}
	for i := range n {
		u, v = append(u, radical(i+1, 2)), append(v, radical(i+1, 3))
	}
	return u, v
}

// mean is the average of e over one repeat.
func (e *mxExpr) mean(scale float64) float64 {
	if e.op == mxConst {
		return e.k
	}
	u, v := mxPoints(1024)
	for i := range u {
		u[i] /= scale
		v[i] /= scale
	}
	p := newMXProgram(e)
	sum := 0.0
	for _, x := range p.run(u, v, nil)[p.out[0]] {
		sum += x
	}
	return sum / float64(len(u))
}

// repeats reports whether e looks the same after every repeat, so that a
// texture can hold it.
func (e *mxExpr) repeats(scale float64) bool {
	if e.pixel {
		return false
	}
	if !e.uv {
		return true
	}
	u, v := mxPoints(64)
	p := newMXProgram(e)
	var first []float64
	for i, shift := range [][2]float64{{}, {1, 0}, {0, 1}, {-1, 2}} {
		su, sv := make([]float64, len(u)), make([]float64, len(v))
		for j := range u {
			su[j], sv[j] = (u[j]+shift[0])/scale, (v[j]+shift[1])/scale
		}
		got := p.run(su, sv, nil)[p.out[0]]
		if i == 0 {
			first = got
			continue
		}
		for j := range got {
			if math.Abs(got[j]-first[j]) > 1e-5*(1+math.Abs(first[j])) {
				return false
			}
		}
	}
	return true
}

// bounds gives limits that e stays within, infinite if they are not known.
func (e *mxExpr) bounds(memo map[*mxExpr][2]float64) (lo, hi float64) {
	if b, ok := memo[e]; ok {
		return b[0], b[1]
	}
	inf := math.Inf(1)
	lo, hi = -inf, inf
	var in [3][2]float64
	for i := range e.op.arity() {
		in[i][0], in[i][1] = e.in[i].bounds(memo)
	}
	a, b, t := in[0], in[1], in[2]
	switch e.op {
	case mxConst:
		lo, hi = e.k, e.k
	case mxImage, mxNoise, mxStep, mxFract, mxFacing:
		lo, hi = 0, 1
	case mxSin, mxFaceX, mxFaceY, mxFaceZ:
		lo, hi = -1, 1
	case mxAdd:
		lo, hi = a[0]+b[0], a[1]+b[1]
	case mxSub:
		lo, hi = a[0]-b[1], a[1]-b[0]
	case mxMul:
		lo, hi = inf, -inf
		for _, x := range a {
			for _, y := range b {
				v := mul(x, y)
				if x == 0 || y == 0 {
					v = 0
				}
				lo, hi = min(lo, v), max(hi, v)
			}
		}
	case mxDiv:
		if e.in[1].op == mxConst && e.in[1].k != 0 {
			lo, hi = a[0]/b[0], a[1]/b[0]
			lo, hi = min(lo, hi), max(lo, hi)
		}
	case mxMin:
		lo, hi = min(a[0], b[0]), min(a[1], b[1])
	case mxMax:
		lo, hi = max(a[0], b[0]), max(a[1], b[1])
	case mxMix:
		if t[0] >= 0 && t[1] <= 1 {
			lo, hi = min(a[0], b[0]), max(a[1], b[1])
		}
	case mxAbs:
		lo, hi = 0, max(math.Abs(a[0]), math.Abs(a[1]))
	case mxPow:
		lo = 0
		if a[1] <= 1 && b[0] >= 0 {
			hi = 1
		}
	}
	if math.IsNaN(lo) || math.IsNaN(hi) {
		lo, hi = -inf, inf
	}
	memo[e] = [2]float64{lo, hi}
	return lo, hi
}

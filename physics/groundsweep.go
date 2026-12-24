//god3:sim

package physics

import "math"

const (
	strideCells = 4    // how many cells a sweep looks at in one go
	mostStrides = 4096 // the most goes of one sweep
)

// sweeper is the first touch of one stride of a sweep, all from soil.base.
type sweeper struct {
	p, q, along vec3 // the segment at the start, and q - p
	dir         vec3
	r           float32 // the radius with the skin around it

	t, gap float32 // when, and how much nearer than r it already was
	n, y   vec3
	at     int32
	hit    bool
}

// sweepGrounds is [space.sweep] for the grounds on a layer in mask, up to
// where h ended. The first touch is solved for, not searched: a capsule
// meets each face, edge and peak at a time of its own, and one whose normal
// the ground does not allow there is not a touch.
func (sp *space) sweepGrounds(p, q vec3, r float32, dir vec3, mask uint32, h sweepHit) sweepHit {
	p, q = column(p, q)
	w := sweeper{along: sub(q, p), dir: dir, r: r + skin}
	pad := w.r + pace
	lo := sub(vmin(vec3{}, w.along), vec3{pad, pad, pad})
	hi := add(vmax(vec3{}, w.along), vec3{pad, pad, pad})
	from, to, step := sp.overGrounds(p, dir, lo, hi, float64(h.dist), mask)
	if !(from <= to) {
		return h
	}
	stride := max(strideCells*step, float64(4*w.r), (to-from)/mostStrides)
	for {
		base := madd(p, dir, float32(from))
		far := float32(min(stride, to-from))
		way := scale(dir, far)
		if sp.around(base, add(lo, vmin(vec3{}, way)), add(hi, vmax(vec3{}, way)), mask, -1) {
			sp.gather()
			w.p, w.q, w.t, w.gap, w.hit = vec3{}, w.along, far, 0, false
			if from == 0 {
				w.start(sp)
			}
			w.run(sp)
			if w.hit {
				t, id := float32(from)+w.t, sp.grounds[w.at].id
				if h.hit && t >= h.dist && (w.gap > h.gap || (w.gap == h.gap && !uuidLess(id, h.id))) {
					return h
				}
				return sweepHit{dist: min(t, h.dist), gap: w.gap, normal: w.n, point: add(base, w.y), id: id, hit: true}
			}
		}
		from += stride
		if !(from < to) {
			return h
		}
	}
}

// overGrounds returns the stretch of a sweep of the box lo-hi around p on
// which it may touch a ground, from > to if there is none, and the least
// spacing of those grounds.
func (sp *space) overGrounds(p, dir, lo, hi vec3, dist float64, mask uint32) (from, to, step float64) {
	from, to = 1, 0
	w := wayOf(p, dir, float32(dist), max(hi[0], hi[2], -lo[0], -lo[2]))
	for i := range sp.grounds {
		g := &sp.grounds[i]
		if g.Layer&mask == 0 || !w.crosses(g) {
			continue
		}
		a, b := 0.0, dist
		for _, k := range [3]struct {
			axis    int
			low, up float64
		}{{0, g.x, g.endX}, {1, math.Inf(-1), g.top}, {2, g.z, g.endZ}} {
			x, d := float64(p[k.axis]), float64(dir[k.axis])
			low, up := k.low-x-float64(hi[k.axis]), k.up-x-float64(lo[k.axis])
			if d == 0 {
				if !(low <= 0 && up >= 0) {
					b = -1
				}
				continue
			}
			in, out := low/d, up/d
			if in > out {
				in, out = out, in
			}
			a, b = max(a, in), min(b, out)
		}
		if math.IsInf(b, 1) { // straight down without end: no farther than the lowest sample
			b = max(a, (g.low-float64(p[1])-float64(hi[1]))/float64(dir[1]))
		}
		if !(a <= b) {
			continue
		}
		if from > to {
			from, to, step = a, b, g.step
		} else {
			from, to, step = min(from, a), max(to, b), min(step, g.step)
		}
	}
	return from, to, step
}

// offer takes a touch at time t if it is the first so far.
func (w *sweeper) offer(t, gap float32, n, y vec3, at int32) {
	if t < w.t || (t == w.t && (!w.hit || gap < w.gap)) {
		w.t, w.gap, w.n, w.y, w.at, w.hit = t, gap, n, y, at, true
	}
}

// into reports whether the sweep goes into a surface with normal n, by more
// than rounding, as [space.advance] has it.
func (w *sweeper) into(n vec3) bool { return dot(w.dir, n) < -1e-4 }

// start stops a sweep that begins in the ground and does not leave it.
func (w *sweeper) start(sp *space) {
	for k, e := range [2]vec3{w.p, w.q} {
		if k == 1 && w.along == (vec3{}) {
			break
		}
		if m, ok := sp.under(e); ok && w.into(m.normal) {
			w.offer(0, m.dist-w.r, m.normal, m.point, m.at)
		}
	}
}

// run finds the first touch with what was gathered.
func (w *sweeper) run(sp *space) {
	s := &sp.soil
	ends := [2]vec3{w.p, w.q}
	core := ends[:1]
	if w.along != (vec3{}) {
		core = ends[:]
	}
	eps := slack(w.r)
	for i := range s.facets {
		f := &s.facets[i]
		v := dot(w.dir, f.n)
		if v >= -1e-4 {
			continue
		}
		for _, e := range core {
			d := dot(sub(e, f.a), f.n)
			t := (w.r - d) / v
			if d < w.r {
				if d < -1e-4 {
					continue // behind it: under it, or beside it
				}
				t = 0
			}
			if t > w.t {
				continue
			}
			x := madd(e, w.dir, t)
			gap := min(d-w.r, 0)
			if y := madd(x, f.n, -dot(sub(x, f.a), f.n)); f.holds(y, eps) {
				w.offer(t, gap, f.n, y, f.at)
			}
		}
	}
	span := length(w.along)
	for i := range s.creases {
		c := &s.creases[i]
		edge := sub(c.b, c.a)
		ll := dot(edge, edge)
		for _, e := range core {
			t, gap, x, ok := w.line(sub(e, c.a), edge, ll)
			if !ok {
				continue
			}
			u := dot(x, edge) / ll
			if !(u >= 0 && u <= 1) {
				continue
			}
			y := scale(edge, u)
			if n, _ := normalize(sub(x, y)); w.into(n) && c.allows(n) {
				w.offer(t, gap, n, add(c.a, y), c.at)
			}
		}
		if span == 0 {
			continue
		}
		n, d, u, v, ok := c.across(w.p, w.along, edge, 1e-3)
		l := dot(w.dir, n)
		if l >= -1e-4 {
			continue
		}
		t := float32(0)
		if d > w.r { // where they cross moves on with the sweep
			if t = (w.r - d) / l; t > w.t {
				continue
			}
			_, _, _, v, ok = c.across(madd(w.p, w.dir, t), w.along, edge, 1e-3)
		}
		if ok && (d >= 0 || sp.buried(madd(w.p, w.along, u))) {
			w.offer(t, min(d-w.r, 0), n, madd(c.a, edge, v), c.at)
		}
	}
	for i := range s.peaks {
		k := &s.peaks[i]
		for _, e := range core {
			t, gap, x, ok := w.point(sub(e, k.p))
			if !ok {
				continue
			}
			if n, _ := normalize(x); w.into(n) && k.allows(n) {
				w.offer(t, gap, n, k.p, k.at)
			}
		}
		if span == 0 {
			continue
		}
		t, gap, x, ok := w.line(sub(w.p, k.p), w.along, span*span)
		if !ok {
			continue
		}
		if u := -dot(x, w.along) / float32(span*span); u >= 0 && u <= 1 {
			if n, _ := normalize(madd(x, w.along, u)); w.into(n) && k.allows(n) {
				w.offer(t, gap, n, k.p, k.at)
			}
		}
	}
}

// line returns when the point x, moving along w.dir, comes within w.r of
// the line through 0 along l, whose square length is ll, and where it then
// is; at once, with the gap below 0, if it starts nearer.
func (w *sweeper) line(x, l vec3, ll float32) (t, gap float32, at vec3, ok bool) {
	off := madd(x, l, -dot(x, l)/ll)
	move := madd(w.dir, l, -dot(w.dir, l)/ll)
	return w.meet(x, off, move)
}

// point is line for the point 0.
func (w *sweeper) point(x vec3) (t, gap float32, at vec3, ok bool) { return w.meet(x, x, w.dir) }

// meet solves |off + move*t| = w.r.
func (w *sweeper) meet(x, off, move vec3) (t, gap float32, at vec3, ok bool) {
	b := dot(off, move)
	if b >= 0 {
		return 0, 0, x, false // going away
	}
	if d := length(off); d < w.r {
		return 0, d - w.r, x, true
	}
	a, c := dot(move, move), dot(off, off)-float32(w.r*w.r)
	root := float32(b*b) - float32(a*c)
	if a < 1e-12 || root < 0 {
		return 0, 0, x, false
	}
	t = max(0, (-b-sqrt(root))/a)
	return t, 0, madd(x, w.dir, t), t <= w.t
}

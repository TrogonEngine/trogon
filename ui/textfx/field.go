package textfx

import (
	"image"
	"math"
	"slices"
)

// field is what is known about every pixel around the letters.
type field struct {
	rect image.Rectangle // in pixels of the text
	w, h int
	hard bool // pixels are in or out, unless something is blurred
	// cover is how much of a pixel is in a letter.
	cover []float32
	// dist is how far the middle of a pixel is from the edge of the letters,
	// in pixels, above zero inside.
	dist []float32
	// near is the letter that a pixel belongs to, the nearest one outside.
	near []int32
	// edges are the pieces of the outline, and edge is the nearest one of each
	// pixel. They are only needed for the slopes.
	edges []edge
	edge  []int32
	// slopeX and slopeY point to where dist grows, with the length 1.
	slopeX, slopeY []float32
	steep          bool // every picture needs them
	wide           bool // they are known everywhere, not only at the letters
	// alpha and blur of each letter, or nil if all letters fully show, and how
	// much light is on it, or nil if there is none.
	alpha, blur, bright []float32
	// core is the largest distance in the letters, and cores in each of them.
	core  float32
	cores []float32
	spans [][]span
}

// span is a part of a row that has coverage.
type span struct{ from, to int }

// edge is a short piece of the outline of a letter, in pixels of the field.
type edge struct {
	x0, y0, x1, y1 float32
	x, y           int32 // the pixel that it was found in
	letter         int32
	open           uint8 // which ends stand at a corner: 1, 2 or both
	loose          bool  // it is only a guess
}

func (e *edge) middle() (x, y float32) { return (e.x0 + e.x1) / 2, (e.y0 + e.y1) / 2 }

// nothing is the distance where there are no letters.
const nothing = -1e5

func (r *Renderer) newField(l *letters, poses []pose, rough []ragged, rect image.Rectangle, hard bool) *field {
	f := &field{rect: rect, w: rect.Dx(), h: rect.Dy(), hard: hard}
	n := f.w * f.h
	f.cover, f.dist, f.near = r.floats(n), r.floats(n), r.ints(n)
	f.spans = make([][]span, f.h)
	if poses != nil {
		f.alpha, f.blur, f.bright = make([]float32, len(poses)), make([]float32, len(poses)), make([]float32, len(poses))
		for i := range poses {
			f.alpha[i], f.blur[i], f.bright[i] = poses[i].alpha, poses[i].blur, poses[i].bright
		}
		if !slices.ContainsFunc(f.alpha, func(a float32) bool { return a != 1 }) {
			f.alpha = nil
		}
		if !slices.ContainsFunc(f.blur, func(b float32) bool { return b > 0 }) {
			f.blur = nil
		}
		if !slices.ContainsFunc(f.bright, func(b float32) bool { return b > 0 }) {
			f.bright = nil
		}
	}
	f.compose(l.stamps(poses, rough))
	if hard {
		f.thicken(r)
	}
	edges := f.findEdges()
	f.joinCorners(r, edges)
	if f.edges = edges; len(edges) == 0 {
		for i := range f.dist {
			f.dist[i] = nothing
		}
	} else {
		f.measure(r, edges)
	}
	if hard {
		f.harden(r)
	}
	f.findCores(len(l.glyphs))
	return f
}

// compose puts the letters on the coverage.
func (f *field) compose(stamps []stamp) {
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		for y := from; y < to; y++ {
			cover, owner := f.cover[y*f.w:(y+1)*f.w], f.near[y*f.w:(y+1)*f.w]
			clear(cover)
			clear(owner)
			for i := range stamps {
				stamps[i].row(f.rect.Min.Y+y, f.rect.Min.X, cover, owner)
			}
			f.spans[y] = spansOf(cover)
		}
	})
}

// spansOf returns the parts of a row with coverage. Short gaps stay in them.
func spansOf(row []float32) []span {
	const gap = 8
	var out []span
	for x, c := range row {
		if c == 0 {
			continue
		}
		if n := len(out); n > 0 && x-out[n-1].to < gap {
			out[n-1].to = x + 1
		} else {
			out = append(out, span{x, x + 1})
		}
	}
	return out
}

// band is like [band], but hard if the field is and nothing is blurred.
func (f *field) band(d, soft float32) float32 {
	if f.hard && soft <= 0 {
		if d >= 0 {
			return 1
		}
		return 0
	}
	return band(d, soft)
}

// soft reports whether the letter of pixel i is blurred while it appears.
func (f *field) soft(i int) bool { return len(f.blur) > 0 && f.blur[f.near[i]] > 0.1 }

// harden leaves only pixels that are in the letters or not.
func (f *field) harden(r *Renderer) {
	from := r.floats(len(f.cover))
	defer r.free(from)
	copy(from, f.cover)
	parallel(f.h, rowGrain(f.w), func(a, b int) {
		for y := a; y < b; y++ {
			for _, s := range f.spans[y] {
				for x := s.from; x < s.to; x++ {
					if i := y*f.w + x; from[i] > 0 && !f.soft(i) {
						f.cover[i] = f.band(from[i]-0.5, 0)
						if from[i] < 0.85 && f.stray(from, i) {
							f.cover[i] = 1 - f.cover[i]
						}
					}
				}
			}
		}
	})
}

// stray reports whether pixel i is the only one that sticks out of a side, or
// that is missing in it, as at the end of a wide curve.
func (f *field) stray(cover []float32, i int) bool {
	if i < f.w+1 || i >= len(cover)-f.w-1 {
		return false
	}
	in := func(j int) bool { return cover[j] >= 0.5 }
	here := in(i)
	for _, d := range [4][2]int{{1, f.w}, {-1, f.w}, {f.w, 1}, {-f.w, 1}} {
		out, side := d[0], d[1] // out of the letter, and along its side
		if in(i-out) && in(i-out-side) && in(i-out+side) && !in(i+out) && !in(i+out-side) && !in(i+out+side) &&
			in(i-side) != here && in(i+side) != here {
			return true
		}
	}
	return false
}

// thicken gives a whole pixel to strokes that are so thin that they cover no
// pixel by half, or else they would go away in places. Pixels of other thin
// strokes are then in or out at once, so that an outline is as wide on both of
// their sides.
func (f *field) thicken(r *Renderer) {
	from := plane(r.floats(len(f.cover)))
	defer r.free(from)
	copy(from, f.cover)
	parallel(f.h, rowGrain(f.w), func(a, b int) {
		for y := a; y < b; y++ {
			for _, s := range f.spans[y] {
				for x := s.from; x < s.to; x++ {
					i := y*f.w + x
					switch {
					case from[i] == 0 || f.soft(i):
					case from.middle(i, 1, f.w) || from.middle(i, f.w, 1):
						f.cover[i] = 1
					case from.thin(i, 1) || from.thin(i, f.w):
						f.cover[i] = f.band(from[i]-0.5, 0)
					}
				}
			}
		}
	})
}

// plane is the coverage of all pixels. In its methods side is the step from a
// pixel to the next one across a stroke.
type plane []float32

// at returns the coverage of a pixel. Outside of the plane there is nothing.
func (p plane) at(i int) float32 {
	if i < 0 || i >= len(p) {
		return 0
	}
	return p[i]
}

// middle reports whether pixel i is the middle of a stroke that covers no pixel
// by half. step goes along it.
func (p plane) middle(i, side, step int) bool {
	const none, thick, least = 0.02, 1.35, 0.4
	c, l, r := p[i], p.at(i-side), p.at(i+side)
	if c >= 0.5 || c <= l || c < r || r >= 0.5 || p.at(i-2*side) > none || p.at(i+2*side) > none {
		return false
	}
	sum := func(j int) float32 { return p.at(j-side) + p.at(j) + p.at(j+side) }
	return l+c+r >= least && sum(i-step) <= thick && sum(i+step) <= thick
}

// thin reports whether pixel i is in a stroke of less than two pixels.
func (p plane) thin(i, side int) bool {
	const none, most, far = 0.02, 1.9, 3
	sum := p[i]
	for _, by := range [2]int{-side, side} {
		for n, j := 1, i+by; p.at(j) > none; n, j = n+1, j+by {
			if sum += p[j]; sum > most || n == far {
				return false
			}
		}
	}
	return true
}

// findEdges finds the outline in every pixel that it goes through.
func (f *field) findEdges() []edge {
	rows := make([][]edge, f.h)
	parallel(f.h-2, rowGrain(f.w), func(from, to int) {
		var found []edge
		starts := make([]int, 0, to-from+1)
		for y := from + 1; y < to+1; y++ {
			starts = append(starts, len(found))
			found = f.rowEdges(y, found)
		}
		starts = append(starts, len(found))
		for i := range starts[1:] {
			rows[from+1+i] = found[starts[i]:starts[i+1]]
		}
	})
	return slices.Concat(rows...)
}

func (f *field) rowEdges(y int, out []edge) []edge {
	const half = 0.5
	above, row, below := f.cover[(y-1)*f.w:y*f.w], f.cover[y*f.w:(y+1)*f.w], f.cover[(y+1)*f.w:(y+2)*f.w]
	// The row above and below may have letters where this one has none, but
	// then those have the outline.
	for _, s := range f.spans[y] {
		for x := max(s.from-1, 1); x < min(s.to+1, f.w-1); x++ {
			in := row[x] >= half
			if (row[x-1] >= half) == in && (row[x+1] >= half) == in &&
				(above[x] >= half) == in && (below[x] >= half) == in {
				continue
			}
			out = append(out, f.edgeAt(x, y))
		}
	}
	return out
}

// edgeAt returns the outline in a pixel. Where a straight edge crosses a line
// of pixels, the sum of their coverage says exactly where it does.
func (f *field) edgeAt(x, y int) edge {
	at := func(dx, dy int) float32 { return f.cover[(y+dy)*f.w+x+dx] }
	gx := (at(1, 0)-at(-1, 0))*2 + at(1, -1) - at(-1, -1) + at(1, 1) - at(-1, 1)
	gy := (at(0, 1)-at(0, -1))*2 + at(-1, 1) - at(-1, -1) + at(1, 1) - at(1, -1)
	e := edge{x: int32(x), y: int32(y), letter: f.near[y*f.w+x]} //nolint:gosec // a field is far smaller
	if at(0, 0) == 0 {
		e.letter = f.ownerAround(x, y)
	}
	fx, fy := float32(x), float32(y)
	across := abs(gx) >= abs(gy)
	for range 2 {
		inside, steep := 1, gx // the direction to the inside
		if !across {
			steep = gy
		}
		if steep < 0 {
			inside = -1
		}
		if middle, slope, open, ok := f.crossings(x, y, across, inside); ok && steep != 0 {
			e.open = open
			if across {
				e.x0, e.y0, e.x1, e.y1 = middle-slope/2, fy-0.5, middle+slope/2, fy+0.5
			} else {
				e.x0, e.y0, e.x1, e.y1 = fx-0.5, middle-slope/2, fx+0.5, middle+slope/2
			}
			return e
		}
		across = !across
	}
	e.loose = true
	// A corner, or a stroke of a few pixels.
	g := float32(math.Sqrt(float64(gx*gx + gy*gy)))
	if g < 1e-3 {
		e.x0, e.y0, e.x1, e.y1 = fx, fy, fx, fy
		return e
	}
	nx, ny := gx/g, gy/g
	d := straightEdge(nx, ny, at(0, 0))
	if steep := g / 8; steep < 0.35 {
		d = min(max((at(0, 0)-0.5)/steep, -1), 1) // a blurred letter
	}
	px, py := fx-nx*d, fy-ny*d
	e.x0, e.y0, e.x1, e.y1 = px+ny/2, py-nx/2, px-ny/2, py+nx/2
	return e
}

func (f *field) ownerAround(x, y int) int32 {
	best, most := int32(0), float32(0)
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			i := (y+dy)*f.w + x + dx
			if f.cover[i] > most {
				best, most = f.near[i], f.cover[i]
			}
		}
	}
	return best
}

// How far a corner may be from the edges that meet there, in pixels.
const (
	cornerFar   = 2
	cornerReach = 2.5
)

// joinCorners makes the edges at a corner longer, up to where they meet.
func (f *field) joinCorners(r *Renderer, edges []edge) {
	found := r.ints(f.w * f.h)
	defer r.freeInts(found)
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		for i := from * f.w; i < to*f.w; i++ {
			found[i] = -1
		}
	})
	for i := range edges {
		if e := &edges[i]; e.open != 0 || e.loose {
			found[int(e.y)*f.w+int(e.x)] = int32(i)
		}
	}
	old := slices.Clone(edges)
	parallel(len(edges), 512, func(from, to int) {
		var around [(2*cornerFar + 1) * (2*cornerFar + 1)]*edge
		for i := from; i < to; i++ {
			e := &edges[i]
			e.stretch()
			if e.open == 0 && !e.loose {
				continue
			}
			n := 0
			for y := max(int(e.y)-cornerFar, 0); y <= min(int(e.y)+cornerFar, f.h-1); y++ {
				for x := max(int(e.x)-cornerFar, 0); x <= min(int(e.x)+cornerFar, f.w-1); x++ {
					if j := found[y*f.w+x]; j >= 0 && old[j].open != 0 {
						around[n] = &old[j]
						n++
					}
				}
			}
			if e.loose {
				e.pointTo(around[:n])
			} else {
				e.reachFor(&old[i], around[:n])
			}
		}
	})
}

// stretch makes an edge a little longer than its pixel, so that a curve has no
// gaps.
func (e *edge) stretch() {
	const more = 0.15
	dx, dy := (e.x1-e.x0)*more, (e.y1-e.y0)*more
	if e.open&1 == 0 {
		e.x0, e.y0 = e.x0-dx, e.y0-dy
	}
	if e.open&2 == 0 {
		e.x1, e.y1 = e.x1+dx, e.y1+dy
	}
}

// pointTo moves a guess to the nearest corner of the edges around it.
func (e *edge) pointTo(around []*edge) {
	mx, my := e.middle()
	best := square(cornerReach)
	for i, p := range around {
		for _, q := range around[i+1:] {
			x, y, ok := corner(p, q)
			if d := square(x-mx) + square(y-my); ok && d < best {
				best = d
				e.x0, e.y0, e.x1, e.y1 = x, y, x, y
			}
		}
	}
}

// reachFor makes the open ends of an edge reach the nearest corner. old is the
// edge as it was found.
func (e *edge) reachFor(old *edge, around []*edge) {
	best := [2]float32{square(cornerReach), square(cornerReach)}
	for _, p := range around {
		x, y, ok := corner(old, p)
		if !ok {
			continue
		}
		if d := square(x-old.x0) + square(y-old.y0); e.open&1 != 0 && d < best[0] {
			best[0], e.x0, e.y0 = d, x, y
		}
		if d := square(x-old.x1) + square(y-old.y1); e.open&2 != 0 && d < best[1] {
			best[1], e.x1, e.y1 = d, x, y
		}
	}
}

func square(v float32) float32 { return v * v }

// corner returns where two edges meet when both go on at their open end.
func corner(a, b *edge) (x, y float32, ok bool) {
	ax, ay, bx, by := a.x1-a.x0, a.y1-a.y0, b.x1-b.x0, b.y1-b.y0
	cross := ax*by - ay*bx
	if abs(cross) < 0.25*float32(math.Sqrt(float64((ax*ax+ay*ay)*(bx*bx+by*by)))) {
		return 0, 0, false
	}
	t := ((b.x0-a.x0)*by - (b.y0-a.y0)*bx) / cross
	u := ((b.x0-a.x0)*ay - (b.y0-a.y0)*ax) / cross
	return a.x0 + ax*t, a.y0 + ay*t, a.ends(t) && b.ends(u)
}

// ends reports whether t, from 0 to 1 along the edge, is at an open end.
func (e *edge) ends(t float32) bool {
	return t >= 0.5 && t < 1+cornerReach && e.open&2 != 0 || t <= 0.5 && t > -cornerReach && e.open&1 != 0
}

// crossings returns where the outline crosses the line of pixels through x, y,
// how far it moves from one line to the next, and which ends have no such line
// next to them.
func (f *field) crossings(x, y int, across bool, inside int) (middle, slope float32, open uint8, ok bool) {
	const kink = 0.5
	step, side, base := inside, f.w, x
	if !across {
		step, side, base = inside*f.w, 1, y
	}
	i := y*f.w + x
	here, ok := f.crossing(i, step)
	if !ok {
		return 0, 0, 0, false
	}
	before, okBefore := f.crossing(i-side, step)
	after, okAfter := f.crossing(i+side, step)
	okBefore = okBefore && abs(before-here) < 1.5
	okAfter = okAfter && abs(after-here) < 1.5
	if okBefore && okAfter && abs(after+before-2*here) > kink {
		// There is a corner close to here: follow the straight side.
		first, ok1 := f.crossing(i-2*side, step)
		last, ok2 := f.crossing(i+2*side, step)
		ok1 = ok1 && abs(first+here-2*before) < kink/2
		ok2 = ok2 && abs(last+here-2*after) < kink/2
		if ok1 != ok2 {
			okBefore, okAfter = ok1, ok2
		}
	}
	switch {
	case okBefore && okAfter:
		slope = (after - before) / 2
	case okBefore:
		slope = here - before
	case okAfter:
		slope = after - here
	}
	if !okBefore {
		open = 1
	}
	if !okAfter {
		open |= 2
	}
	return float32(base) + here*float32(inside), slope * float32(inside), open, true
}

// crossing returns where the outline is on a line through pixel i. Along step
// the coverage must grow from nothing to all within a few pixels.
func (f *field) crossing(i, step int) (float32, bool) {
	const none, all, far = 0.003, 0.997, 4
	if i < 0 || i >= len(f.cover) {
		return 0, false
	}
	in := 0
	for last := f.cover[i]; last < all; in++ {
		j := i + (in+1)*step
		if in == far || j < 0 || j >= len(f.cover) || f.cover[j] < last-none {
			return 0, false
		}
		last = f.cover[j]
	}
	// Outside of the full pixel.
	at := float32(in) - 0.5
	last := float32(1)
	for k := in - 1; ; k-- {
		j := i + k*step
		if k < -far || j < 0 || j >= len(f.cover) {
			return 0, false
		}
		c := f.cover[j]
		if c > last+none {
			return 0, false
		}
		if c <= none {
			return at, true
		}
		at -= c
		last = c
	}
}

// straightEdge returns how far the middle of a pixel is inside of a straight
// edge that covers a part of it. nx, ny is across the edge.
func straightEdge(nx, ny, cover float32) float32 {
	nx, ny = abs(nx), abs(ny)
	if nx < ny {
		nx, ny = ny, nx
	}
	corner := ny / (2 * nx) // of the coverage, where the edge meets a corner
	root := func(v float32) float32 { return float32(math.Sqrt(float64(max(v, 0)))) }
	switch {
	case cover < corner:
		return root(2*nx*ny*cover) - (nx+ny)/2
	case cover > 1-corner:
		return (nx+ny)/2 - root(2*nx*ny*(1-cover))
	}
	return (cover - 0.5) * nx
}

// measure works out the distance and the nearest letter of every pixel: first
// the nearest pixel with an edge, as Felzenszwalb and Huttenlocher do, and
// then the distance to the edges that it and the pixels around it found.
func (f *field) measure(r *Renderer, edges []edge) {
	w, h := f.w, f.h
	found := r.ints(w * h) // index of the edge, or -1
	f.edge = found
	const columns = 64
	parallel((w+columns-1)/columns, 1, func(from, to int) {
		for c := from; c < to; c++ {
			nearestInColumns(found, edges, w, h, c*columns, min((c+1)*columns, w))
		}
	})
	nearest := r.ints(w * h)
	defer r.freeInts(nearest)
	parallel(h, rowGrain(w), func(from, to int) {
		hull := make([]parabola, w+1)
		for y := from; y < to; y++ {
			nearestInRow(nearest[y*w:(y+1)*w], found[y*w:(y+1)*w], edges, y, hull)
		}
	})
	parallel(h, rowGrain(w), func(from, to int) {
		for y := from; y < to; y++ {
			f.rowDistance(y, nearest, found[y*w:(y+1)*w], edges)
		}
	})
}

// nearestInColumns writes the nearest edge of the same column to every pixel.
func nearestInColumns(found []int32, edges []edge, w, h, x0, x1 int) {
	for y := range h {
		row := found[y*w+x0 : y*w+x1]
		for x := range row {
			row[x] = -1
		}
	}
	for i := range edges {
		mx, my := edges[i].middle()
		x, y := min(max(floor(mx+0.5), 0), w-1), min(max(floor(my+0.5), 0), h-1)
		if x >= x0 && x < x1 {
			found[y*w+x] = int32(i)
		}
	}
	for y := 1; y < h; y++ {
		above, row := found[(y-1)*w+x0:(y-1)*w+x1], found[y*w+x0:y*w+x1]
		for x, i := range above {
			if row[x] < 0 {
				row[x] = i
			}
		}
	}
	for y := h - 2; y >= 0; y-- {
		below, row := found[(y+1)*w+x0:(y+1)*w+x1], found[y*w+x0:y*w+x1]
		for x, i := range below {
			if i < 0 || i == row[x] {
				continue
			}
			if row[x] < 0 {
				row[x] = i
				continue
			}
			_, down := edges[i].middle()
			_, up := edges[row[x]].middle()
			if down-float32(y) < abs(float32(y)-up) {
				row[x] = i
			}
		}
	}
}

// parabola is the squared distance to an edge along a row.
type parabola struct {
	x, up float64
	from  float64 // where it starts to be the lowest
	edge  int32
}

// nearestInRow joins the columns: it keeps the lower hull of the parabolas.
func nearestInRow(out, found []int32, edges []edge, y int, hull []parabola) {
	n := 0
	for _, i := range found {
		if i < 0 {
			continue
		}
		mx, my := edges[i].middle()
		dy := float64(my) - float64(y)
		p := parabola{x: float64(mx), up: dy * dy, edge: i, from: -1}
		for n > 0 {
			q := &hull[n-1]
			if p.x-q.x < 1e-6 {
				if p.up >= q.up {
					break
				}
				n--
				continue
			}
			p.from = (p.x+q.x)/2 + (p.up-q.up)/(2*(p.x-q.x))
			if p.from > q.from {
				break
			}
			n--
		}
		if n == 0 {
			p.from = -1
		} else if q := &hull[n-1]; p.x-q.x < 1e-6 {
			continue
		}
		hull[n] = p
		n++
	}
	k := 0
	for x := range out {
		for k+1 < n && hull[k+1].from < float64(x) {
			k++
		}
		out[x] = hull[k].edge
	}
}

func (f *field) rowDistance(y int, nearest, refined []int32, edges []edge) {
	w := f.w
	row := nearest[y*w : (y+1)*w]
	above, below := row, row
	if y > 0 {
		above = nearest[(y-1)*w : y*w]
	}
	if y+1 < f.h {
		below = nearest[(y+1)*w : (y+2)*w]
	}
	cover, dist, near := f.cover[y*w:(y+1)*w], f.dist[y*w:(y+1)*w], f.near[y*w:(y+1)*w]
	fy := float32(y)
	for x, i := range row {
		fx := float32(x)
		best, e := edges[i].distance(fx, fy), i
		try := func(j int32) {
			if d := edges[j].distance(fx, fy); d < best {
				best, e = d, j
			}
		}
		if j := above[x]; j != i {
			try(j)
		}
		if j := below[x]; j != i {
			try(j)
		}
		if x > 0 && row[x-1] != i {
			try(row[x-1])
		}
		if x+1 < w && row[x+1] != i {
			try(row[x+1])
		}
		refined[x] = e
		d := float32(math.Sqrt(float64(best)))
		if cover[x] < 0.5 {
			d = -d
		}
		dist[x] = d
		if cover[x] == 0 {
			near[x] = edges[e].letter
		}
	}
}

// distance returns the square of the distance from a point.
func (e *edge) distance(x, y float32) float32 {
	dx, dy := e.x1-e.x0, e.y1-e.y0
	px, py := x-e.x0, y-e.y0
	if l := dx*dx + dy*dy; l > 0 {
		t := min(max((px*dx+py*dy)/l, 0), 1)
		px -= t * dx
		py -= t * dy
	}
	return px*px + py*py
}

// nearest returns the point of the edge that is the nearest to another.
func (e *edge) nearest(x, y float32) (float32, float32) {
	dx, dy := e.x1-e.x0, e.y1-e.y0
	l := dx*dx + dy*dy
	if l == 0 {
		return e.x0, e.y0
	}
	t := min(max(((x-e.x0)*dx+(y-e.y0)*dy)/l, 0), 1)
	return e.x0 + t*dx, e.y0 + t*dy
}

// findCores finds how deep the letters are.
func (f *field) findCores(n int) {
	f.cores = make([]float32, n)
	for y, spans := range f.spans {
		for _, s := range spans {
			near := f.near[y*f.w:]
			for x, d := range f.dist[y*f.w+s.from : y*f.w+s.to] {
				if i := near[s.from+x]; d > f.cores[i] {
					f.cores[i] = d
				}
			}
		}
	}
	for _, c := range f.cores {
		f.core = max(f.core, c)
	}
}

// slopeFar is how far from the letters the slopes are known if not everywhere.
const slopeFar = -3

// addSlopes works out slopeX and slopeY. In the letters it looks away from the
// nearest edge, and then smooths that along it, so that a curve has no facets
// and a fold stays sharp. Around the letters it looks at how dist changes.
func (f *field) addSlopes(r *Renderer, wide bool) {
	n := f.w * f.h
	first := f.slopeX == nil
	if !first && (f.wide || !wide) {
		return
	}
	f.wide = wide
	if first {
		f.slopeX, f.slopeY = r.floats(n), r.floats(n)
		clear(f.slopeX)
		clear(f.slopeY)
	}
	if len(f.edges) == 0 {
		return
	}
	if first {
		rawX, rawY := r.floats(n), r.floats(n)
		defer r.free(rawX)
		defer r.free(rawY)
		parallel(f.h, rowGrain(f.w), func(from, to int) {
			for i := from * f.w; i < to*f.w; i++ {
				// The smoothing looks at two more pixels.
				if f.dist[i] > slopeFar-3 {
					rawX[i], rawY[i] = f.slope(i%f.w, i/f.w, &f.edges[f.edge[i]])
				} else {
					rawX[i], rawY[i] = 0, 0
				}
			}
		})
		parallel(f.h, rowGrain(f.w), func(from, to int) {
			for y := from; y < to; y++ {
				f.smoothSlopes(rawX, rawY, y)
			}
		})
	}
	if wide {
		parallel(f.h, rowGrain(f.w), func(from, to int) {
			for i := from * f.w; i < to*f.w; i++ {
				if f.dist[i] <= slopeFar {
					f.slopeX[i], f.slopeY[i] = f.change(i%f.w, i/f.w)
				}
			}
		})
	}
}

// slope returns the direction in which the distance grows at a pixel.
func (f *field) slope(x, y int, e *edge) (float32, float32) {
	qx, qy := e.nearest(float32(x), float32(y))
	dx, dy := float32(x)-qx, float32(y)-qy
	if f.dist[y*f.w+x] < 0 {
		dx, dy = -dx, -dy
	}
	n := dx*dx + dy*dy
	if n < 0.25 && x > 0 && y > 0 && x < f.w-1 && y < f.h-1 {
		// Too close to say. Look across the edge instead.
		gx, gy := f.acrossEdge(x, y, e)
		if g := gx*gx + gy*gy; g > 1e-6 {
			dx, dy, n = gx, gy, g
		}
	}
	if n < 1e-12 {
		return 0, 0
	}
	n = 1 / float32(math.Sqrt(float64(n)))
	return dx * n, dy * n
}

// acrossEdge returns the direction into the letter at a pixel on its edge, at
// any length. The pixel is not at the border of the field.
func (f *field) acrossEdge(x, y int, e *edge) (float32, float32) {
	i := y*f.w + x
	gx, gy := f.cover[i+1]-f.cover[i-1], f.cover[i+f.w]-f.cover[i-f.w]
	tx, ty := e.y0-e.y1, e.x1-e.x0
	if tx == 0 && ty == 0 {
		return gx, gy
	}
	if tx*gx+ty*gy < 0 {
		return -tx, -ty
	}
	return tx, ty
}

// smoothSlopes writes a row of slopes: the mean of those around that point in
// about the same direction.
func (f *field) smoothSlopes(rawX, rawY []float32, y int) {
	const far, same = 2, 0.8
	weights := [2*far + 1]float32{1, 4, 6, 4, 1}
	for x := range f.w {
		i := y*f.w + x
		if f.dist[i] <= slopeFar {
			continue
		}
		if f.dist[i] < -1 {
			f.slopeX[i], f.slopeY[i] = f.change(x, y)
			continue
		}
		ax, ay := rawX[i], rawY[i]
		if x < far || y < far || x >= f.w-far || y >= f.h-far {
			f.slopeX[i], f.slopeY[i] = ax, ay
			continue
		}
		var sx, sy float32
		for dy := -far; dy <= far; dy++ {
			j := i + dy*f.w - far
			for k, w := range weights {
				bx, by := rawX[j+k], rawY[j+k]
				if ax*bx+ay*by > same {
					w *= weights[dy+far]
					sx += bx * w
					sy += by * w
				}
			}
		}
		n := 1 / float32(math.Sqrt(float64(max(sx*sx+sy*sy, 1e-12))))
		f.slopeX[i], f.slopeY[i] = sx*n, sy*n
	}
}

// change returns the direction in which dist grows around a pixel.
func (f *field) change(x, y int) (float32, float32) {
	if f.w < 5 || f.h < 5 {
		return 0, 0
	}
	i := min(max(y, 2), f.h-3)*f.w + min(max(x, 2), f.w-3)
	var sum, diff [5]float32 // of the columns
	for k := range sum {
		at := func(dy int) float32 { return f.dist[i+dy*f.w+k-2] }
		a, b, c, d, e := at(-2), at(-1), at(0), at(1), at(2)
		sum[k], diff[k] = a+4*b+6*c+4*d+e, e-a+2*(d-b)
	}
	dx := sum[4] - sum[0] + 2*(sum[3]-sum[1])
	dy := diff[0] + 4*diff[1] + 6*diff[2] + 4*diff[3] + diff[4]
	n := 1 / float32(math.Sqrt(float64(max(dx*dx+dy*dy, 1e-12))))
	return dx * n, dy * n
}

// sample returns the bilinear value of a plane of the field. Outside of it is
// the value at its border.
func (f *field) sample(plane []float32, x, y float32) float32 {
	x, y = min(max(x, 0), float32(f.w-1)), min(max(y, 0), float32(f.h-1))
	ix, iy := min(int(x), f.w-2), min(int(y), f.h-2)
	fx, fy := x-float32(ix), y-float32(iy)
	p := plane[iy*f.w+ix:]
	q := p[f.w:]
	a := p[0] + (p[1]-p[0])*fx
	b := q[0] + (q[1]-q[0])*fx
	return a + (b-a)*fy
}

// alphaRow multiplies row y of out with the alpha of the letters.
func (f *field) alphaRow(y int, out []float32) {
	if f.alpha == nil {
		return
	}
	for x, i := range f.near[y*f.w : (y+1)*f.w] {
		out[x] *= f.alpha[i]
	}
}

func (f *field) release(r *Renderer) {
	r.free(f.cover)
	r.free(f.dist)
	r.free(f.slopeX)
	r.free(f.slopeY)
	r.freeInts(f.near)
	r.freeInts(f.edge)
}

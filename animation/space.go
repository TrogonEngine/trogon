package anim

import (
	"cmp"
	"fmt"
	"math"
	"math/bits"
	"slices"
)

// BlendSpace places clips on one or two float parameters. An empty Y makes it
// one-dimensional. Values outside the points use the nearest edge.
//
// Its clips share one phase, so strides stay in step while the weights move,
// and the cycle length is the weighted mean of the clip durations. Clips must
// all loop or all play once. Those with markers must list the same IDs in the
// same order, so a cycle never repeats or drops a footstep.
type BlendSpace struct {
	Name   string
	X, Y   string // parameter names
	Points []BlendPoint
}

type BlendPoint struct {
	Clip string
	X, Y float32
}

// ClipWeight is one clip's share, in 16.16 fixed point.
type ClipWeight struct {
	Clip   uint16
	Weight uint32
}

// Space is a compiled, immutable blend space.
type Space struct {
	clips     []uint16
	line      []float64 // sorted 1D positions, or nil
	at        [][2]float64
	triangles [][3]uint8
	min, size [2]float64
	loop      bool
	late      []beat // per marker, its latest moment among the clips
}

// beat is a moment in a cycle, a tick of a clip's duration.
type beat struct{ tick, duration uint16 }

// passed compares exactly. The products have at most 48 bits.
func (b beat) passed(t, length uint64) bool {
	return uint64(b.tick)*length <= t*uint64(b.duration)
}

func (b beat) later(a beat) bool {
	return uint32(b.tick)*uint32(a.duration) > uint32(a.tick)*uint32(b.duration)
}

const (
	maxPoints = 64
	// 2D points snap to an integer grid over their bounding box. It makes the
	// triangulation exact. Points need slack between them, and thin is the
	// width that snapping alone can give a straight row of points.
	grid  = 1 << 20
	slack = grid / 1024
	thin  = 4
)

// Compile checks the layout against the rig's clips.
func (s BlendSpace) Compile(r *Rig) (*Space, error) {
	c := &Space{}
	fail := func(format string, args ...any) (*Space, error) {
		return nil, fmt.Errorf("blend space %q: "+format, append([]any{s.Name}, args...)...)
	}
	least := 2
	if s.Y != "" {
		least = 3
	}
	if len(s.Points) < least || len(s.Points) > maxPoints {
		return fail("has %d points, needs %d to %d", len(s.Points), least, maxPoints)
	}
	points := slices.Clone(s.Points)
	if s.Y == "" {
		slices.SortStableFunc(points, func(a, b BlendPoint) int { return cmp.Compare(a.X, b.X) })
	}
	var markers []Marker
	for i, p := range points {
		if !finite(p.X, p.Y) {
			return fail("clip %q has a position that is not finite", p.Clip)
		}
		if s.Y == "" && p.Y != 0 {
			return fail("clip %q has a Y position but the space has no Y parameter", p.Clip)
		}
		id, err := r.clip(p.Clip)
		if err != nil {
			return fail("%w", err)
		}
		c.clips = append(c.clips, id)
		clip := r.Clips[id]
		if i == 0 {
			c.loop = clip.Loop
		} else if clip.Loop != c.loop {
			return fail("clips %q and %q must both loop or both play once", points[0].Clip, p.Clip)
		}
		if len(clip.Events) > 0 {
			if markers == nil {
				markers, c.late = clip.Events, make([]beat, len(clip.Events))
			} else if !sameMarkers(markers, clip.Events) {
				return fail("clip %q lists other markers than the clips before it", p.Clip)
			}
			for k, e := range clip.Events {
				if b := (beat{e.Tick, clip.Duration}); c.late[k].duration == 0 || b.later(c.late[k]) {
					c.late[k] = b
				}
			}
		}
	}
	if s.Y == "" {
		for i, p := range points {
			if i > 0 && p.X == points[i-1].X {
				return fail("clips %q and %q share position %v", points[i-1].Clip, p.Clip, p.X)
			}
			c.line = append(c.line, float64(p.X))
		}
		return c, nil
	}
	lo, hi := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range points {
		for k, v := range [2]float64{float64(p.X), float64(p.Y)} {
			lo[k], hi[k] = min(lo[k], v), max(hi[k], v)
		}
	}
	c.min, c.size = lo, [2]float64{hi[0] - lo[0], hi[1] - lo[1]}
	if c.size[0] == 0 || c.size[1] == 0 {
		return fail("points lie on one line")
	}
	cells := make([]cell, len(points))
	for i, p := range points {
		v := c.place(p.X, p.Y)
		cells[i] = cell{int64(math.Round(v[0])), int64(math.Round(v[1]))}
		c.at = append(c.at, [2]float64{float64(cells[i].x), float64(cells[i].y)})
		for j := range i {
			if cells[i].distance2(cells[j]) < slack*slack {
				return fail("clips %q and %q are on the same spot", points[j].Clip, p.Clip)
			}
		}
	}
	if narrow(cells) {
		return fail("points lie on one line")
	}
	c.triangles = triangulate(cells)
	for i, p := range points {
		if !slices.ContainsFunc(c.triangles, func(t [3]uint8) bool { return slices.Contains(t[:], uint8(i)) }) {
			return fail("clip %q cannot be joined to the other points", p.Clip)
		}
	}
	return c, nil
}

func sameMarkers(a, b []Marker) bool {
	return slices.EqualFunc(a, b, func(a, b Marker) bool { return a.ID == b.ID })
}

func (r *Rig) clip(name string) (uint16, error) {
	found := -1
	for i, c := range r.Clips {
		if c.Name == name {
			if found >= 0 {
				return 0, fmt.Errorf("the rig has several clips named %q", name)
			}
			found = i
		}
	}
	if found < 0 || found > math.MaxUint16 {
		return 0, fmt.Errorf("unknown clip %q", name)
	}
	return uint16(found), nil
}

type cell struct{ x, y int64 }

func (a cell) distance2(b cell) int64 { return (a.x-b.x)*(a.x-b.x) + (a.y-b.y)*(a.y-b.y) }

// turn is twice the signed area of a triangle, positive counterclockwise.
func turn(a, b, c cell) int64 { return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x) }

func crosses(a, b, c, d cell) bool {
	abc, abd, cda, cdb := turn(a, b, c), turn(a, b, d), turn(c, d, a), turn(c, d, b)
	return (abc > 0) != (abd > 0) && abc != 0 && abd != 0 && (cda > 0) != (cdb > 0) && cda != 0 && cdb != 0
}

// near reports whether p is within width of the line through a and b.
func near(a, b, p cell, width float64) bool {
	off := float64(turn(a, b, p))
	return float64(off*off) <= width*width*float64(a.distance2(b))
}

// between reports whether p lies on segment ab, within width.
func between(a, b, p cell, width float64) bool {
	along := (p.x-a.x)*(b.x-a.x) + (p.y-a.y)*(b.y-a.y)
	return along > 0 && along < a.distance2(b) && near(a, b, p, width)
}

// narrow reports whether all points are close to the line through the two
// that are furthest apart.
func narrow(p []cell) bool {
	a, b := p[0], p[0]
	for i, v := range p {
		for _, w := range p[:i] {
			if v.distance2(w) > a.distance2(b) {
				a, b = v, w
			}
		}
	}
	return !slices.ContainsFunc(p, func(c cell) bool { return !near(a, b, c, slack) })
}

// triangulate joins the nearest points first and keeps every edge that
// crosses none before it, which fills the hull. Ties go to the lower indices.
// Flipping edges then makes it a Delaunay triangulation, in which a row of
// points that is straight but for rounding stays joined to what lies beside
// it. The slivers along such a row are dropped. A value in one of those is at
// most thin from an edge of its neighbours.
func triangulate(p []cell) [][3]uint8 {
	type edge struct{ a, b uint8 }
	var edges []edge
	for a := range p {
		for b := a + 1; b < len(p); b++ {
			if !slices.ContainsFunc(p, func(c cell) bool { return between(p[a], p[b], c, 0) }) {
				edges = append(edges, edge{uint8(a), uint8(b)})
			}
		}
	}
	slices.SortStableFunc(edges, func(a, b edge) int {
		return cmp.Compare(p[a.a].distance2(p[a.b]), p[b.a].distance2(p[b.b]))
	})
	var joined [maxPoints][maxPoints]bool
	kept := edges[:0]
	for _, e := range edges {
		if !slices.ContainsFunc(kept, func(k edge) bool { return crosses(p[e.a], p[e.b], p[k.a], p[k.b]) }) {
			kept = append(kept, e)
			joined[e.a][e.b] = true
		}
	}
	var out [][3]uint8
	for a := range p {
		for b := a + 1; b < len(p); b++ {
			for c := b + 1; c < len(p); c++ {
				if !joined[a][b] || !joined[b][c] || !joined[a][c] {
					continue
				}
				i, j, k := a, b, c
				if turn(p[i], p[j], p[k]) < 0 {
					j, k = k, j
				}
				inside := func(q cell) bool {
					return turn(p[i], p[j], q) > 0 && turn(p[j], p[k], q) > 0 && turn(p[k], p[i], q) > 0
				}
				if turn(p[i], p[j], p[k]) > 0 && !slices.ContainsFunc(p, inside) {
					out = append(out, [3]uint8{uint8(i), uint8(j), uint8(k)})
				}
			}
		}
	}
	for flip(p, out) {
	}
	return slices.DeleteFunc(out, func(t [3]uint8) bool {
		a, b, c := p[t[0]], p[t[1]], p[t[2]]
		return between(a, b, c, thin) || between(b, c, a, thin) || between(c, a, b, thin)
	})
}

// flip turns every shared edge it finds with a point inside the circle around
// the triangle across. Each flip brings the whole nearer to Delaunay, so
// repeating it ends. Four points on one circle stay as they are.
func flip(p []cell, list [][3]uint8) (changed bool) {
	for i := range list {
		for j := range i {
			for k := range 9 {
				s, t := &list[i], &list[j]
				a, b, c := s[k/3], s[(k/3+1)%3], s[(k/3+2)%3]
				if d := t[(k%3+2)%3]; t[k%3] == b && t[(k%3+1)%3] == a && wide(p[a], p[b], p[c], p[d]) {
					*s, *t = [3]uint8{c, a, d}, [3]uint8{d, b, c}
					changed = true
				}
			}
		}
	}
	return changed
}

// wide reports whether the angles at c and d, on either side of edge ab, add
// up to more than half a turn. It is exact: every factor has at most 44 bits.
func wide(a, b, c, d cell) bool {
	dot := func(o cell) int64 { return (a.x-o.x)*(b.x-o.x) + (a.y-o.y)*(b.y-o.y) }
	cos1, sin1, cos2, sin2 := dot(c), turn(c, a, b), dot(d), turn(d, b, a)
	if cos1 >= 0 {
		cos1, sin1, cos2, sin2 = cos2, sin2, cos1, sin1
	}
	if cos1 >= 0 || cos2 < 0 {
		return cos1 < 0
	}
	hi1, lo1 := bits.Mul64(uint64(-cos1), uint64(sin2))
	hi2, lo2 := bits.Mul64(uint64(cos2), uint64(sin1))
	return hi1 > hi2 || hi1 == hi2 && lo1 > lo2
}

// place maps parameters to grid coordinates. NaN goes to the first corner.
func (s *Space) place(x, y float32) [2]float64 {
	v := [2]float64{float64(x), float64(y)}
	for k := range v {
		v[k] = (v[k] - s.min[k]) / s.size[k] * grid
		if math.IsNaN(v[k]) {
			v[k] = 0
		}
		v[k] = max(-1e9, min(v[k], 1e9))
	}
	return v
}

// Weights returns up to three different clips. Their weights add up to
// exactly [One].
func (s *Space) Weights(x, y float32) [3]ClipWeight {
	if s.line != nil {
		v, last := float64(x), len(s.line)-1
		if !(v > s.line[0]) {
			return [3]ClipWeight{{s.clips[0], uint32(One)}}
		}
		if v >= s.line[last] {
			return [3]ClipWeight{{s.clips[last], uint32(One)}}
		}
		i := 1
		for s.line[i] <= v {
			i++
		}
		f := (v - s.line[i-1]) / (s.line[i] - s.line[i-1])
		return s.fix([3]uint8{uint8(i - 1), uint8(i)}, [3]float64{1 - f, f})
	}
	p := s.place(x, y)
	for _, t := range s.triangles {
		a, b, c := s.at[t[0]], s.at[t[1]], s.at[t[2]]
		area := area2(a, b, c)
		u, v := area2(p, b, c)/area, area2(a, p, c)/area
		if w := 1 - u - v; u >= 0 && v >= 0 && w >= 0 {
			return s.fix(t, [3]float64{u, v, w})
		}
	}
	// Outside every triangle the nearest point is on an edge.
	best, pair, at := math.Inf(1), [3]uint8{}, 0.0
	for _, t := range s.triangles {
		for k := range t {
			i, j := t[k], t[(k+1)%3]
			a, b := s.at[i], s.at[j]
			dx, dy := b[0]-a[0], b[1]-a[1]
			f := (float64((p[0]-a[0])*dx) + float64((p[1]-a[1])*dy)) / (float64(dx*dx) + float64(dy*dy))
			f = max(0, min(f, 1))
			ex, ey := a[0]+float64(f*dx)-p[0], a[1]+float64(f*dy)-p[1]
			if d := float64(ex*ex) + float64(ey*ey); d < best {
				best, pair, at = d, [3]uint8{i, j}, f
			}
		}
	}
	return s.fix(pair, [3]float64{1 - at, at})
}

func area2(a, b, c [2]float64) float64 {
	return float64((b[0]-a[0])*(c[1]-a[1])) - float64((b[1]-a[1])*(c[0]-a[0]))
}

// fix rounds to 16.16 and gives the rounding error to the heaviest point.
func (s *Space) fix(points [3]uint8, f [3]float64) (out [3]ClipWeight) {
	rest, top := int64(One), 0
	for i := range f {
		w := int64(math.Round(f[i] * float64(One)))
		if w > 0 {
			out[i] = ClipWeight{s.clips[points[i]], uint32(w)}
			rest -= w
		}
		if f[i] > f[top] {
			top = i
		}
	}
	out[top].Weight = uint32(int64(out[top].Weight) + rest)
	// A clip at several points speaks with one voice.
	for i := range out {
		for j := range i {
			if out[i].Clip == out[j].Clip && out[i].Weight > 0 && out[j].Weight > 0 {
				out[j].Weight += out[i].Weight
				out[i] = ClipWeight{}
			}
		}
	}
	return out
}

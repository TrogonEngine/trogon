//god3:sim

package physics

import (
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// Convex hulls, built from points by quickhull: near-duplicate points are
// welded, the hull grows by the point farthest out until no point is out
// or it has maxHullPoints corners, and coplanar triangles merge into
// faces. A point is out only if it is so by more than flatShare, but the
// hull of the corners taken is exact: with a tolerance there too, the faces
// that a corner sees beside a small bevel would be in several patches, and
// the hull would not close. The build is in float64, every product rounded
// before it is summed, so it gives the same hull in every binary.

const (
	maxHullPoints = 32 // corners of a hull
	maxHullFaces  = 2*maxHullPoints - 4
	weldShare     = 1e-4
	mergeShare    = 1e-3 // of the size: a flatter crease is no edge
	flatShare     = 1e-5 // of the size: a point nearer a plane is on it
	thinShare     = 5e-5 // of the size: a triangle lower than this has no sure normal
	mergeCos      = 1 - 1e-6
)

// MaxHullPoints is how many corners a hull keeps: the rest of the points
// are inside it or near enough its surface.
const MaxHullPoints = maxHullPoints

// Hull is a convex hull: its corners, and its faces, each a loop of corner
// indices anticlockwise seen from outside.
type Hull struct {
	Points []mgl32.Vec3
	Faces  [][]int
}

var (
	errNoPoints = errors.New("physics: a hull needs points that are finite and apart")
	errFlat     = errors.New("physics: the points are on one plane: a hull needs volume")
	errOpen     = errors.New("physics: the hull did not close")
)

// NewHull returns the convex hull of points: near-duplicates welded, at
// most MaxHullPoints corners, each one of the points.
func NewHull(points []mgl32.Vec3) (Hull, error) {
	h, err := convexOf(points)
	if err != nil {
		return Hull{}, err
	}
	return h.export(), nil
}

// export returns the hull as a Hull, back where its points were.
func (c *convex) export() Hull {
	h := Hull{Points: make([]mgl32.Vec3, len(c.verts)), Faces: make([][]int, len(c.faces))}
	for i, v := range c.verts {
		h.Points[i] = add(v, c.mass.shift)
	}
	for i := range c.faces {
		f := &c.faces[i]
		for _, k := range c.loop[f.at : f.at+f.count] {
			h.Faces[i] = append(h.Faces[i], int(k))
		}
	}
	return h
}

// convex is a hull about its centroid: verts are relative to it, and every
// face is a plane n·x = d with the corners in loop, anticlockwise about n.
// It never changes once built, so shapes share it.
type convex struct {
	verts        []vec3
	faces        []hullFace
	loop         []uint8
	edges        []hullEdge
	lo, hi       vec3    // bounds
	inner, outer float32 // the least distance to a face, the greatest to a corner
	mass         massProps
	solid        Compound // the same solid as a part, for registered compounds
}

type hullFace struct {
	n         vec3
	d         float32
	at, count uint16 // the corners in loop
}

// hullEdge joins corners a and b; it is on faces f and g.
type hullEdge struct{ a, b, f, g uint8 }

// massProps is a solid's volume and its inertia per unit mass, about its
// centroid, which is shift from where its points were.
type massProps struct {
	volume  float32
	shift   vec3
	tensor  [6]float32 // xx, yy, zz, xy, xz, yz
	moments vec3       // principal
	axes    quat       // where the principal axes are
	skew    bool       // axes is not the identity
}

// diagonal returns the moments about the solid's own axes.
func (m *massProps) diagonal() vec3 { return vec3{m.tensor[0], m.tensor[1], m.tensor[2]} }

type v64 [3]float64

func wide3(a vec3) v64 { return v64{float64(a[0]), float64(a[1]), float64(a[2])} }

func narrow3(a v64) vec3 { return vec3{float32(a[0]), float32(a[1]), float32(a[2])} }

func add64(a, b v64) v64 { return v64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func sub64(a, b v64) v64 { return v64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func scale64(a v64, s float64) v64 { return v64{a[0] * s, a[1] * s, a[2] * s} }

func dot64(a, b v64) float64 {
	return float64(a[0]*b[0]) + float64(a[1]*b[1]) + float64(a[2]*b[2])
}

func cross64(a, b v64) v64 {
	return v64{
		float64(a[1]*b[2]) - float64(a[2]*b[1]),
		float64(a[2]*b[0]) - float64(a[0]*b[2]),
		float64(a[0]*b[1]) - float64(a[1]*b[0]),
	}
}

func norm64(a v64) (v64, float64) {
	l := math.Sqrt(dot64(a, a))
	if !(l > 0) {
		return v64{}, 0
	}
	return scale64(a, 1/l), l
}

// welded returns the points with near-duplicates merged, the first of
// each kept, in their order, and the size of their bounds.
func welded(points []mgl32.Vec3) ([]v64, float64, error) {
	if len(points) == 0 {
		return nil, 0, errNoPoints
	}
	lo, hi := points[0], points[0]
	for _, p := range points {
		if !finite3(p) {
			return nil, 0, errNoPoints
		}
		lo, hi = vmin(lo, p), vmax(hi, p)
	}
	e := sub64(wide3(hi), wide3(lo))
	size := max(e[0], e[1], e[2])
	if !(size > 0) {
		return nil, 0, errNoPoints
	}
	cell := weldShare * size
	type keyed struct {
		k [3]int64
		i int
	}
	keys := make([]keyed, len(points))
	for i, p := range points {
		w := wide3(p)
		keys[i] = keyed{[3]int64{int64(math.Round(w[0] / cell)), int64(math.Round(w[1] / cell)), int64(math.Round(w[2] / cell))}, i}
	}
	slices.SortFunc(keys, func(a, b keyed) int {
		for j := range 3 {
			if a.k[j] != b.k[j] {
				return cmpInt64(a.k[j], b.k[j])
			}
		}
		return a.i - b.i
	})
	kept := make([]int, 0, len(keys))
	for j, k := range keys {
		if j == 0 || k.k != keys[j-1].k {
			kept = append(kept, k.i)
		}
	}
	slices.Sort(kept)
	out := make([]v64, len(kept))
	for j, i := range kept {
		out[j] = wide3(points[i])
	}
	return out, size, nil
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// qface is a triangle of a hull under construction.
type qface struct {
	v     [3]int32
	n     v64
	d     float64
	out   []int32 // the points above it
	far   int32   // the farthest of them
	depth float64 // and how far above
	alive bool
}

// hides reports whether the face is surely turned away from p. The rounding
// of the volume is far below that of the points, which are float32. A face
// on one plane with p does not hide from it, so that no new face has its
// three corners on a line.
func (f *qface) hides(pts []v64, p v64) bool {
	a := pts[f.v[0]]
	u, w, x := sub64(pts[f.v[1]], a), sub64(pts[f.v[2]], a), sub64(p, a)
	vol := dot64(cross64(u, w), x)
	return vol < 0 && float64(vol*vol) > float64(1e-30*dot64(u, u))*float64(dot64(w, w)*dot64(x, x))
}

func (f *qface) above(p v64) float64 { return dot64(f.n, p) - f.d }

// lowest returns how far above the face the lowest of three points is.
func (f *qface) lowest(pts []v64, v [3]int32) float64 {
	return min(f.above(pts[v[0]]), f.above(pts[v[1]]), f.above(pts[v[2]]))
}

func (f *qface) take(i int32, h float64) {
	f.out = append(f.out, i)
	if len(f.out) == 1 || h > f.depth {
		f.far, f.depth = i, h
	}
}

// drop forgets the point i that is out over the face.
func (f *qface) drop(pts []v64, i int32) {
	out := f.out
	f.out, f.depth = f.out[:0], 0
	for _, k := range out {
		if k != i {
			f.take(k, f.above(pts[k]))
		}
	}
}

// quickhull returns the triangles of the convex hull of pts, anticlockwise
// seen from outside, with at most limit corners.
func quickhull(pts []v64, size float64, limit int) ([]qface, error) {
	tol := flatShare * size
	// The two farthest apart of the extremes along the axes.
	var ext [6]int
	for i, p := range pts {
		for a := range 3 {
			if p[a] < pts[ext[2*a]][a] {
				ext[2*a] = i
			}
			if p[a] > pts[ext[2*a+1]][a] {
				ext[2*a+1] = i
			}
		}
	}
	a, b, best := 0, 0, -1.0
	for i := range ext {
		for j := i + 1; j < len(ext); j++ {
			d := sub64(pts[ext[j]], pts[ext[i]])
			if l := dot64(d, d); l > best {
				a, b, best = ext[i], ext[j], l
			}
		}
	}
	if math.Sqrt(best) <= tol {
		return nil, errNoPoints
	}
	ab := sub64(pts[b], pts[a])
	c, best := -1, 0.0
	for i, p := range pts {
		x := cross64(sub64(p, pts[a]), ab)
		if l := dot64(x, x); l > best {
			c, best = i, l
		}
	}
	if c < 0 || math.Sqrt(best/dot64(ab, ab)) <= tol {
		return nil, errFlat
	}
	n, _ := norm64(cross64(ab, sub64(pts[c], pts[a])))
	d, best := -1, 0.0
	for i, p := range pts {
		if h := math.Abs(dot64(sub64(p, pts[a]), n)); h > best {
			d, best = i, h
		}
	}
	if d < 0 || best <= tol {
		return nil, errFlat
	}
	var faces []qface
	tri := func(i, j, k, opp int32) {
		f := qface{v: [3]int32{i, j, k}, alive: true}
		f.n, _ = norm64(cross64(sub64(pts[j], pts[i]), sub64(pts[k], pts[i])))
		if dot64(f.n, sub64(pts[opp], pts[i])) > 0 {
			f.v[1], f.v[2] = k, j
			f.n = scale64(f.n, -1)
		}
		f.d = dot64(f.n, pts[i])
		faces = append(faces, f)
	}
	ia, ib, ic, id := int32(a), int32(b), int32(c), int32(d)
	tri(ia, ib, ic, id)
	tri(ia, ib, id, ic)
	tri(ia, ic, id, ib)
	tri(ib, ic, id, ia)
	for i, p := range pts {
		if i == a || i == b || i == c || i == d {
			continue
		}
		for k := range faces {
			if h := faces[k].above(p); h > tol {
				faces[k].take(int32(i), h)
				break
			}
		}
	}
	var visible, orphans []int32
	var horizon [][2]int32
	for corners(faces) < limit {
		at := -1
		for k := range faces {
			if f := &faces[k]; f.alive && len(f.out) > 0 && (at < 0 || f.depth > faces[at].depth) {
				at = k
			}
		}
		if at < 0 {
			break
		}
		eye := faces[at].far
		p := pts[eye]
		// The faces that the eye sees, from its own across the edges, and
		// the edges around them.
		visible, horizon = append(visible[:0], int32(at)), horizon[:0]
		for i := 0; i < len(visible); i++ {
			for e := range 3 {
				u, w := faces[visible[i]].v[e], faces[visible[i]].v[(e+1)%3]
				o := int32(across(faces, u, w))
				switch {
				case slices.Contains(visible, o):
				case faces[o].hides(pts, p):
					horizon = append(horizon, [2]int32{u, w})
				default:
					visible = append(visible, o)
				}
			}
		}
		first := len(faces)
		whole := oneLoop(horizon)
		for _, e := range horizon {
			f := qface{v: [3]int32{e[0], e[1], eye}, alive: true}
			var l float64
			f.n, l = norm64(cross64(sub64(pts[e[1]], pts[e[0]]), sub64(p, pts[e[0]])))
			f.d = max(dot64(f.n, pts[e[0]]), dot64(f.n, pts[e[1]]), dot64(f.n, p))
			whole = whole && l > 0
			faces = append(faces, f)
		}
		if !whole { // rounding won: the hull stays closed without this point
			faces = faces[:first]
			faces[at].drop(pts, eye)
			continue
		}
		orphans = orphans[:0]
		for _, k := range visible {
			f := &faces[k]
			for _, i := range f.out {
				if i != eye {
					orphans = append(orphans, i)
				}
			}
			f.alive, f.out = false, nil
		}
		// The new faces first; a point may be out over an old one alone.
		for _, i := range orphans {
			for j := range faces {
				k := (first + j) % len(faces)
				if f := &faces[k]; f.alive {
					if h := f.above(pts[i]); h > tol {
						f.take(i, h)
						break
					}
				}
			}
		}
	}
	live := faces[:0]
	for _, f := range faces {
		if f.alive {
			f.out = nil
			live = append(live, f)
		}
	}
	return live, nil
}

// across returns the live face on the other side of the edge from u to w.
func across(faces []qface, u, w int32) int {
	for o := range faces {
		if f := &faces[o]; f.alive && (f.v[0] == w && f.v[1] == u || f.v[1] == w && f.v[2] == u || f.v[2] == w && f.v[0] == u) {
			return o
		}
	}
	return -1
}

// oneLoop reports whether the edges make a single closed loop.
func oneLoop(edges [][2]int32) bool {
	if len(edges) < 3 {
		return false
	}
	at, n := edges[0][1], 1
	for ; at != edges[0][0]; n++ {
		k := slices.IndexFunc(edges, func(e [2]int32) bool { return e[0] == at })
		if k < 0 || n > len(edges) {
			return false
		}
		at = edges[k][1]
	}
	return n == len(edges)
}

// thin returns the corner of a triangle that is all but on the edge across
// from it, or -1: the hull hardly changes without it.
func thin(pts []v64, tris []qface, size float64) int32 {
	for i := range tris {
		v := &tris[i].v
		best, at := 0.0, 0
		for e := range 3 {
			d := sub64(pts[v[(e+1)%3]], pts[v[e]])
			if l := dot64(d, d); l > best {
				best, at = l, e
			}
		}
		x := cross64(sub64(pts[v[1]], pts[v[0]]), sub64(pts[v[2]], pts[v[0]]))
		if math.Sqrt(dot64(x, x)/best) < thinShare*size {
			return v[(at+2)%3]
		}
	}
	return -1
}

// trianglesOf is quickhull without triangles too thin for a sure normal.
// It takes the corners out of pts that make them.
func trianglesOf(pts []v64, size float64, limit int) ([]v64, []qface, error) {
	for {
		tris, err := quickhull(pts, size, limit)
		if err != nil {
			return nil, nil, err
		}
		k := thin(pts, tris, size)
		if k < 0 {
			return pts, tris, nil
		}
		pts = slices.Delete(pts, int(k), int(k)+1)
	}
}

// corners counts the points the live faces use.
func corners(faces []qface) int {
	var seen []int32
	for k := range faces {
		if !faces[k].alive {
			continue
		}
		for _, v := range faces[k].v {
			if !slices.Contains(seen, v) {
				seen = append(seen, v)
			}
		}
	}
	return len(seen)
}

// convexOf builds the hull of points.
func convexOf(points []mgl32.Vec3) (*convex, error) {
	pts, size, err := welded(points)
	if err != nil {
		return nil, err
	}
	if len(pts) < 4 {
		return nil, errFlat
	}
	pts, tris, err := trianglesOf(pts, size, maxHullPoints)
	if err != nil {
		return nil, err
	}
	c, err := assemble(pts, tris, size)
	if err != nil {
		return nil, err
	}
	c.solid = c.asPart()
	return c, nil
}

// facesOf merges the coplanar triangles of a hull into faces: their loops
// of corners and their normals. Triangles are coplanar if the corner of one
// is no more than slack off the plane of the other, and their normals agree.
func facesOf(pts []v64, tris []qface, slack float64) ([][]int32, []v64, error) {
	// Triangles across an edge from each other, on one plane, are a face.
	group := make([]int, len(tris))
	for i := range group {
		group[i] = i
	}
	root := func(i int) int {
		for group[i] != i {
			i = group[i]
		}
		return i
	}
	beside := make([][3]int, len(tris))
	for t := range tris {
		for e := range 3 {
			o := across(tris, tris[t].v[e], tris[t].v[(e+1)%3])
			if o < 0 {
				return nil, nil, errOpen
			}
			beside[t][e] = o
			// Of the two planes the larger triangle's is the surer.
			off := math.Min(-tris[t].lowest(pts, tris[o].v), -tris[o].lowest(pts, tris[t].v))
			if off <= slack && dot64(tris[t].n, tris[o].n) > mergeCos {
				a, b := root(t), root(o)
				group[max(a, b)] = min(a, b)
			}
		}
	}
	var loops [][]int32
	var normals []v64
	for g := range tris {
		if root(g) != g {
			continue
		}
		var members []int
		for t := range tris {
			if root(t) == g {
				members = append(members, t)
			}
		}
		loop, n, ok := outline(pts, tris, members, root, beside)
		if !ok {
			for _, t := range members {
				loops, normals = append(loops, slices.Clone(tris[t].v[:])), append(normals, tris[t].n)
			}
			continue
		}
		loops, normals = append(loops, loop), append(normals, n)
	}
	// A point on two faces only is in the middle of an edge.
	for v := range int32(len(pts)) {
		var on [2]int
		n, small := 0, false
		for i, l := range loops {
			if slices.Contains(l, v) {
				if n < 2 {
					on[n] = i
				}
				n++
				small = small || len(l) < 4
			}
		}
		if n != 2 || small {
			continue
		}
		for _, i := range on {
			k := slices.Index(loops[i], v)
			loops[i] = slices.Delete(loops[i], k, k+1)
		}
	}
	return loops, normals, nil
}

// assemble makes a hull of its triangles: it finds its faces, its edges and
// its mass, and moves it to its centroid.
func assemble(pts []v64, tris []qface, size float64) (*convex, error) {
	loops, normals, err := facesOf(pts, tris, mergeShare*size)
	if err != nil {
		return nil, err
	}
	// The corners, in the order of the points.
	var used []int32
	for _, l := range loops {
		used = append(used, l...)
	}
	slices.Sort(used)
	used = slices.Compact(used)
	index := func(v int32) uint8 { i, _ := slices.BinarySearch(used, v); return uint8(i) }
	c := &convex{}

	// The mass, about the mean of the corners for precision, then the
	// centroid.
	var ref v64
	for _, v := range used {
		ref = add64(ref, pts[v])
	}
	ref = scale64(ref, 1/float64(len(used)))
	var vol float64
	var mid v64
	var cov [6]float64
	for _, l := range loops {
		a := sub64(pts[l[0]], ref)
		for k := 1; k+1 < len(l); k++ {
			b, d := sub64(pts[l[k]], ref), sub64(pts[l[k+1]], ref)
			det := dot64(a, cross64(b, d))
			vol += det
			s := add64(add64(a, b), d)
			mid = add64(mid, scale64(s, det))
			addCovariance(&cov, det/120, a, b, d, s)
		}
	}
	vol /= 6
	if !(vol > float64(flatShare*size)*size*size) {
		return nil, errFlat
	}
	g := scale64(mid, 1/float64(24*vol))
	c.mass = massOfCovariance(cov, vol, g)
	c.mass.shift = narrow3(add64(ref, g))
	center := add64(ref, g)

	c.verts = make([]vec3, len(used))
	for i, v := range used {
		c.verts[i] = narrow3(sub64(pts[v], center))
	}
	for i, l := range loops {
		n := narrow3(normals[i])
		n, _ = normalize(n)
		f := hullFace{n: n, at: uint16(len(c.loop)), count: uint16(len(l))}
		for _, v := range l {
			c.loop = append(c.loop, index(v))
		}
		f.d = c.support(n)
		c.faces = append(c.faces, f)
	}
	for fi := range c.faces {
		f := &c.faces[fi]
		ring := c.loop[f.at : f.at+f.count]
		for k, a := range ring {
			b := ring[(k+1)%len(ring)]
			if a > b {
				continue
			}
			g := c.faceWith(b, a)
			if g < 0 {
				return nil, errOpen
			}
			c.edges = append(c.edges, hullEdge{a: a, b: b, f: uint8(fi), g: uint8(g)})
		}
	}
	c.lo, c.hi = c.verts[0], c.verts[0]
	c.inner = float32(math.Inf(1))
	for _, v := range c.verts {
		c.lo, c.hi = vmin(c.lo, v), vmax(c.hi, v)
		c.outer = max(c.outer, length(v))
	}
	for i := range c.faces {
		c.inner = min(c.inner, c.faces[i].d)
	}
	if !(c.inner > 0) {
		return nil, errFlat
	}
	return c, nil
}

// outline returns the boundary of a group of triangles, anticlockwise
// about their normal, if it is one loop.
func outline(pts []v64, tris []qface, members []int, root func(int) int, beside [][3]int) ([]int32, v64, bool) {
	var sum v64
	var from, to []int32
	for _, t := range members {
		f := &tris[t]
		// By area: the normal of a small triangle is the least sure.
		sum = add64(sum, cross64(sub64(pts[f.v[1]], pts[f.v[0]]), sub64(pts[f.v[2]], pts[f.v[0]])))
		for e := range 3 {
			if root(beside[t][e]) != root(t) {
				from, to = append(from, f.v[e]), append(to, f.v[(e+1)%3])
			}
		}
	}
	n, _ := norm64(sum)
	if len(from) == 0 {
		return nil, n, false
	}
	loop := []int32{from[0]}
	at := to[0]
	for at != from[0] {
		if len(loop) > len(from) {
			return nil, n, false
		}
		k := slices.Index(from, at)
		if k < 0 || slices.Index(from[k+1:], at) >= 0 {
			return nil, n, false
		}
		loop = append(loop, at)
		at = to[k]
	}
	return loop, n, len(loop) == len(from)
}

// faceWith returns the face whose loop goes from corner a to corner b.
func (c *convex) faceWith(a, b uint8) int {
	for i := range c.faces {
		f := &c.faces[i]
		ring := c.loop[f.at : f.at+f.count]
		for k, x := range ring {
			if x == a && ring[(k+1)%len(ring)] == b {
				return i
			}
		}
	}
	return -1
}

// support returns how far the hull reaches along u.
func (c *convex) support(u vec3) float32 {
	best := dot(c.verts[0], u)
	for _, v := range c.verts[1:] {
		best = max(best, dot(v, u))
	}
	return best
}

// addCovariance adds the covariance of the tetrahedron 0-a-b-d, of
// determinant w·120, s being a+b+d.
func addCovariance(cov *[6]float64, w float64, a, b, d, s v64) {
	term := func(i, j int) float64 {
		return float64(a[i]*a[j]) + float64(b[i]*b[j]) + float64(d[i]*d[j]) + float64(s[i]*s[j])
	}
	for k, ij := range [6][2]int{{0, 0}, {1, 1}, {2, 2}, {0, 1}, {0, 2}, {1, 2}} {
		cov[k] += float64(w * term(ij[0], ij[1]))
	}
}

// massOfCovariance turns the covariance of a solid of volume vol about a
// point, whose centroid is g from there, into its inertia per unit mass.
func massOfCovariance(cov [6]float64, vol float64, g v64) massProps {
	for k, ij := range [6][2]int{{0, 0}, {1, 1}, {2, 2}, {0, 1}, {0, 2}, {1, 2}} {
		cov[k] = cov[k]/vol - float64(g[ij[0]]*g[ij[1]])
	}
	tr := cov[0] + cov[1] + cov[2]
	t := [6]float64{tr - cov[0], tr - cov[1], tr - cov[2], -cov[3], -cov[4], -cov[5]}
	m := massProps{volume: float32(vol)}
	m.setTensor(t)
	return m
}

// setTensor sets the inertia per unit mass and finds its principal axes.
func (m *massProps) setTensor(t [6]float64) {
	for k := range t {
		m.tensor[k] = float32(t[k])
	}
	big := max(math.Abs(t[0]), math.Abs(t[1]), math.Abs(t[2]))
	m.axes = quat{W: 1}
	if max(math.Abs(t[3]), math.Abs(t[4]), math.Abs(t[5])) <= 1e-6*big {
		m.moments, m.skew = m.diagonal(), false
		return
	}
	vals, vecs := jacobi([3][3]float64{{t[0], t[3], t[4]}, {t[3], t[1], t[5]}, {t[4], t[5], t[2]}})
	m.moments = narrow3(vals)
	m.axes, m.skew = quatOf(vecs), true
}

// jacobi returns the eigenvalues of the symmetric matrix a and the
// eigenvectors, as columns, by cyclic Jacobi rotations.
func jacobi(a [3][3]float64) (v64, [3][3]float64) {
	v := [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	for range 32 {
		off := math.Abs(a[0][1]) + math.Abs(a[0][2]) + math.Abs(a[1][2])
		if off <= 1e-15*(math.Abs(a[0][0])+math.Abs(a[1][1])+math.Abs(a[2][2])) {
			break
		}
		for _, pq := range [3][2]int{{0, 1}, {0, 2}, {1, 2}} {
			p, q := pq[0], pq[1]
			if a[p][q] == 0 {
				continue
			}
			theta := (a[q][q] - a[p][p]) / (2 * a[p][q])
			t := 1 / (math.Abs(theta) + math.Sqrt(float64(theta*theta)+1))
			if theta < 0 {
				t = -t
			}
			c := 1 / math.Sqrt(float64(t*t)+1)
			s := t * c
			for k := range 3 {
				x, y := a[k][p], a[k][q]
				a[k][p], a[k][q] = float64(c*x)-float64(s*y), float64(s*x)+float64(c*y)
			}
			for k := range 3 {
				x, y := a[p][k], a[q][k]
				a[p][k], a[q][k] = float64(c*x)-float64(s*y), float64(s*x)+float64(c*y)
			}
			for k := range 3 {
				x, y := v[k][p], v[k][q]
				v[k][p], v[k][q] = float64(c*x)-float64(s*y), float64(s*x)+float64(c*y)
			}
		}
	}
	return v64{a[0][0], a[1][1], a[2][2]}, v
}

// quatOf returns the rotation whose matrix has the columns of m, made
// proper if it is a reflection.
func quatOf(m [3][3]float64) quat {
	x, y, z := v64{m[0][0], m[1][0], m[2][0]}, v64{m[0][1], m[1][1], m[2][1]}, v64{m[0][2], m[1][2], m[2][2]}
	if dot64(cross64(x, y), z) < 0 {
		z = scale64(z, -1)
	}
	r := [3][3]float64{{x[0], y[0], z[0]}, {x[1], y[1], z[1]}, {x[2], y[2], z[2]}}
	var w, a, b, c float64
	switch tr := r[0][0] + r[1][1] + r[2][2]; {
	case tr > 0:
		s := 2 * math.Sqrt(tr+1)
		w, a, b, c = s/4, (r[2][1]-r[1][2])/s, (r[0][2]-r[2][0])/s, (r[1][0]-r[0][1])/s
	case r[0][0] > r[1][1] && r[0][0] > r[2][2]:
		s := 2 * math.Sqrt(1+r[0][0]-r[1][1]-r[2][2])
		w, a, b, c = (r[2][1]-r[1][2])/s, s/4, (r[0][1]+r[1][0])/s, (r[0][2]+r[2][0])/s
	case r[1][1] > r[2][2]:
		s := 2 * math.Sqrt(1+r[1][1]-r[0][0]-r[2][2])
		w, a, b, c = (r[0][2]-r[2][0])/s, (r[0][1]+r[1][0])/s, s/4, (r[1][2]+r[2][1])/s
	default:
		s := 2 * math.Sqrt(1+r[2][2]-r[0][0]-r[1][1])
		w, a, b, c = (r[1][0]-r[0][1])/s, (r[0][2]+r[2][0])/s, (r[1][2]+r[2][1])/s, s/4
	}
	return normQuat(quat{W: float32(w), V: vec3{float32(a), float32(b), float32(c)}})
}

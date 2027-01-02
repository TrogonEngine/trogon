//god3:sim

package colliders

import (
	"math"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// face is a triangle of a hull under construction, anticlockwise seen from
// outside, and its plane.
type face struct {
	v [3]int32
	n nav.Vec3
	d float64
}

func dot(a, b nav.Vec3) float64 {
	return float64(a.X*b.X) + float64(a.Y*b.Y) + float64(a.Z*b.Z)
}

func sub(a, b nav.Vec3) nav.Vec3 { return nav.Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z} }

func cross(a, b nav.Vec3) nav.Vec3 {
	return nav.Vec3{
		X: float64(a.Y*b.Z) - float64(a.Z*b.Y),
		Y: float64(a.Z*b.X) - float64(a.X*b.Z),
		Z: float64(a.X*b.Y) - float64(a.Y*b.X),
	}
}

func (f *face) above(p nav.Vec3) float64 { return dot(f.n, p) - f.d }

// plane returns the triangle i, j, k of points. One without an area has no
// normal, so nothing is ever above it.
func plane(points []nav.Vec3, i, j, k int32) face {
	n := cross(sub(points[j], points[i]), sub(points[k], points[i]))
	if l := length(n); l > 0 {
		n = nav.Vec3{X: n.X / l, Y: n.Y / l, Z: n.Z / l}
	}
	return face{[3]int32{i, j, k}, n, dot(n, points[i])}
}

// farthest returns the point for which far is greatest, and that distance.
func farthest(points []nav.Vec3, far func(nav.Vec3) float64) (int32, float64) {
	at, best := int32(0), -1.0
	for i, p := range points {
		if d := far(p); d > best {
			at, best = int32(i), d
		}
	}
	return at, best
}

// hull returns the corners of the convex hull of points and its triangles,
// or false for points that are not finite or all on one plane: physics makes
// no solid of those either. It keeps every corner, where physics stops at 32,
// so it may be a little larger.
func hull(points []nav.Vec3) ([]nav.Vec3, []int32, bool) {
	if len(points) < 4 {
		return nil, nil, false
	}
	// A tetrahedron of points far apart comes first.
	a, _ := farthest(points, func(p nav.Vec3) float64 { return length(sub(p, points[0])) })
	b, size := farthest(points, func(p nav.Vec3) float64 { return length(sub(p, points[a])) })
	if math.IsNaN(size) || math.IsInf(size, 0) || size <= 0 {
		return nil, nil, false
	}
	for _, p := range points {
		if s := p.X + p.Y + p.Z; math.IsNaN(s) || math.IsInf(s, 0) {
			return nil, nil, false
		}
	}
	flat := float64(1e-5 * size) // a point nearer a plane is on it
	ab := sub(points[b], points[a])
	c, wide := farthest(points, func(p nav.Vec3) float64 { return length(cross(sub(p, points[a]), ab)) })
	if wide <= float64(flat*size) {
		return nil, nil, false
	}
	base := plane(points, a, b, c)
	d, deep := farthest(points, func(p nav.Vec3) float64 { return math.Abs(base.above(p)) })
	if deep <= flat {
		return nil, nil, false
	}
	if base.above(points[d]) > 0 {
		b, c = c, b
	}
	faces := []face{plane(points, a, b, c), plane(points, b, a, d), plane(points, c, b, d), plane(points, a, c, d)}

	// Each point outside takes the place of the faces it sees: new ones join
	// it to the edges around them. An edge counts as often as it occurs, so
	// that the hull stays closed even where rounding makes those faces more
	// than one patch.
	var edges [][2]int32
	count := map[[2]int32]int{}
	for i, p := range points {
		out := false
		for k := range faces {
			out = out || faces[k].above(p) > flat
		}
		if !out {
			continue
		}
		edges = edges[:0]
		clear(count)
		kept := faces[:0]
		for _, f := range faces {
			if f.above(p) <= float64(1e-12*size) {
				kept = append(kept, f)
				continue
			}
			for e := range 3 {
				edge := [2]int32{f.v[e], f.v[(e+1)%3]}
				edges = append(edges, edge)
				count[edge]++
			}
		}
		faces = kept
		for _, e := range edges {
			if count[e] > count[[2]int32{e[1], e[0]}] {
				count[e]--
				faces = append(faces, plane(points, e[0], e[1], int32(i)))
			}
		}
	}

	place := make([]int32, len(points)) // 1 plus where a corner is in corners
	var corners []nav.Vec3
	tris := make([]int32, 0, 3*len(faces))
	for _, f := range faces {
		for _, v := range f.v {
			if place[v] == 0 {
				corners = append(corners, points[v])
				place[v] = int32(len(corners))
			}
			tris = append(tris, place[v]-1)
		}
	}
	return corners, tris, true
}

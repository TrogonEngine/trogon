//god3:sim

package physics

import (
	"cmp"
	"errors"
	"math/bits"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// MaxConvexPoints limits the distinct points in one collision proxy. Split a
// detailed or concave shape into simpler pieces with [Compound].
const MaxConvexPoints = 64

// ConvexHull is a solid convex polyhedron. Build it once with [NewConvexHull]
// and share it between [ConvexPart] values.
type ConvexHull struct {
	source   []vec3 // sorted build input for lossless scene saves
	points   []vec3
	faces    []convexFace
	segments [][2]int
	edges    []vec3 // unit edge directions for the separating axis test
}

type convexFace struct {
	a, b, c int
	normal  vec3 // outwards
}

// NewConvexHull builds a solid from local points, ignoring duplicates and
// interior points. It copies the input. Use four to [MaxConvexPoints] distinct
// finite points spanning three dimensions. Features below one millionth of
// the largest extent can merge. A flat or ill-conditioned hull is refused.
func NewConvexHull(points []mgl32.Vec3) (*ConvexHull, error) {
	var h ConvexHull
	for _, p := range points {
		if !finite3(p) {
			return nil, errors.New("physics: non-finite hull vertex")
		}
		if slices.Contains(h.points, p) {
			continue
		}
		if len(h.points) == MaxConvexPoints {
			return nil, errors.New("physics: too many distinct hull vertices")
		}
		h.points = append(h.points, p)
	}
	// A stable order fixes the initial simplex, horizon and tie breaking
	// even for input gathered from different vertex buffers.
	slices.SortFunc(h.points, func(a, b vec3) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(a[2], b[2]))
	})
	h.source = slices.Clone(h.points)
	if len(h.points) < 4 || !h.build() {
		return nil, errors.New("physics: degenerate convex hull")
	}
	return &h, nil
}

// build starts with a tetrahedron and replaces the visible faces for
// each exterior point with a fan over the exposed boundary.
func (h *ConvexHull) build() bool {
	const eps = 1e-6
	lo, hi := h.points[0], h.points[0]
	for _, p := range h.points {
		lo, hi = vmin(lo, p), vmax(hi, p)
	}
	size := sub(hi, lo)
	span := max(size[0], size[1], size[2])
	if !(span > 0) || !finite(span) || !finite(1/span) {
		return false
	}
	// Work close to the origin and apply the same tolerance at each scale.
	var local [MaxConvexPoints]vec3
	v := local[:len(h.points)]
	for i, p := range h.points {
		v[i] = scale(sub(p, h.points[0]), 1/span)
	}
	// The first point is the origin. Pick the farthest point, then the
	// farthest from their line, then the farthest from the plane.
	b, c, d := 0, 0, 0
	for i, p := range v {
		if dot(p, p) > dot(v[b], v[b]) {
			b = i
		}
	}
	dir, _ := normalize(v[b])
	var side vec3
	for i, p := range v {
		if u := cross(dir, p); dot(u, u) > dot(side, side) {
			c, side = i, u
		}
	}
	n, l := normalize(side)
	if !(l > eps) {
		return false
	}
	for i, p := range v {
		if abs(dot(n, p)) > abs(dot(n, v[d])) {
			d = i
		}
	}
	if !(abs(dot(n, v[d])) > eps) {
		return false
	}
	inside := scale(add(add(v[b], v[c]), v[d]), .25)
	face := func(a, b, c int) bool {
		normal, l := normalize(cross(sub(v[b], v[a]), sub(v[c], v[a])))
		if !(l > 0) {
			return false
		}
		if dot(normal, sub(inside, v[a])) > 0 {
			b, c = c, b
			normal = neg(normal)
		}
		h.faces = append(h.faces, convexFace{a, b, c, normal})
		return true
	}
	if !face(0, b, c) || !face(0, c, d) || !face(0, d, b) || !face(b, d, c) {
		return false
	}
	for i, p := range v {
		if i == 0 || i == b || i == c || i == d {
			continue
		}
		// Shared edges cancel. Iterating the remaining bitsets in vertex
		// order avoids a map and a sort on every expansion.
		var rim [MaxConvexPoints]uint64
		keep := h.faces[:0]
		for _, f := range h.faces {
			if dot(f.normal, sub(p, v[f.a])) <= eps {
				keep = append(keep, f)
				continue
			}
			for _, e := range [3][2]int{{f.a, f.b}, {f.b, f.c}, {f.c, f.a}} {
				rim[min(e[0], e[1])] ^= 1 << max(e[0], e[1])
			}
		}
		h.faces = keep
		for a, row := range rim {
			for ; row != 0; row &= row - 1 {
				if !face(a, bits.TrailingZeros64(row), i) {
					return false
				}
			}
		}
	}
	// A usable solid must be closed and convex. Check both after rounding
	// near coplanar points, then discard unused interior vertices.
	if len(h.faces) > 2*len(v)-4 {
		return false
	}
	var adjacent [MaxConvexPoints][MaxConvexPoints]uint8
	var used [MaxConvexPoints]bool
	for i, f := range h.faces {
		for _, p := range v {
			if dot(f.normal, sub(p, v[f.a])) > 4*eps {
				return false
			}
		}
		for _, e := range [3][2]int{{f.a, f.b}, {f.b, f.c}, {f.c, f.a}} {
			if adjacent[e[0]][e[1]] != 0 {
				return false
			}
			adjacent[e[0]][e[1]] = uint8(i + 1)
			used[e[0]] = true
		}
	}
	var index [MaxConvexPoints]int
	vertices := h.points[:0]
	for a := range v {
		if !used[a] {
			continue
		}
		index[a] = len(vertices)
		vertices = append(vertices, h.points[a])
		for b := a + 1; b < len(v); b++ {
			i, j := adjacent[a][b], adjacent[b][a]
			if i == 0 && j == 0 {
				continue
			}
			if i == 0 || j == 0 {
				return false
			}
			// Coplanar triangles share an internal diagonal. Only keep
			// distinct boundary directions for the pairwise cross products.
			if h.faces[i-1].normal == h.faces[j-1].normal {
				continue
			}
			h.segments = append(h.segments, [2]int{a, b})
			e, _ := normalize(sub(v[b], v[a]))
			if !slices.Contains(h.edges, e) && !slices.Contains(h.edges, neg(e)) {
				h.edges = append(h.edges, e)
			}
		}
	}
	for i, e := range h.segments {
		h.segments[i] = [2]int{index[e[0]], index[e[1]]}
	}
	h.points = vertices
	for i, f := range h.faces {
		h.faces[i].a, h.faces[i].b, h.faces[i].c = index[f.a], index[f.b], index[f.c]
	}
	return len(vertices) >= 4
}

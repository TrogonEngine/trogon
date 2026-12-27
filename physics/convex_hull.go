//god3:sim

package physics

import (
	"cmp"
	"errors"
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
// finite points spanning three dimensions. Features below a ten thousandth of
// the largest extent can merge. A flat hull is refused.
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

// build finds the faces of the points' hull and its edges, and drops the
// points that are no corner of it.
func (h *ConvexHull) build() bool {
	lo, hi := h.points[0], h.points[0]
	for _, p := range h.points {
		lo, hi = vmin(lo, p), vmax(hi, p)
	}
	extent := sub(hi, lo)
	size := max(extent[0], extent[1], extent[2])
	if !(size > 0) || !finite(size) || !finite(1/size) {
		return false
	}
	pts := make([]v64, len(h.points))
	for i, p := range h.points {
		pts[i] = wide3(p)
	}
	pts, tris, err := trianglesOf(pts, float64(size), MaxConvexPoints)
	if err != nil {
		return false
	}
	// Each face is one plane through its corners here: only rounding may
	// part them.
	loops, normals, err := facesOf(pts, tris, flatShare*float64(size)/4)
	if err != nil {
		return false
	}
	var used []int32
	for _, l := range loops {
		used = append(used, l...)
	}
	slices.Sort(used)
	used = slices.Compact(used)
	h.points = make([]vec3, len(used))
	for i, v := range used {
		h.points[i] = narrow3(pts[v])
	}
	for i, l := range loops {
		at := make([]int, len(l))
		for k, v := range l {
			at[k], _ = slices.BinarySearch(used, v)
		}
		// The triangles of a face share its normal.
		n := narrow3(normals[i])
		for k := 2; k < len(at); k++ {
			h.faces = append(h.faces, convexFace{at[0], at[k-1], at[k], n})
		}
		for k, a := range at {
			if b := at[(k+1)%len(at)]; a < b {
				h.segments = append(h.segments, [2]int{a, b})
			}
		}
	}
	slices.SortFunc(h.segments, func(a, b [2]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1]) })
	for _, s := range h.segments {
		e, _ := normalize(sub(h.points[s[1]], h.points[s[0]]))
		if !slices.Contains(h.edges, e) && !slices.Contains(h.edges, neg(e)) {
			h.edges = append(h.edges, e)
		}
	}
	return len(h.points) >= 4
}

package meshopt

import "math"

// Level is one LOD: its indices and its error, an object-space distance
// from the full mesh (0 for level 0).
type Level struct {
	Indices []uint32
	Error   float32
}

// LODChain returns level 0 (a copy of the input) and coarser levels, each
// about half the triangles of the last, until a level would have fewer
// than minTris triangles, simplification stalls (less than 10% reduction),
// or maxLevels levels exist. Errors are non-decreasing.
//
// Every level is what [Simplify] makes of the full mesh, so its error is
// measured against the full mesh rather than accumulated level by level. One
// run makes them all: each level is the state it passes through. It locks
// the vertices [SeamLocks] returns, so open borders and attribute seams
// stay where they are and the levels do not tear. All levels index the
// input's vertex buffer.
func LODChain(pos []float32, stride int, indices []uint32, minTris, maxLevels int) []Level {
	checkInput(pos, stride, indices)
	levels := []Level{{Indices: append([]uint32{}, indices...)}}
	s := newSimplifier(pos, stride, indices, SeamLocks(pos, stride, indices))
	prev := len(indices) / 3
	for len(levels) < maxLevels {
		target := prev / 2
		if target < max(minTris, 1) {
			break
		}
		s.run(3*target, math.Inf(1))
		if s.live < minTris || 10*s.live > 9*prev {
			break
		}
		levels = append(levels, Level{Indices: s.triangles(), Error: float32(math.Sqrt(s.worst))})
		prev = s.live
	}
	return levels
}

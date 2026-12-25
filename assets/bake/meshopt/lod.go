package meshopt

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
// Every level is simplified from the full mesh, so its error is measured
// against the full mesh rather than accumulated level by level. It locks
// the vertices [SeamLocks] returns, so open borders and attribute seams
// stay where they are and the levels do not tear. All levels index the
// input's vertex buffer.
func LODChain(pos []float32, stride int, indices []uint32, minTris, maxLevels int) []Level {
	checkInput(pos, stride, indices)
	levels := []Level{{Indices: append([]uint32{}, indices...)}}
	lock := SeamLocks(pos, stride, indices)
	prev := len(indices) / 3
	for len(levels) < maxLevels {
		target := prev / 2
		if target < max(minTris, 1) {
			break
		}
		out, err := Simplify(pos, stride, indices, 3*target, 0, lock)
		n := len(out) / 3
		if n < minTris || 10*n > 9*prev {
			break
		}
		err = max(err, levels[len(levels)-1].Error)
		levels = append(levels, Level{Indices: out, Error: err})
		prev = n
	}
	return levels
}

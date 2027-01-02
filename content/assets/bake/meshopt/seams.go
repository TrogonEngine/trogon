package meshopt

// SeamLocks returns lock flags for vertices that must not move: those on
// open borders of the triangle mesh and those whose position is shared by
// another vertex index (UV or normal seams), so simplification does not
// tear the mesh. Positions are compared exactly. Borders are found after
// joining vertices at equal positions, so a seam alone is not a border.
// The result has one flag per vertex; pass it to [Simplify].
//
// SeamLocks panics on the malformed meshes [Simplify] panics on.
func SeamLocks(pos []float32, stride int, indices []uint32) []bool {
	nv := checkInput(pos, stride, indices)
	vpid, first, count := weld(pos, stride, nv)
	topo := newTopology(indices, vpid, len(first))
	border := make([]bool, len(first))
	for t, d := range topo.dead {
		if d {
			continue
		}
		c := topo.tp[3*t : 3*t+3]
		for k := range 3 {
			a, b := c[k], c[(k+1)%3]
			if topo.shared(a, b) == 1 {
				border[a], border[b] = true, true
			}
		}
	}
	lock := make([]bool, nv)
	for v, p := range vpid {
		lock[v] = count[p] > 1 || border[p]
	}
	return lock
}

package world

// ForceFullPropagate makes s's next Propagate do what propagation did
// before it compared what changed: rebuild the sweep wherever a structural
// change or HierarchyChanged would have made it rebuild, then compose every
// pose. It is the reference the differential tests check against.
func ForceFullPropagate(s *Store) {
	s.hier.dirty = s.hier.dirty || s.hier.scan
	s.hier.all = true
}

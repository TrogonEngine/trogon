// Package arraydiff classifies edits to position-keyed arrays for history and merge.
package arraydiff

// Shifted reports whether a value lost at one index appears at another
// changed index. Treat such edits as whole-array writes, conservatively
// including ambiguous moves in the presence of duplicate values.
func Shifted[T comparable](n, m int, before, after func(int) T) bool {
	var removed map[T]struct{}
	for i := range n {
		v := before(i)
		if i >= m || v != after(i) {
			if removed == nil {
				removed = make(map[T]struct{})
			}
			removed[v] = struct{}{}
		}
	}
	if len(removed) == 0 {
		return false
	}
	for i := range m {
		v := after(i)
		if _, seen := removed[v]; seen && (i >= n || v != before(i)) {
			return true
		}
	}
	return false
}

package playtest

// weights draws a number with a chance in proportion to its weight. Changing
// a weight and drawing take a time that hardly grows with how many there are
// (a Fenwick tree).
type weights struct {
	of   []int64
	tree []int64 // tree[i-1] is the sum of the weights that end at i, 1-based
	sum  int64
}

// set gives i a weight; all before it that have none yet get 0.
func (w *weights) set(i int, v int64) {
	for len(w.of) <= i {
		w.of = append(w.of, 0)
		n := len(w.of)
		sum := int64(0)
		for j := n - 1; j > n-n&-n; j -= j & -j {
			sum += w.tree[j-1]
		}
		w.tree = append(w.tree, sum)
	}
	d := v - w.of[i]
	if d == 0 {
		return
	}
	w.of[i] = v
	w.sum += d
	for j := i + 1; j <= len(w.tree); j += j & -j {
		w.tree[j-1] += d
	}
}

// at returns the number that r falls on, for r from 0 to below sum.
func (w *weights) at(r int64) int {
	step := 1
	for step*2 <= len(w.tree) {
		step *= 2
	}
	i := 0
	for ; step > 0; step /= 2 {
		if i+step <= len(w.tree) && w.tree[i+step-1] <= r {
			i += step
			r -= w.tree[i-1]
		}
	}
	return i
}

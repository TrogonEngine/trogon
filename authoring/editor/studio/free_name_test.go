package studio

import (
	"strconv"
	"testing"
)

func TestCopiesCountOn(t *testing.T) {
	e := &studio{}
	for _, name := range []string{"Cube", "Cube 2", "Level -3", "Door 01"} {
		e.nodes = append(e.nodes, node{name: name})
	}
	free := e.freeNames()
	for _, c := range [][2]string{{"Cube 2", "Cube 3"}, {"Cube", "Cube 4"}, {"Cube 9", "Cube 9"}, {"Level -3", "Level -3 2"}, {"Door 01", "Door 01 2"}} {
		if got := free(c[0]); got != c[1] {
			t.Errorf("copy of %q is %q, want %q", c[0], got, c[1])
		}
	}
}

// Each copy goes on where the last one stopped, instead of trying all the
// names again that the others took. A tried name costs an allocation.
func TestManyFreeNamesInOneStep(t *testing.T) {
	const n = 1000
	for _, name := range []func(int) string{
		func(i int) string { return "Box " + strconv.Itoa(i+1) },
		func(i int) string { return "Box " + strconv.Itoa(n-i) },
		func(int) string { return "Tree" },
	} {
		e := &studio{}
		for i := range n {
			e.nodes = append(e.nodes, node{name: name(i)})
		}
		seen := map[string]bool{}
		if tried := testing.AllocsPerRun(1, func() {
			free := e.freeNames()
			clear(seen)
			for i := range n {
				seen[free(e.nodes[i].name)] = true
			}
		}); tried > 20*n {
			t.Errorf("%s: %v allocations for %d names", name(0), tried, n)
		}
		if len(seen) != n {
			t.Errorf("%s: %d different names, want %d", name(0), len(seen), n)
		}
	}
}

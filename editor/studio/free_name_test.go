package studio

import "testing"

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

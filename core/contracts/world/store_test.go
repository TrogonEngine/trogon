package world

import (
	"testing"
	"uuid"
)

type listedTypes [2]TypeSet

func (l *listedTypes) List(i int) (Entity, uuid.UUID, TypeSet) {
	return Entity{}, uuid.UUID{}, l[i]
}

func TestComponentReaderWordBoundaries(t *testing.T) {
	for _, n := range []int{1, 63, 64, 65, 128, 129, MaxTypeSet} {
		var rows listedTypes
		d := componentReader{types: &Types{list: make([]*ComponentType, n)}, lister: &rows}
		for j := range n {
			if j%3 != 2 {
				rows[0].Add(j)
			}
			if j%2 != 0 || j == 64 {
				d.stored.Add(j)
			}
		}
		d.entity(0)
		next, count := d.next(0), 0
		for j := range n {
			if j%3 != 2 && (j%2 != 0 || j == 64) {
				if next != j {
					t.Fatalf("%d types, next = %d, want %d", n, next, j)
				}
				next = d.next(j + 1)
				count++
			}
		}
		if next != n || d.count(Entity{}) != count {
			t.Fatalf("%d types, end = %d, count = %d, want %d", n, next, d.count(Entity{}), count)
		}
		d.entity(1)
		if d.next(0) != n || d.count(Entity{}) != 0 {
			t.Fatalf("%d types, empty row retained components", n)
		}
	}
}

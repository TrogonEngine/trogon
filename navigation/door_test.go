package nav

import (
	"strconv"
	"testing"
)

func TestUnchangedDoor(t *testing.T) {
	for _, side := range []int{128, 1024} {
		t.Run(strconv.Itoa(side), func(t *testing.T) {
			shut, open := Cell{1, 1}, Cell{2, 1}
			g, err := Bake(side, side, 0, []Rect{{shut, shut}})
			if err != nil {
				t.Fatal(err)
			}
			for _, update := range []struct {
				cells []Cell
				open  bool
			}{{nil, true}, {[]Cell{open}, true}, {[]Cell{shut}, false}} {
				next, err := g.WithDoor(10, update.cells, update.open)
				if err != nil {
					t.Fatal(err)
				}
				if &next.blocked[0] != &g.blocked[0] || next.regions != g.regions || next.blocks != g.blocks {
					t.Errorf("unchanged door %v copied cells or rebuilt labels", update.cells)
				}
				if _, err := next.WithDoor(9, nil, true); err == nil {
					t.Error("accepted stale tick after unchanged door")
				}
			}
			if got, err := g.WithDoor(1, []Cell{shut, {side, 0}}, true); err == nil || got.tick != g.tick || got.Open(shut) {
				t.Error("invalid door update must fail without changing the grid")
			}
			next, err := g.WithDoor(1, []Cell{open, shut}, true)
			if err != nil || !next.Open(shut) || g.Open(shut) {
				t.Error("mixed door update must open the second cell only in the new grid")
			}
		})
	}
}

func BenchmarkUnchangedDoor(b *testing.B) {
	for _, side := range []int{128, 1024} {
		b.Run(strconv.Itoa(side), func(b *testing.B) {
			g, err := Bake(side, side, 0, nil)
			if err != nil {
				b.Fatal(err)
			}
			door := []Cell{{1, 1}, {2, 1}}
			b.ReportAllocs()
			for b.Loop() {
				g, err = g.WithDoor(g.tick+1, door, true)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

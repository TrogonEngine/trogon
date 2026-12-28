package nav

import "testing"

func TestClosestTiesAcrossGridSizes(t *testing.T) {
	goal := Cell{3, 3}
	small, err := Bake(4, 4, 0, []Rect{{goal, goal}})
	if err != nil {
		t.Fatal(err)
	}
	large := room(&small, 513, 513, Cell{})
	// The two neighbours of the blocked corner are equally close to it.
	// A cheap link makes the search expand the losing candidate first.
	for _, tc := range []struct {
		name               string
		start, first, want Cell
	}{
		{"nearer start", Cell{0, 3}, Cell{3, 2}, Cell{2, 3}},
		{"row major", Cell{0, 0}, Cell{2, 3}, Cell{3, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, grid := range []Grid{small, large} {
				g, err := grid.WithLinks([]Link{{From: tc.start, To: tc.first, Cost: .5}})
				if err != nil {
					t.Fatal(err)
				}
				p := g.Find(tc.start, goal)
				if !p.Partial || p.Failure.Reason != GoalBlocked || len(p.Cells) == 0 || p.Cells[len(p.Cells)-1] != tc.want {
					t.Errorf("width %d: %+v, want partial path ending at %v", g.width, p, tc.want)
				}
			}
		})
	}
}

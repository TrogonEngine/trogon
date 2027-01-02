package nav_test

import (
	"math"
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func TestClosedSinceWalkOrder(t *testing.T) {
	wall := cell{X: 1}
	before := must(nav.Bake(7, 1, 0, []nav.Rect{{Min: wall, Max: wall}}))
	left, right := cell{X: 3}, cell{X: 5}
	after := must(before.WithDoor(9, []cell{right, left}, false))
	a, b := nav.Point{}, nav.Point{X: 6}
	for _, tc := range []struct {
		from, to nav.Point
		want     cell
	}{
		{a, b, left}, // The old wall separates the start from the doors.
		{b, a, right},
		{left.Center(), b, left},
		{a, left.Center(), left},
		{right.Center(), right.Center(), right},
	} {
		want := nav.DoorBlock{Tick: 9, Cell: tc.want, Region: cell{X: 2}}
		if got, ok := after.ClosedSince(before, tc.from, tc.to); !ok || got != want {
			t.Errorf("%v to %v: got %+v, %t, want %+v", tc.from, tc.to, got, ok, want)
		}
	}
}

func TestClosedSinceCorner(t *testing.T) {
	before := must(nav.Bake(2, 2, 0, nil))
	x, z := cell{X: 1}, cell{Z: 1}
	oldX := must(before.WithDoor(1, []cell{x}, false))
	after := must(before.WithDoor(1, []cell{z, x}, false))
	a, b := nav.Point{}, nav.Point{X: 1, Z: 1}
	for _, tc := range []struct {
		previous nav.Grid
		from, to nav.Point
		want     cell
	}{
		{before, a, b, x}, // At a tie, take the X neighbour in the direction of travel.
		{before, b, a, z},
		{oldX, a, b, z},                  // Only Z is newly blocked.
		{before, nav.Point{Z: .1}, b, z}, // Same endpoint cells, but crosses Z first.
	} {
		if got, ok := after.ClosedSince(tc.previous, tc.from, tc.to); !ok || got.Cell != tc.want {
			t.Errorf("%v to %v: got %+v, %t, want %v", tc.from, tc.to, got, ok, tc.want)
		}
	}
}

func TestClosedSinceCornerRounding(t *testing.T) {
	before := must(nav.Bake(3, 3, 0, nil))
	door := cell{X: 1}
	after := must(before.WithDoor(1, []cell{door}, false))
	// The line crosses X first, just far enough from the corner that
	// adding the tolerance and subtracting the crossing times disagree.
	a, b := nav.Point{}, nav.Point{X: 2, Z: 1.9999999919999998}
	if after.ClearLine(a, b) {
		t.Errorf("ClearLine skipped the closed door at %v", door)
	}
	if got, ok := after.ClosedSince(before, a, b); !ok || got.Cell != door {
		t.Errorf("ClosedSince got %+v, %t, want door at %v", got, ok, door)
	}
}

func TestClosedSinceNoHit(t *testing.T) {
	open := must(nav.Bake(3, 1, 0, nil))
	door := []cell{{X: 1}}
	closed := must(open.WithDoor(1, door, false))
	reopened := must(closed.WithDoor(2, door, true))
	a, b := nav.Point{}, nav.Point{X: 2}
	for _, tc := range []struct {
		name          string
		before, after nav.Grid
		from, to      nav.Point
	}{
		{"already closed", closed, closed, a, b},
		{"opened", closed, reopened, a, b},
		{"reversed ticks", reopened, closed, a, b},
		{"different dimensions", must(nav.Bake(4, 1, 0, nil)), closed, a, b},
		{"invalid start", open, closed, nav.Point{X: math.NaN()}, b},
		{"off-grid end", open, closed, a, nav.Point{X: 3}},
	} {
		if got, ok := tc.after.ClosedSince(tc.before, tc.from, tc.to); ok || got != (nav.DoorBlock{}) {
			t.Errorf("%s: got %+v, %t", tc.name, got, ok)
		}
	}
}

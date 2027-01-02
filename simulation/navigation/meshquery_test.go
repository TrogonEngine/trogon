package nav_test

import (
	"fmt"
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// A query that served a small mesh gives what a new one gives on a mesh
// that needs more memory for its polygons or its tiles, but not for both.
func TestMeshQueryGrows(t *testing.T) {
	cfg := meshConfig(48)
	open := bake(t, cfg, floor(48))
	crowded := append(crates(4, 36), floor(48))
	busy := bake(t, cfg, crowded...)
	wide := meshConfig(96)
	large := bake(t, wide, floor(96))
	if x, z := open.Tiles(); x*z != 64 || busy.Polys() <= large.Polys() {
		t.Fatalf("the meshes do not grow one at a time: %d by %d tiles, %d and %d polygons", x, z, busy.Polys(), large.Polys())
	}
	find := func(q *nav.MeshQuery, m nav.Mesh, start, goal vec) string {
		p := q.Find(m, start, goal)
		return fmt.Sprint(p.Points, p.Polys, p.Cost, p.Reason)
	}

	t.Run("tiles", func(t *testing.T) {
		for i := range 20 {
			var q nav.MeshQuery
			q.Find(busy, vec{X: 1, Z: 1}, vec{X: 46, Z: 46})
			start, goal := vec{X: 1 + float64(i), Z: 1}, vec{X: 94, Z: 94 - float64(i)}
			if got, want := find(&q, large, start, goal), find(&nav.MeshQuery{}, large, start, goal); got != want {
				t.Fatalf("path %d: %s, a new query finds %s", i, got, want)
			}
		}
	})
	t.Run("polygons", func(t *testing.T) {
		// The cache has to notice that a wall goes up on the way.
		q := nav.MeshQuery{Cache: nav.NewPathCache(4)}
		start, goal := vec{X: 1, Z: 43}, vec{X: 46, Z: 43}
		q.Find(open, start, goal)
		first := find(&q, busy, start, goal)
		wall := box(vec{X: 24, Y: 1, Z: 43}, vec{X: 0.3, Y: 1, Z: 3})
		blocked, err := busy.Rebake(append(crowded, wall), nav.Bounds{Min: vec{X: 23, Y: 0, Z: 39}, Max: vec{X: 25, Y: 2, Z: 47}})
		if err != nil {
			t.Fatal(err)
		}
		got, want := find(&q, blocked, start, goal), find(&nav.MeshQuery{}, blocked, start, goal)
		if want == first {
			t.Fatal("the wall is not in the way: the test proves nothing")
		}
		if got != want {
			t.Fatalf("%s, a new query finds %s", got, want)
		}
	})
}

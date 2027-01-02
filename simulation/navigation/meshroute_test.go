package nav_test

import (
	"math"
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// halls returns two 12.8 m halls side by side along Z. The wall between
// them is open where gaps lie, from and to along X.
func halls(gaps ...[2]float64) []nav.Solid {
	const size = 25.6
	solids := []nav.Solid{floor(size)}
	at := 0.0
	for _, g := range append(gaps, [2]float64{size, size}) {
		if g[0] > at {
			solids = append(solids, box(vec{X: (at + g[0]) / 2, Y: 1, Z: 12.8}, vec{X: (g[0] - at) / 2, Y: 1, Z: 0.1}))
		}
		at = g[1]
	}
	return solids
}

// hallMesh bakes halls in tiles of the default size, as wide as they are.
func hallMesh(t *testing.T, solids ...nav.Solid) nav.Mesh {
	t.Helper()
	cfg := meshConfig(25.6)
	cfg.TileSize = 0
	return bake(t, cfg, solids...)
}

// In a large room the polygons are as large, and the nearest door is that
// nearest to the agent, not to the middle of the polygon it stands on.
func TestMeshTakesTheNearDoor(t *testing.T) {
	near, far := [2]float64{1, 2.4}, [2]float64{7, 8.4}
	m := hallMesh(t, halls(near, far)...)
	one := hallMesh(t, halls(near)...)
	var q nav.MeshQuery
	for _, x := range []float64{1.5, 2.5, 3.5} {
		from, to := vec{X: x, Z: 11.5}, vec{X: x, Z: 14}
		want := pathLength(q.Find(one, from, to).Points)
		if p := q.Find(m, from, to); p.Partial || pathLength(p.Points) > want+0.1 {
			t.Errorf("from %v: %.1f m by %v, the near door is %.1f m", x, pathLength(p.Points), p.Points, want)
		}
	}
}

// A path that cannot reach its goal ends where the ground in reach is
// nearest to it.
func TestMeshPartialEndsNearest(t *testing.T) {
	// The far hall is shut off but for a doorway far away, and a cell in it
	// that nobody can enter holds the goal.
	solids := append(halls([2]float64{9, 11}),
		box(vec{X: 2.5, Y: 1, Z: 16}, vec{X: 2.5, Y: 1, Z: 0.1}), box(vec{X: 5, Y: 1, Z: 14.4}, vec{X: 0.1, Y: 1, Z: 1.7}))
	m := hallMesh(t, solids...)
	q := nav.MeshQuery{Cache: nav.NewPathCache(8)}
	for range 2 { // the second time from the cache
		for _, x := range []float64{1.5, 3, 3.3} {
			from, to := vec{X: x, Z: 11.5}, vec{X: x, Z: 14}
			p := q.Find(m, from, to)
			end := p.Points[len(p.Points)-1]
			if p.Reason != nav.Unreachable || math.Hypot(end.X-to.X, end.Z-to.Z) > 2 {
				t.Errorf("from %v: %v, ends at %v, %v is nearer", x, p.Reason, end, from)
			}
		}
	}
	if hits, _ := q.Cache.Stats(); hits != 3 {
		t.Errorf("%d hits, want 3", hits)
	}
}

// Forbidden is for a goal that lies beyond forbidden ground, not for one
// that no ground leads to.
func TestMeshForbiddenOnlyInTheWay(t *testing.T) {
	never, err := nav.NewProfile([]nav.AreaCost{{Kind: "swamp", Forbidden: true}})
	if err != nil {
		t.Fatal(err)
	}
	swamp := box(vec{X: 18, Y: -0.25, Z: 6}, vec{X: 2, Y: 0.25, Z: 6})
	swamp.Area = "swamp"
	room := box(vec{X: 8, Y: -0.25, Z: 6}, vec{X: 8, Y: 0.25, Z: 6})
	island := box(vec{X: 10, Y: -0.25, Z: 20}, vec{X: 4, Y: 0.25, Z: 4})
	beyond := box(vec{X: 22, Y: -0.25, Z: 6}, vec{X: 2, Y: 0.25, Z: 6})
	m := hallMesh(t, room, swamp, island, beyond)
	q := nav.MeshQuery{Profile: never}
	from := vec{X: 3, Z: 6}
	for _, c := range []struct {
		to   vec
		want nav.Reason
	}{{vec{X: 10, Z: 20}, nav.Unreachable}, {vec{X: 22, Z: 6}, nav.Forbidden}, {vec{X: 18, Z: 6}, nav.Forbidden}, {vec{X: 10, Z: 6}, nav.Complete}} {
		if p := q.Find(m, from, c.to); p.Reason != c.want {
			t.Errorf("to %v: %v, want %v", c.to, p.Reason, c.want)
		}
	}
	// A door that is shut leads nowhere, forbidden ground or not.
	door := withLinks(t, m, nav.MeshLink{Kind: "ferry", From: vec{X: 18, Z: 6}, To: vec{X: 10, Z: 20}, Cost: 9, Disabled: true})
	if p := q.Find(door, from, vec{X: 10, Z: 20}); p.Reason != nav.Unreachable {
		t.Errorf("by a shut ferry: %v", p.Reason)
	}
	if p := q.Find(setLink(t, door, 0, true), from, vec{X: 10, Z: 20}); p.Reason != nav.Forbidden {
		t.Errorf("by a ferry from forbidden ground: %v", p.Reason)
	}
}

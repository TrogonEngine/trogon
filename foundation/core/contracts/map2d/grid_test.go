package map2d

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestGrids(t *testing.T) {
	for _, g := range []Grid{Square, Isometric, Hexagonal} {
		m, err := New(7, 5, 1.5, Sheet{Tile: [2]int{16, 16}})
		if err != nil {
			t.Fatal(err)
		}
		m.Grid = g
		origin := [2]float32{-3, 8}
		lo, hi := mgl32.Vec2{99, 99}, mgl32.Vec2{-99, -99}
		for y := range m.Height {
			for x := range m.Width {
				p := Point{x, y}
				c, corners := m.Centre(p), m.Corners(nil, p)
				for i, v := range corners {
					lo = mgl32.Vec2{min(lo[0], v[0]), min(lo[1], v[1])}
					hi = mgl32.Vec2{max(hi[0], v[0]), max(hi[1], v[1])}
					// Just inside each corner and side is the cell itself, and
					// just outside is not.
					w := corners[(i+1)%len(corners)]
					for _, at := range []mgl32.Vec2{v, v.Add(w).Mul(.5)} {
						in, out := c.Add(at.Sub(c).Mul(.98)), c.Add(at.Sub(c).Mul(1.02))
						if q, ok := m.CellAt(origin, origin[0]+in[0], origin[1]+in[1]); q != p || !ok {
							t.Fatalf("grid %d: the inside of %v is %v", g, p, q)
						}
						if q, _ := m.CellAt(origin, origin[0]+out[0], origin[1]+out[1]); q == p {
							t.Fatalf("grid %d: the outside of %v is in it", g, p)
						}
					}
					if d := v.Sub(c); d[0]*(w.Sub(v)[1])-d[1]*(w.Sub(v)[0]) <= 0 {
						t.Fatalf("grid %d: corners of %v are clockwise", g, p)
					}
				}
				for _, q := range m.Neighbours(nil, p) {
					shared := 0
					for _, v := range m.Corners(nil, q) {
						if slices.ContainsFunc(corners, func(w mgl32.Vec2) bool { return v.Sub(w).Len() < 1e-3 }) {
							shared++
						}
					}
					if shared != 2 || !slices.Contains(m.Neighbours(nil, q), p) {
						t.Fatalf("grid %d: %v and %v share %d corners", g, p, q, shared)
					}
				}
			}
		}
		if w, h := m.Bounds(); lo.Len() > 1e-3 || hi.Sub(mgl32.Vec2{w, h}).Len() > 1e-3 {
			t.Errorf("grid %d: cells from %v to %v, bounds %v by %v", g, lo, hi, w, h)
		}
		want := 4
		if g == Hexagonal {
			want = 6
		}
		if n := len(m.Neighbours(nil, Point{3, 2})); n != want {
			t.Errorf("grid %d: %d neighbours", g, n)
		}
		data, err := m.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if back, err := Unmarshal(data); err != nil || !back.Equal(m) {
			t.Errorf("grid %d: %v from %s", g, err, data)
		}
	}
	if _, err := Unmarshal([]byte(`{"width":1,"height":1,"cell":1,"grid":"round","sheet":{"tile":[1,1]},"layers":[{"name":"a","runs":[1,-1]}]}`)); err == nil {
		t.Error("an unknown grid was read")
	}
	m := Tilemap{Width: 1, Height: 1, Cell: 1, Grid: 9}
	if m.Check() == nil {
		t.Error("an unknown grid passed")
	}
}

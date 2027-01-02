package flat

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// level returns a w by h map with one solid layer: ground whose height
// rolls along X, floating platforms, and noise, and a decoration layer
// over it that does not collide.
func level(t testing.TB, w, h int) *map2d.Tilemap {
	t.Helper()
	m, err := map2d.New(w, h, .5, map2d.Sheet{Tile: [2]int{16, 16}})
	if err != nil {
		t.Fatal(err)
	}
	m.Layers[0].Solid = true
	r := rand.New(rand.NewPCG(3, 4))
	cells := m.Edit(0)
	for x := range w {
		ground := h/4 + int(float64(h/8)*math.Sin(float64(x)/9))
		for y := range h {
			solid := y < ground || y%16 == 12 && x%24 < 14 || r.IntN(50) == 0
			if solid {
				cells[y*w+x] = 1
			}
		}
	}
	m.AddLayer("Grass")
	for x := range w {
		m.Set(1, map2d.Point{X: x, Y: h / 2}, 3)
	}
	return m
}

// covers checks that rects cover exactly the true cells of solid, once.
func covers(t *testing.T, rects []map2d.Rect, solid []bool, w, h int) {
	t.Helper()
	seen := make([]bool, w*h)
	for _, r := range rects {
		if r.W < 1 || r.H < 1 || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
			t.Fatalf("rectangle %+v out of the map", r)
		}
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				if !solid[y*w+x] || seen[y*w+x] {
					t.Fatalf("rectangle %+v covers cell %d,%d: solid %v, covered %v", r, x, y, solid[y*w+x], seen[y*w+x])
				}
				seen[y*w+x] = true
			}
		}
	}
	for i := range solid {
		if solid[i] && !seen[i] {
			t.Fatalf("cell %d,%d not covered", i%w, i/w)
		}
	}
	for i := 1; i < len(rects); i++ {
		if compareRect(rects[i-1], rects[i]) >= 0 {
			t.Fatalf("rectangles out of order: %+v then %+v", rects[i-1], rects[i])
		}
	}
}

func TestMergeTiles(t *testing.T) {
	grid := func(w, h int, f func(x, y int) bool) []bool {
		g := make([]bool, w*h)
		for i := range g {
			g[i] = f(i%w, i/w)
		}
		return g
	}
	for _, c := range []struct {
		name string
		w, h int
		f    func(x, y int) bool
		want int
	}{
		{"empty", 7, 5, func(x, y int) bool { return false }, 0},
		{"full", 512, 512, func(x, y int) bool { return true }, 1},
		{"floor", 64, 8, func(x, y int) bool { return y < 2 }, 1},
		{"checkers", 8, 8, func(x, y int) bool { return (x+y)%2 == 0 }, 32},
		{"L", 6, 6, func(x, y int) bool { return y == 0 || x == 0 }, 2},
		{"U", 5, 4, func(x, y int) bool { return y == 0 || x == 0 || x == 4 }, 3},
		{"columns", 9, 4, func(x, y int) bool { return x%2 == 0 }, 5},
	} {
		solid := grid(c.w, c.h, c.f)
		want := grid(c.w, c.h, c.f)
		rects := map2d.Merge(nil, solid, c.w, c.h)
		if len(rects) != c.want {
			t.Errorf("%s: %d rectangles, want %d: %v", c.name, len(rects), c.want, rects)
		}
		covers(t, rects, want, c.w, c.h)
		for i := range solid {
			if solid[i] {
				t.Fatalf("%s: cell %d left in solid", c.name, i)
			}
		}
	}
	// Random grids: exact cover, and far fewer boxes than cells.
	r := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		w, h := 1+r.IntN(40), 1+r.IntN(40)
		p := r.Float64()
		solid := grid(w, h, func(x, y int) bool { return r.Float64() < p })
		want := append([]bool(nil), solid...)
		covers(t, map2d.Merge(nil, solid, w, h), want, w, h)
	}
	m := level(t, 512, 512)
	solid := m.Solid(nil)
	n := 0
	for _, s := range solid {
		if s {
			n++
		}
	}
	rects := map2d.Merge(nil, append([]bool(nil), solid...), 512, 512)
	covers(t, rects, solid, 512, 512)
	if len(rects)*8 > n {
		t.Errorf("512 by 512 level: %d boxes for %d solid cells", len(rects), n)
	}
	t.Logf("512 by 512 level: %d boxes for %d solid cells", len(rects), n)
}

func TestTilesSync(t *testing.T) {
	m, err := map2d.New(8, 6, .5, map2d.Sheet{Tile: [2]int{16, 16}})
	if err != nil {
		t.Fatal(err)
	}
	m.Layers[0].Solid = true
	for x := range 8 {
		m.Set(0, map2d.Point{X: x}, 0)
	}
	for y := range 4 {
		m.Set(0, map2d.Point{X: 7, Y: y}, 0)
	}
	s := space(t, rect(1, -10, -10, -9, -9))
	tl := &Tiles{ID: id(500)}
	tl.Collider.Layer = 4
	origin := v2{2, 1}
	sync := func(want bool) {
		t.Helper()
		changed, err := tl.Sync(s, m, origin)
		if err != nil {
			t.Fatal(err)
		}
		if changed != want {
			t.Errorf("changed %v, want %v", changed, want)
		}
		covers(t, tl.Rects(), m.Solid(nil), m.Width, m.Height)
		if s.Len() != 1+tl.Len() {
			t.Errorf("space has %d colliders for %d boxes", s.Len(), tl.Len())
		}
	}
	sync(true)
	if tl.Len() != 2 {
		t.Fatalf("%d boxes: %v", tl.Len(), tl.Rects())
	}
	// The floor is one box: 4 m wide, 0.5 m high, on layer 4.
	c, ok := s.Collider(tl.boxID(map2d.Rect{X: 0, Y: 0, W: 8, H: 1}))
	if !ok || c.Position != (v2{4, 1.25}) || c.Layer != 4 || c.Motion != Static {
		t.Fatalf("floor %+v %v", c, ok)
	}
	if hit, ok := s.RayCast(v2{3, 5}, v2{0, -1}, 10, 4); !ok || !near(hit.Point[1], 1.5, 1e-5) {
		t.Errorf("down on the floor: %+v %v", hit, ok)
	}
	sync(false)
	// One more tile on the wall: only the wall changes.
	floor := tl.boxID(map2d.Rect{X: 0, Y: 0, W: 8, H: 1})
	m.Set(0, map2d.Point{X: 7, Y: 4}, 0)
	sync(true)
	if _, ok := s.Collider(floor); !ok || tl.Len() != 2 || tl.Rects()[1] != (map2d.Rect{X: 7, Y: 1, W: 1, H: 4}) {
		t.Errorf("after the wall grew: %v", tl.Rects())
	}
	// A hole in the floor splits it.
	m.Set(0, map2d.Point{X: 3}, map2d.Empty)
	sync(true)
	if tl.Len() != 3 {
		t.Errorf("after the hole: %v", tl.Rects())
	}
	if _, ok := s.RayCast(v2{3.75, 5}, v2{0, -1}, 3.6, 4); ok {
		t.Error("the hole is still solid")
	}
	// A tile on a layer that is not solid changes nothing; Touch alone
	// rebuilds nothing either.
	m.AddLayer("Decor")
	m.Set(1, map2d.Point{X: 2, Y: 3}, 5)
	sync(false)
	m.Touch()
	sync(false)
	// Moving the map moves every box.
	origin = v2{-2, 1}
	sync(true)
	if hit, ok := s.RayCast(v2{-1, 5}, v2{0, -1}, 10, 4); !ok || !near(hit.Point[1], 1.5, 1e-5) {
		t.Errorf("down on the moved floor: %+v %v", hit, ok)
	}
	// So does another layer setting.
	tl.Collider.OneWay = true
	sync(true)
	if c, _ := s.Collider(tl.boxID(tl.Rects()[0])); !c.OneWay {
		t.Error("the floor is not one-way")
	}
	// Hiding the solid layer removes every box, a nil map too.
	m.Layers[0].Hidden = true
	m.Touch()
	sync(true)
	if tl.Len() != 0 {
		t.Errorf("hidden: %d boxes", tl.Len())
	}
	m.Layers[0].Hidden = false
	m.Touch()
	sync(true)
	if changed, err := tl.Sync(s, nil, origin); err != nil || !changed || s.Len() != 1 || tl.Len() != 0 {
		t.Errorf("nil map: %v %v, %d colliders", changed, err, s.Len())
	}
	if changed, _ := tl.Sync(s, nil, origin); changed {
		t.Error("nil map twice")
	}
	// A broken map is refused.
	m.Cell = 0
	if _, err := tl.Sync(s, m, origin); err == nil {
		t.Error("synced a map without a cell size")
	}
}

// A box the space refuses leaves none of the map's boxes behind.
func TestTilesSyncError(t *testing.T) {
	m := level(t, 32, 16)
	tl := &Tiles{ID: id(600)}
	rects := map2d.Merge(nil, m.Solid(nil), 32, 16)
	s := space(t, with(1, Circle(1), v2{-50, -50}))
	if _, err := tl.Sync(s, m, v2{}); err != nil {
		t.Fatal(err)
	}
	// A wall on top of everything, then a stranger takes the ID of a box
	// the change adds.
	for y := range 16 {
		m.Set(0, map2d.Point{X: 31, Y: y}, 1)
	}
	after := map2d.Merge(nil, m.Solid(nil), 32, 16)
	var taken map2d.Rect
	for _, r := range after {
		if !slices.Contains(rects, r) {
			taken = r
		}
	}
	if taken.W == 0 {
		t.Fatalf("no new box among %v (before %d)", after, len(rects))
	}
	if err := s.Add(with(2, Circle(1), v2{-60, -60}, func(c *Collider) { c.ID = tl.boxID(taken) })); err != nil {
		t.Fatal(err)
	}
	if _, err := tl.Sync(s, m, v2{}); err == nil {
		t.Fatal("no error for a taken ID")
	}
	if s.Len() != 2 || tl.Len() != 0 {
		t.Errorf("%d colliders and %d boxes after the error", s.Len(), tl.Len())
	}
	s.Remove(tl.boxID(taken))
	if _, err := tl.Sync(s, m, v2{}); err != nil || s.Len() != 1+len(after) {
		t.Errorf("again: %v, %d colliders", err, s.Len())
	}
}

// A crate dropped on a tile floor comes to rest on it, and falls through
// the hole when one opens under it.
func TestTilesBodyRests(t *testing.T) {
	m, err := map2d.New(40, 10, 1, map2d.Sheet{Tile: [2]int{16, 16}})
	if err != nil {
		t.Fatal(err)
	}
	m.Layers[0].Solid = true
	for x := range 40 {
		for y := range 2 {
			m.Set(0, map2d.Point{X: x, Y: y}, 0)
		}
	}
	s := yard(t, nil, crate(1, v2{0.3, 6}, func(b *Body) { b.CanSleep = true }))
	tl := &Tiles{ID: id(700)}
	if _, err := tl.Sync(s, m, v2{-20, -2}); err != nil {
		t.Fatal(err)
	}
	if tl.Len() != 1 {
		t.Fatalf("the floor is %d boxes", tl.Len())
	}
	for range 240 {
		step(t, s)
	}
	b := get(t, s, 1)
	if !nearV(b.Position, v2{0.3, 0.5}, .02) || !b.Sleeping {
		t.Fatalf("crate at %v, asleep %v", b.Position, b.Sleeping)
	}
	// Dig a hole under it: the rebuild wakes it and it drops in.
	for y := range 2 {
		for x := 19; x <= 21; x++ {
			m.Set(0, map2d.Point{X: x, Y: y}, map2d.Empty)
		}
	}
	if changed, err := tl.Sync(s, m, v2{-20, -2}); err != nil || !changed {
		t.Fatal(changed, err)
	}
	for range 60 {
		step(t, s)
	}
	if b := get(t, s, 1); b.Position[1] > -1 {
		t.Errorf("crate did not fall through the hole: %v", b.Position)
	}
}

// The same map gives the same space, whether it was built once or edited
// into shape: the boxes, and a body that falls on them, bit for bit.
func TestTilesDeterminism(t *testing.T) {
	run := func(edits bool) (Body, []map2d.Rect) {
		m := level(t, 64, 48)
		s := yard(t, nil, crate(1, v2{10.2, 22}, shaped(Circle(.4))))
		tl := &Tiles{ID: id(800)}
		if edits {
			if _, err := tl.Sync(s, m, v2{}); err != nil {
				t.Fatal(err)
			}
			r := rand.New(rand.NewPCG(5, 6))
			for range 30 {
				for range 20 {
					m.Set(0, map2d.Point{X: r.IntN(64), Y: r.IntN(48)}, map2d.Tile(r.IntN(2)-1))
				}
				if _, err := tl.Sync(s, m, v2{}); err != nil {
					t.Fatal(err)
				}
			}
			// Back to the level, edited cell by cell.
			want := level(t, 64, 48)
			for y := range 48 {
				for x := range 64 {
					p := map2d.Point{X: x, Y: y}
					m.Set(0, p, want.At(0, p))
				}
			}
		}
		if _, err := tl.Sync(s, m, v2{}); err != nil {
			t.Fatal(err)
		}
		for range 180 {
			step(t, s)
		}
		return get(t, s, 1), tl.Rects()
	}
	once, rectsOnce := run(false)
	edited, rectsEdited := run(true)
	if once != edited {
		t.Errorf("built once %+v, edited %+v", once, edited)
	}
	if len(rectsOnce) != len(rectsEdited) {
		t.Fatalf("%d and %d boxes", len(rectsOnce), len(rectsEdited))
	}
	for i := range rectsOnce {
		if rectsOnce[i] != rectsEdited[i] {
			t.Fatalf("box %d: %+v and %+v", i, rectsOnce[i], rectsEdited[i])
		}
	}
	if once.Position[1] > 21 {
		t.Errorf("the ball did not fall: %+v", once)
	}
}

func TestTilesClone(t *testing.T) {
	m := level(t, 32, 16)
	for x := range 32 {
		m.Set(0, map2d.Point{X: x, Y: 15}, map2d.Empty)
		m.Set(0, map2d.Point{X: x, Y: 14}, map2d.Empty)
	}
	s := space(t)
	tl := &Tiles{ID: id(900)}
	if _, err := tl.Sync(s, m, v2{}); err != nil {
		t.Fatal(err)
	}
	s2, tl2 := s.Clone(), tl.Clone()
	m.Set(0, map2d.Point{X: 0, Y: 15}, 1)
	if _, err := tl2.Sync(s2, m, v2{}); err != nil {
		t.Fatal(err)
	}
	if s2.Len() != tl2.Len() || s.Len() != tl.Len() || tl.Len() == tl2.Len() {
		t.Errorf("clone: %d/%d and %d/%d", s.Len(), tl.Len(), s2.Len(), tl2.Len())
	}
	tl.Remove(s)
	if s.Len() != 0 || s2.Len() != tl2.Len() {
		t.Errorf("remove from the original: %d and %d", s.Len(), s2.Len())
	}
}

// BenchmarkTileColliders builds the colliders of a 512 by 512 level: one
// box per solid cell, as without Tiles, then merged by Tiles, from an
// empty space and after one cell changed.
func BenchmarkTileColliders(b *testing.B) {
	m := level(b, 512, 512)
	b.Run("cells", func(b *testing.B) {
		solid := m.Solid(nil)
		b.ReportAllocs()
		for b.Loop() {
			s := &Space{}
			n := 0
			for i, on := range solid {
				if !on {
					continue
				}
				n++
				x, y := float32(i%512)*.5, float32(i/512)*.5
				if err := s.Add(rect(n, x, y, x+.5, y+.5)); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(s.Len()), "boxes")
		}
	})
	b.Run("merged", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s, tl := &Space{}, &Tiles{ID: id(1)}
			if _, err := tl.Sync(s, m, v2{}); err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(s.Len()), "boxes")
		}
	})
	b.Run("edit", func(b *testing.B) {
		s, tl := &Space{}, &Tiles{ID: id(1)}
		if _, err := tl.Sync(s, m, v2{}); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			p := map2d.Point{X: i * 7 % 512, Y: 200 + i%100}
			t := map2d.Empty
			if m.At(0, p) == map2d.Empty {
				t = 1
			}
			m.Set(0, p, t)
			if _, err := tl.Sync(s, m, v2{}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// Diamonds and hexagons collide along their own sides.
func TestTilesOtherGrids(t *testing.T) {
	for _, g := range []map2d.Grid{map2d.Isometric, map2d.Hexagonal} {
		m, err := map2d.New(6, 6, 2, map2d.Sheet{Tile: [2]int{16, 16}})
		if err != nil {
			t.Fatal(err)
		}
		m.Grid, m.Layers[0].Solid = g, true
		for _, p := range []map2d.Point{{X: 1, Y: 1}, {X: 2, Y: 1}, {X: 3, Y: 1}, {X: 4, Y: 4}} {
			m.Set(0, p, 0)
		}
		var s Space
		tl := Tiles{ID: uuid.UUID{7}}
		origin := mgl32.Vec2{-4, 3}
		if _, err := tl.Sync(&s, m, origin); err != nil {
			t.Fatal(err)
		}
		if want := map[map2d.Grid]int{map2d.Isometric: 2, map2d.Hexagonal: 4}[g]; tl.Len() != want {
			t.Errorf("grid %d: %d shapes, want %d", g, tl.Len(), want)
		}
		for y := range m.Height {
			for x := range m.Width {
				p := map2d.Point{X: x, Y: y}
				c := m.Centre(p)
				hit := len(s.Overlap(Circle(.01), origin.Add(c), 0, physics.Filter{Mask: physics.AllLayers}, nil)) > 0
				if hit != (m.At(0, p) >= 0) {
					t.Errorf("grid %d: cell %v solid %v", g, p, hit)
				}
			}
		}
		// A change of the grid moves the shapes.
		m.Grid = map2d.Square
		m.Touch()
		if changed, err := tl.Sync(&s, m, origin); err != nil || !changed || tl.Len() != 2 {
			t.Errorf("back to squares: %v, %v, %d", changed, err, tl.Len())
		}
	}
}

package tilemap

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/foundation/core/store"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// got returns v once t has checked err: got(f())(t).
func got[T any](v T, err error) func(testing.TB) T {
	return func(t testing.TB) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newMap(t testing.TB, w, h int) *Map {
	t.Helper()
	return got(New(w, h, 1, Sheet{Tile: [2]int{16, 16}}))(t)
}

// cells lists the painted cells of layer l in row order.
func cells(m *Map, l int) map[Point]Tile {
	out := map[Point]Tile{}
	for y := range m.Height {
		for x, t := range m.Row(l, y) {
			if t != Empty {
				out[Point{X: x, Y: y}] = t
			}
		}
	}
	return out
}

func TestSheetSlice(t *testing.T) {
	// Three 16 by 8 tiles across and two down, a 2 pixel margin around the
	// grid and 1 pixel between tiles, plus 3 pixels too few for a fourth.
	s := Sheet{Tile: [2]int{16, 8}, Margin: 2, Spacing: 1}
	b := image.Rect(10, 20, 10+2+3*16+2*1+2+3, 20+2+2*8+1+2)
	if c, r := s.Grid(b.Size()); c != 3 || r != 2 {
		t.Fatal("grid", c, r)
	}
	rects := s.Slice(b)
	want := []image.Rectangle{
		image.Rect(12, 22, 28, 30), image.Rect(29, 22, 45, 30), image.Rect(46, 22, 62, 30),
		image.Rect(12, 31, 28, 39), image.Rect(29, 31, 45, 39), image.Rect(46, 31, 62, 39),
	}
	if !slices.Equal(rects, want) {
		t.Fatal(rects)
	}
	for _, r := range rects {
		if !r.In(b) {
			t.Fatal("tile outside the image", r)
		}
	}
	// No spacing or margin: tiles touch, a partial tile is left out.
	if rects := (Sheet{Tile: [2]int{4, 4}}).Slice(image.Rect(0, 0, 10, 4)); !slices.Equal(rects, []image.Rectangle{image.Rect(0, 0, 4, 4), image.Rect(4, 0, 8, 4)}) {
		t.Fatal(rects)
	}
	for _, s := range []Sheet{{}, {Tile: [2]int{4, 0}}, {Tile: [2]int{4, 4}, Margin: 3}, {Tile: [2]int{4, 4}, Spacing: -1}} {
		if rects := s.Slice(image.Rect(0, 0, 8, 8)); len(rects) != 0 {
			t.Fatal(s, rects)
		}
	}
}

func TestStroke(t *testing.T) {
	m := newMap(t, 8, 6)
	// A stroke is the lines between pointer samples: one sample per cell
	// apart or a jump across the map leave no gaps.
	samples := []Point{{X: -2, Y: 0}, {X: 3, Y: 0}, {X: 6, Y: 3}, {X: 6, Y: 3}, {X: 6, Y: 9}}
	for i := 1; i < len(samples); i++ {
		m.Line(0, samples[i-1], samples[i], 5)
	}
	want := map[Point]Tile{}
	for x := range 4 {
		want[Point{X: x, Y: 0}] = 5
	}
	for _, p := range []Point{{X: 4, Y: 1}, {X: 5, Y: 2}, {X: 6, Y: 3}, {X: 6, Y: 4}, {X: 6, Y: 5}} {
		want[p] = 5
	}
	if painted := cells(m, 0); !mapsEqual(painted, want) {
		t.Fatal(painted)
	}
	// Erasing is painting Empty.
	if n := m.Line(0, Point{X: 0, Y: 0}, Point{X: 7, Y: 0}, Empty); n != 4 {
		t.Fatal("erased", n)
	}
	if m.At(0, Point{X: 2, Y: 0}) != Empty || m.At(0, Point{X: 6, Y: 5}) != 5 || m.Count(0) != 5 {
		t.Fatal(cells(m, 0))
	}
	if m.Set(3, Point{X: 0, Y: 0}, 1) != 0 || m.Set(0, Point{X: 8, Y: 0}, 1) != 0 || m.At(0, Point{X: -1, Y: 0}) != Empty {
		t.Fatal("outside")
	}
}

func mapsEqual(a, b map[Point]Tile) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestRect(t *testing.T) {
	m := newMap(t, 6, 4)
	if n := m.Rect(0, Point{X: 4, Y: 5}, Point{X: -3, Y: 2}, 7); n != 10 {
		t.Fatal("filled", n)
	}
	for y := range 4 {
		for x := range 6 {
			want := Empty
			if y >= 2 && x <= 4 {
				want = 7
			}
			if m.At(0, Point{X: x, Y: y}) != want {
				t.Fatal(x, y, m.At(0, Point{X: x, Y: y}))
			}
		}
	}
	if n := m.Rect(0, Point{X: 0, Y: 2}, Point{X: 4, Y: 3}, 7); n != 0 {
		t.Fatal("unchanged rect counted", n)
	}
	if n := m.Rect(0, Point{X: 9, Y: 9}, Point{X: 12, Y: 12}, 1); n != 0 {
		t.Fatal("off the map", n)
	}
}

func TestFlood(t *testing.T) {
	m := newMap(t, 7, 5)
	// A wall of tile 1 splits the map at X 3, with a door at Y 4.
	m.Rect(0, Point{X: 3, Y: 0}, Point{X: 3, Y: 3}, 1)
	if n := m.Flood(0, Point{X: 0, Y: 0}, 2); n != 3*5+1+3*5 {
		t.Fatal("through the door", n)
	}
	m.Set(0, Point{X: 3, Y: 4}, 1)
	if n := m.Flood(0, Point{X: 6, Y: 4}, 3); n != 15 {
		t.Fatal("closed door", n)
	}
	if m.At(0, Point{X: 0, Y: 0}) != 2 || m.At(0, Point{X: 6, Y: 0}) != 3 || m.At(0, Point{X: 3, Y: 2}) != 1 {
		t.Fatal(cells(m, 0))
	}
	// Diagonal neighbours do not join.
	d := newMap(t, 3, 3)
	d.Set(0, Point{X: 1, Y: 0}, 9)
	d.Set(0, Point{X: 0, Y: 1}, 9)
	if n := d.Flood(0, Point{X: 0, Y: 0}, 4); n != 1 {
		t.Fatal("diagonal", n)
	}
	if d.Flood(0, Point{X: 0, Y: 0}, 4) != 0 || d.Flood(0, Point{X: 5, Y: 5}, 4) != 0 || d.Flood(2, Point{X: 0, Y: 0}, 1) != 0 {
		t.Fatal("no-op fills changed cells")
	}
	// On hexagons one of the two does, by a side.
	h := newMap(t, 3, 3)
	h.Grid = map2d.Hexagonal
	h.Rect(0, Point{X: 0, Y: 0}, Point{X: 2, Y: 2}, 9)
	for _, p := range []Point{{X: 1, Y: 0}, {X: 0, Y: 1}, {X: 1, Y: 2}} {
		h.Set(0, p, 5)
	}
	if n := h.Flood(0, Point{X: 1, Y: 0}, 4); n != 3 {
		t.Fatal("hexagons", n)
	}
	// A serpentine on the largest map is one region of every other row:
	// a recursive fill would go as deep as it is long.
	big := newMap(t, MaxSide, MaxSide)
	for y := 1; y < MaxSide; y += 2 {
		gap := 0
		if y%4 == 1 {
			gap = MaxSide - 1
		}
		big.Rect(0, Point{X: 0, Y: y}, Point{X: MaxSide - 1, Y: y}, 1)
		big.Set(0, Point{X: gap, Y: y}, Empty)
	}
	walls := MaxSide / 2 * (MaxSide - 1)
	if n := big.Flood(0, Point{X: 0, Y: 0}, 2); n != MaxSide*MaxSide-walls {
		t.Fatal("serpentine", n)
	}
}

func TestPick(t *testing.T) {
	m := newMap(t, 4, 4)
	top := m.AddLayer("Detail")
	m.Set(0, Point{X: 1, Y: 1}, 3)
	m.Set(top, Point{X: 1, Y: 1}, 8)
	m.Set(0, Point{X: 2, Y: 2}, 4)
	if l, tile := m.Pick(0, Point{X: 1, Y: 1}); l != 0 || tile != 3 {
		t.Fatal(l, tile)
	}
	if l, tile := m.Pick(top, Point{X: 2, Y: 2}); l != 0 || tile != 4 {
		t.Fatal("from below", l, tile)
	}
	if l, tile := m.Pick(0, Point{X: 3, Y: 3}); l != 0 || tile != Empty {
		t.Fatal("empty", l, tile)
	}
	m.Layers[0].Hidden = true
	if l, tile := m.Pick(top, Point{X: 2, Y: 2}); l != top || tile != Empty {
		t.Fatal("hidden layer picked", l, tile)
	}
}

func TestLayersAndResize(t *testing.T) {
	m := newMap(t, 3, 2)
	for i := 1; i < MaxLayers; i++ {
		if m.AddLayer(fmt.Sprint(i)) != i {
			t.Fatal("add", i)
		}
	}
	if m.AddLayer("too many") != -1 || len(m.Layers) != MaxLayers {
		t.Fatal("layer limit")
	}
	for len(m.Layers) > 1 {
		if !m.RemoveLayer(len(m.Layers) - 1) {
			t.Fatal("remove")
		}
	}
	if m.RemoveLayer(0) || m.RemoveLayer(4) {
		t.Fatal("removed the last layer")
	}
	m.Set(0, Point{X: 0, Y: 0}, 1)
	m.Set(0, Point{X: 2, Y: 1}, 2)
	check(t, m.Resize(4, 1))
	if m.At(0, Point{X: 0, Y: 0}) != 1 || m.At(0, Point{X: 3, Y: 0}) != Empty || m.Count(0) != 1 {
		t.Fatal(cells(m, 0))
	}
	check(t, m.Resize(2, 3))
	if m.At(0, Point{X: 0, Y: 0}) != 1 || m.Count(0) != 1 || len(m.Row(0, 2)) != 2 {
		t.Fatal(cells(m, 0))
	}
	if m.Resize(0, 3) == nil || m.Resize(MaxSide+1, 1) == nil || m.Width != 2 {
		t.Fatal("bad size")
	}
	if p, ok := m.CellAt([2]float32{-1, 2}, -.5, 2.99); !ok || p != (Point{X: 0, Y: 0}) {
		t.Fatal(p, ok)
	}
	if p, ok := m.CellAt([2]float32{-1, 2}, -1.01, 2); ok || p != (Point{X: -1, Y: 0}) {
		t.Fatal(p, ok)
	}
}

func TestMarshal(t *testing.T) {
	id := assets.NewGUID()
	m := got(New(5, 3, .5, Sheet{Texture: id, Tile: [2]int{8, 8}, Margin: 1, Spacing: 2}))(t)
	m.AddLayer("Detail")
	m.Layers[1].Hidden = true
	m.Rect(0, Point{X: 0, Y: 0}, Point{X: 4, Y: 0}, 2)
	m.Set(1, Point{X: 4, Y: 2}, MaxTile)
	data := got(m.Marshal())(t)
	if !bytes.Contains(data, []byte(id.String())) || !bytes.Contains(data, []byte(`"runs":[5,2,10,-1]`)) {
		t.Fatal(string(data))
	}
	back := got(Unmarshal(data))(t)
	if !back.Equal(m) || !back.Clone().Equal(m) {
		t.Fatal("round trip", string(data))
	}
	clone := m.Clone()
	clone.Set(0, Point{X: 0, Y: 0}, 3)
	if m.At(0, Point{X: 0, Y: 0}) != 2 || m.Equal(clone) {
		t.Fatal("clone shares cells")
	}
	for _, bad := range []string{
		`{`,
		`{"width":0,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[0,-1]}]}`,
		`{"width":2048,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[2048,-1]}]}`,
		`{"width":1,"height":1,"cell":0,"sheet":{"tile":[1,1]},"layers":[{"runs":[1,-1]}]}`,
		`{"width":1,"height":1,"cell":1,"sheet":{"tile":[1,99999]},"layers":[{"runs":[1,-1]}]}`,
		`{"width":1,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[]}`,
		`{"width":2,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[1,-1]}]}`,
		`{"width":2,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[1,-1,2,0]}]}`,
		`{"width":2,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[2,-2]}]}`,
		`{"width":2,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[2]}]}`,
		`{"width":1,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[1,16777216]}]}`,
		`{"width":1,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[{"runs":[-1,0,2,0]}]}`,
		`{"width":1,"height":1,"cell":1,"sheet":{"tile":[1,1]},"layers":[` + strings.Repeat(`{"runs":[1,0]},`, MaxLayers) + `{"runs":[1,0]}]}`,
	} {
		if _, err := Unmarshal([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := (&Map{Width: 1, Height: 1}).Marshal(); err == nil {
		t.Fatal("marshalled a map without a cell size")
	}
}

// TestDocument paints through a scene document: each write is one undo
// step, and the map survives a save and a reopen byte for byte.
func TestDocument(t *testing.T) {
	a := core.NewApp(store.NewPlugin())
	check(t, a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "map.scene"), []byte(`{"schema_version":1,"entities":[]}`), 0600))
	d := got(document.Open(a, root, "map.scene", false))(t)
	m := newMap(t, 16, 9)
	id := got(Spawn(d, "Tiles", mgl32.Vec3{-2, 1, 0}, m))(t)
	if ids := IDs(d); len(ids) != 1 || ids[0] != id {
		t.Fatal(ids)
	}
	stroke := func(tile Tile, pts ...Point) {
		t.Helper()
		next := got(Read(d, id))(t)
		for i := 1; i < len(pts); i++ {
			next.Line(0, pts[i-1], pts[i], tile)
		}
		check(t, Write(d, "Paint tiles", id, next))
	}
	stroke(1, Point{X: 0, Y: 0}, Point{X: 5, Y: 0}, Point{X: 5, Y: 4})
	stroke(2, Point{X: 0, Y: 8}, Point{X: 15, Y: 8})
	if now := got(Read(d, id))(t); now.Count(0) != 10+16 {
		t.Fatal(now.Count(0))
	}
	check(t, d.Undo())
	if now := got(Read(d, id))(t); now.Count(0) != 10 || now.At(0, Point{X: 0, Y: 8}) != Empty {
		t.Fatal("undo one stroke", now.Count(0))
	}
	check(t, d.Undo())
	if now := got(Read(d, id))(t); now.Count(0) != 0 {
		t.Fatal("undo both strokes", now.Count(0))
	}
	check(t, d.Redo())
	check(t, d.Redo())
	want := got(Read(d, id))(t)
	revision := d.Revision()
	check(t, Write(d, "Paint tiles", id, want))
	if d.Revision() != revision {
		t.Fatal("an unchanged map made an undo step")
	}
	check(t, d.Save())
	saved := got(d.Snapshot())(t)
	check(t, d.Close())
	d = got(document.Open(a, root, "map.scene", false))(t)
	defer d.Close()
	if now := got(Read(d, id))(t); !now.Equal(want) {
		t.Fatal("reopened map differs")
	}
	if again := got(d.Snapshot())(t); !bytes.Equal(again, saved) {
		t.Fatal("snapshot changed after reopen")
	}
	if _, err := Read(d, uuid.UUID{}); err == nil {
		t.Fatal("read a map from a missing entity")
	}
}

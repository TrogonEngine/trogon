package map2d_test

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

var sheet = map2d.Sheet{Texture: assets.MustParseGUID("7d3c1d0e-3b0a-4f43-9d55-0c6c5f0e2a11"), Tile: [2]int{16, 16}, Margin: 1, Spacing: 2}

// small is a 4 by 3 map: ground on a solid layer, a flower on a hidden one.
func small(t *testing.T) *map2d.Tilemap {
	t.Helper()
	m, err := map2d.New(4, 3, .5, sheet)
	if err != nil {
		t.Fatal(err)
	}
	m.Layers[0].Solid = true
	for x := range 4 {
		m.Set(0, map2d.Point{X: x}, 2)
	}
	m.Set(0, map2d.Point{X: 3, Y: 1}, 5)
	m.AddLayer("Flowers")
	m.Layers[1].Hidden = true
	m.Set(1, map2d.Point{X: 1, Y: 1}, 7)
	return m
}

// editorJSON is small without the solid flag.
const editorJSON = `{"width":4,"height":3,"cell":0.5,"sheet":{"texture":"7d3c1d0e-3b0a-4f43-9d55-0c6c5f0e2a11","tile":[16,16],"margin":1,"spacing":2},` +
	`"layers":[{"name":"Ground","runs":[4,2,3,-1,1,5,4,-1]},{"name":"Flowers","hidden":true,"runs":[5,-1,1,7,6,-1]}]}`

func TestRoundTrip(t *testing.T) {
	m := small(t)
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(editorJSON, `{"name":"Ground",`, `{"name":"Ground","solid":true,`, 1)
	if string(data) != want {
		t.Errorf("JSON\n got %s\nwant %s", data, want)
	}
	back, err := map2d.Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if !back.Equal(m) {
		t.Error("the map read back differs")
	}
	// Without solid layers.
	ed, err := map2d.Unmarshal([]byte(editorJSON))
	if err != nil {
		t.Fatal(err)
	}
	m.Layers[0].Solid = false
	if !ed.Equal(m) {
		t.Error("the editor's JSON reads as another map")
	}
	// Spaces and an empty layer's single run are fine.
	if _, err := map2d.Unmarshal([]byte(`{"width":2,"height":1,"cell":1,"sheet":{"tile":[8,8]},"layers":[{"name":"a","runs":[ 2 , -1 ]}]}`)); err != nil {
		t.Error(err)
	}
}

func TestUnmarshalLimits(t *testing.T) {
	head := `{"width":2,"height":2,"cell":1,"sheet":{"tile":[8,8]},"layers":`
	for _, c := range []struct{ name, json string }{
		{"not JSON", `{`},
		{"too wide", `{"width":2000,"height":1,"cell":1,"sheet":{"tile":[8,8]},"layers":[]}`},
		{"no cell", `{"width":2,"height":2,"cell":0,"sheet":{"tile":[8,8]},"layers":[]}`},
		{"big tile", `{"width":2,"height":2,"cell":1,"sheet":{"tile":[8000,8]},"layers":[]}`},
		{"no layers", head + `[]}`},
		{"short", head + `[{"name":"a","runs":[3,1]}]}`},
		{"long", head + `[{"name":"a","runs":[3,1,2,1]}]}`},
		{"huge run", head + `[{"name":"a","runs":[99999999,1]}]}`},
		{"odd", head + `[{"name":"a","runs":[4]}]}`},
		{"float", head + `[{"name":"a","runs":[4,1.5]}]}`},
		{"zero count", head + `[{"name":"a","runs":[0,1,4,1]}]}`},
		{"bad tile", head + `[{"name":"a","runs":[4,16777216]}]}`},
		{"below empty", head + `[{"name":"a","runs":[4,-2]}]}`},
		{"object", head + `[{"name":"a","runs":{}}]}`},
		{"empty", head + `[{"name":"a","runs":[]}]}`},
		{"strings", head + `[{"name":"a","runs":["4","1"]}]}`},
		{"seventeen", head + `[` + strings.Repeat(`{"name":"a","runs":[4,1]},`, 16) + `{"name":"a","runs":[4,1]}]}`},
	} {
		if _, err := map2d.Unmarshal([]byte(c.json)); err == nil {
			t.Errorf("%s: read", c.name)
		}
	}
}

// What Marshal writes can be read, up to the last tile of a tileset of single
// pixels as large as Studio takes.
func TestMarshalTileLimits(t *testing.T) {
	for tile, ok := range map[map2d.Tile]bool{map2d.Empty: true, 1 << 16: true, 4096*4096 - 1: true, 4096 * 4096: false, -2: false} {
		m := small(t)
		m.Set(0, map2d.Point{X: 1, Y: 1}, tile)
		data, err := m.Marshal()
		if (err == nil) != ok {
			t.Errorf("tile %d: written with error %v", tile, err)
		}
		if err != nil {
			continue
		}
		if back, err := map2d.Unmarshal(data); err != nil || !back.Equal(m) {
			t.Errorf("tile %d: read with error %v", tile, err)
		}
	}
}

func TestScene(t *testing.T) {
	m := small(t)
	c, err := map2d.Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	types := worldtest.NewTypes()
	sc := &world.Scene{Entities: []world.SceneEntity{{ID: worldtest.ID(7), Components: []world.SceneComponent{c}}}}
	data, err := world.MarshalScene(sc, types)
	if err != nil {
		t.Fatal(err)
	}
	back, err := world.ParseScene(data, types, nil)
	if err != nil {
		t.Fatal(err)
	}
	maps, err := map2d.Read(back)
	if err != nil {
		t.Fatal(err)
	}
	if len(maps) != 1 || maps[0].Entity != worldtest.ID(7) || !maps[0].Map.Equal(m) {
		t.Fatalf("read %+v", maps)
	}
	if again, err := map2d.Encode(maps[0].Map); err != nil || !bytes.Equal(again.Raw, back.Entities[0].Components[0].Raw) {
		t.Errorf("encoded again: %s, %v", again.Raw, err)
	}
	if _, err := map2d.Decode(world.SceneComponent{Name: "world.name"}); err == nil {
		t.Error("decoded another component")
	}
	back.Entities[0].Components[0].Raw = []byte(`{"width":0}`)
	if _, err := map2d.Read(back); err == nil {
		t.Error("read a bad map")
	}
}

func TestEdits(t *testing.T) {
	m := small(t)
	rev := m.Rev()
	step := func(what string, changed bool) {
		t.Helper()
		if moved := m.Rev() != rev; moved != changed {
			t.Errorf("%s: revision moved %v, want %v", what, moved, changed)
		}
		rev = m.Rev()
	}
	if m.Set(0, map2d.Point{X: 0}, 2) != 0 {
		t.Error("set the tile already there")
	}
	step("same tile", false)
	if m.Set(0, map2d.Point{X: 9}, 2) != 0 || m.At(0, map2d.Point{X: 9}) != map2d.Empty || m.At(5, map2d.Point{}) != map2d.Empty {
		t.Error("a cell outside the map")
	}
	step("outside", false)
	m.Set(0, map2d.Point{X: 0, Y: 2}, 3)
	step("set", true)
	m.Edit(1)[0] = 4
	step("edit", true)
	if m.At(1, map2d.Point{}) != 4 || m.Count(1) != 2 || len(m.Row(1, 0)) != 4 {
		t.Error("edit lost")
	}
	m.Touch()
	step("touch", true)
	c := m.Clone()
	if !c.Equal(m) || c.Rev() != m.Rev() {
		t.Error("clone differs")
	}
	c.Set(1, map2d.Point{}, 1)
	if c.Equal(m) || m.At(1, map2d.Point{}) != 4 {
		t.Error("clone shares cells")
	}
	if err := m.Resize(2, 4); err != nil {
		t.Fatal(err)
	}
	step("resize", true)
	if m.At(0, map2d.Point{X: 1}) != 2 || m.At(0, map2d.Point{X: 1, Y: 3}) != map2d.Empty || m.Width != 2 {
		t.Error("resize moved cells")
	}
	if m.Resize(0, 4) == nil {
		t.Error("resized to nothing")
	}
	if !m.RemoveLayer(1) || m.RemoveLayer(0) || len(m.Layers) != 1 {
		t.Error("remove layer")
	}
	step("remove layer", true)
	for range map2d.MaxLayers - 1 {
		m.AddLayer("x")
	}
	if m.AddLayer("over") != -1 {
		t.Error("a layer over the limit")
	}
	if p, ok := m.CellAt([2]float32{1, 1}, 1.6, 0.9); ok || p != (map2d.Point{X: 1, Y: -1}) {
		t.Errorf("cell at %v %v", p, ok)
	}
	if p, ok := m.CellAt([2]float32{1, 1}, 1.6, 1.4); !ok || p != (map2d.Point{X: 1}) {
		t.Errorf("cell at %v %v", p, ok)
	}
}

func TestSolid(t *testing.T) {
	m := small(t)
	got := m.Solid(nil)
	want := "1111" + "0001" + "0000"
	var b strings.Builder
	for _, s := range got {
		b.WriteByte("01"[btoi(s)])
	}
	if b.String() != want {
		t.Errorf("solid %s, want %s", b.String(), want)
	}
	m.Layers[1].Solid, m.Layers[1].Hidden = true, false
	if got = m.Solid(got); !got[5] {
		t.Error("a shown solid layer's tile is not solid")
	}
	m.Layers[0].Hidden = true
	if got = m.Solid(got); got[0] || !got[5] {
		t.Error("a hidden layer collides")
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestSheet(t *testing.T) {
	size := image.Pt(1+3*16+2*2+1, 1+2*16+2+1) // three columns, two rows
	if c, r := sheet.Grid(size); c != 3 || r != 2 {
		t.Fatalf("grid %d by %d", c, r)
	}
	if r, ok := sheet.Rect(4, size); !ok || r != image.Rect(19, 19, 35, 35) {
		t.Errorf("tile 4 at %v %v", r, ok)
	}
	if _, ok := sheet.Rect(6, size); ok {
		t.Error("a tile past the image")
	}
	if _, ok := sheet.Rect(map2d.Empty, size); ok {
		t.Error("the empty tile")
	}
	s := sheet.Slice(image.Rectangle{Min: image.Pt(10, 10), Max: image.Pt(10, 10).Add(size)})
	if len(s) != 6 || s[4] != image.Rect(29, 29, 45, 45) {
		t.Errorf("slice %v", s)
	}
	if c, r := (map2d.Sheet{}).Grid(size); c != 0 || r != 0 {
		t.Error("a sheet without a tile size has tiles")
	}
	if _, err := map2d.New(4, 4, 1, map2d.Sheet{Tile: [2]int{-1, 4}}); err == nil {
		t.Error("a negative tile size")
	}
	if _, err := map2d.New(4, 4, 100, sheet); err == nil {
		t.Error("a 100 m cell")
	}
	m, _ := map2d.New(2, 2, 1, sheet)
	m.Width = 3
	if m.Check() == nil {
		t.Error("cells do not match the size")
	}
	if _, err := m.Marshal(); err == nil {
		t.Error("marshalled a broken map")
	}
}

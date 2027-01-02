package map2d_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
)

// grass has tile 10+shape for every shape.
func grass() map2d.Terrain {
	t := map2d.NewTerrain("Grass")
	for i := range t.Tiles {
		t.Tiles[i] = map2d.Tile(10 + i)
	}
	return t
}

func terrainMap(t *testing.T, rows ...string) *map2d.Tilemap {
	t.Helper()
	m, err := map2d.New(len(rows[0]), len(rows), 1, map2d.Sheet{Tile: [2]int{8, 8}})
	if err != nil {
		t.Fatal(err)
	}
	m.Terrains = []map2d.Terrain{grass()}
	var all []map2d.Point
	for y, row := range rows {
		for x, c := range row {
			p := map2d.Point{X: x, Y: len(rows) - 1 - y}
			all = append(all, p)
			switch c {
			case '#':
				m.Set(0, p, m.Terrains[0].Brush())
			case 'x':
				m.Set(0, p, 3)
			}
		}
	}
	m.FitTerrain(0, all...)
	return m
}

func shapes(m *map2d.Tilemap) string {
	var out strings.Builder
	for y := m.Height - 1; y >= 0; y-- {
		for _, k := range m.Row(0, y) {
			fmt.Fprintf(&out, "%3d", k)
		}
		out.WriteString("\n")
	}
	return out.String()
}

func TestFitTerrain(t *testing.T) {
	m := terrainMap(t,
		".....",
		".###.",
		".####",
		".###.",
		"...x.")
	want := "" +
		" -1 -1 -1 -1 -1\n" +
		" -1 16 24 22 -1\n" +
		" -1 17 25 25 20\n" + // the last cell joins what lies past the edge
		" -1 13 21 19 -1\n" +
		" -1 -1 -1  3 -1\n"
	// The cell beside the arm joins on four sides but not at two corners.
	want = strings.Replace(want, "17 25 25 20", "17 25 26 20", 1)
	if got := shapes(m); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// Digging one cell changes only the cells around it.
	p := map2d.Point{X: 2, Y: 2}
	m.Set(0, p, map2d.Empty)
	around := map2d.Around(p)
	if n := m.FitTerrain(0, around[:]...); n == 0 || m.At(0, map2d.Point{X: 2, Y: 3}) != 10+map2d.JoinLeft+map2d.JoinRight {
		t.Errorf("%d changed\n%s", n, shapes(m))
	}
	if m.FitTerrain(0, around[:]...) != 0 || m.FitTerrain(5, p) != 0 {
		t.Error("fitting twice changed something")
	}
}

// A nine-tile set has no tile for narrow strips: the closest one stands in.
func TestTerrainWithoutAllShapes(t *testing.T) {
	m := terrainMap(t, "...", ".#.", "...")
	for i := range m.Terrains[0].Tiles {
		if i != 6 && i != 15 {
			m.Terrains[0].Tiles[i] = map2d.Empty
		}
	}
	p := map2d.Point{X: 1, Y: 1}
	m.Set(0, p, m.Terrains[0].Brush())
	if m.FitTerrain(0, p); m.At(0, p) != 16 {
		t.Errorf("a single cell shows %d", m.At(0, p))
	}
	none := map2d.NewTerrain("None")
	if none.Brush() != map2d.Empty || none.Has(map2d.Empty) {
		t.Error("a terrain without tiles paints something")
	}
}

func TestTerrainRoundTrip(t *testing.T) {
	m := terrainMap(t, "##")
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	back, err := map2d.Unmarshal(data)
	if err != nil || !back.Equal(m) {
		t.Fatalf("%v, %+v", err, back)
	}
	c := m.Clone()
	if c.Terrains[0].Tiles[0] = 99; c.Equal(m) || m.Terrains[0].Tiles[0] == 99 {
		t.Error("the copy shares its terrains")
	}
	if m.TerrainOf(12) != 0 || m.TerrainOf(3) != -1 {
		t.Error("wrong terrain")
	}
	for _, change := range []func(*map2d.Tilemap){
		func(m *map2d.Tilemap) { m.Terrains[0].Tiles[3] = map2d.MaxTile + 1 },
		func(m *map2d.Tilemap) { m.Terrains[0].Name = "" },
		func(m *map2d.Tilemap) { m.Terrains = make([]map2d.Terrain, map2d.MaxTerrains+1) },
	} {
		bad := m.Clone()
		if change(bad); bad.Check() == nil {
			t.Error("accepted", bad.Terrains)
		}
	}
}

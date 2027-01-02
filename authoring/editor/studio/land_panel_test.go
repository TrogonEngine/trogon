package studio

import (
	"testing"

	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestLandscapePanel(t *testing.T) {
	e, _ := terrainStudio(t)
	addObject(t, e, "Terrain")
	e.view.focus = vec{0, 2, 0}
	e.view.distance = 40
	e.redraw()
	e.editLandscape()
	e.paint(testSize)
	s := e.sheet
	if s == nil || s.name != "terrain-layers" || s.canvas.Empty() {
		t.Fatal("no terrain tools", e.status)
	}
	choose := func(label string) { t.Helper(); e.runRow(toolRow(t, e, label)) }
	points := func(text string) {
		t.Helper()
		choose("Control points")
		if e.sheet.enter("1 2") == nil {
			t.Fatal("partial point")
		}
		logicCheck(t, e.sheet.enter(text))
	}
	m, _ := e.view.terrain()
	check := func(y float32, b worlds.Biome) {
		t.Helper()
		got, _ := m.Height(0, 0)
		biome, _ := m.Biome(0, 0)
		if got != y || biome != b {
			t.Fatalf("got %v %v want %v %v (%s)", got, biome, y, b, s.problem)
		}
	}
	choose("Draw road")
	s.stroke(center(s.canvas), true)
	if s.problem != "" {
		t.Fatal(s.problem)
	}
	if data, err := terrain.DecodeLandscape(e.current().land.Landscape); err != nil || len(data) != 1 || len(data[0].Points) != 1 {
		t.Fatal(data, err)
	}
	points("-5 0 300, 0 0 300, 5 0 300")
	check(3, worlds.Path)
	e.paint(testSize)
	choose("Back to layers")
	choose("Draw river")
	points("0 -4 -120, 0 4 -120")
	check(-1.2, worlds.Water)
	choose("Move earlier")
	check(3, worlds.Path)
	choose("Move later")
	choose("Disable layer")
	check(3, worlds.Path)
	choose("Enable layer")
	check(-1.2, worlds.Water)
	choose("Remove layer")
	check(3, worlds.Path)
	e.sheetKey(platform.KeyZ, true)
	check(-1.2, worlds.Water)
	e.sheetKey(platform.KeyY, true)
	check(3, worlds.Path)
	choose("Plant or clear")
	choose("Prop name")
	logicCheck(t, e.sheet.enter("oak"))
	choose("Biome mask")
	choose("Exclude this biome")
	if got := toolRow(t, e, "Biome mask").note; got != "Except grass" {
		t.Fatal(got)
	}
	choose("Site density")
	if e.sheet.enter("101") == nil {
		t.Fatal("accepted invalid density")
	}
	logicCheck(t, e.sheet.enter("40"))
	points("6 2 0")
	choose("Back to layers")
	choose("Paint biome")
	choose("Biome")
	points("0 0 0")
	check(3, worlds.Forest)
	s.foot[0].do()
	if e.sheet != nil {
		t.Fatal("apply", s.problem)
	}
	data, err := terrain.DecodeLandscape(e.current().land.Landscape)
	if err != nil || len(data) != 3 || data[1].Asset != "oak" || data[1].Mask != "grass" || !data[1].Exclude || data[1].Density != 40 {
		t.Fatal(data, err)
	}
	e.execute(platform.KeyZ, true)
	if e.current().land.Landscape.Len() != 0 {
		t.Fatal("expected one undo")
	}
}

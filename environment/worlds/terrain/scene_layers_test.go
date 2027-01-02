package terrain

import (
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestSceneLayersCodec(t *testing.T) {
	layers := []Layer{
		{Mode: "road", Radius: 2},
		{Mode: "plant", Radius: 12, Spacing: 3, Asset: "old oak", Points: []ControlPoint{{X: 54, Z: 7}}},
		{Mode: "paint", Biome: "rock", Radius: 3, Disabled: true, Points: []ControlPoint{{}}},
		{Mode: "river", Radius: 3, Points: []ControlPoint{{0, 2, -30}, {3, 4, -55}}},
		{Mode: "sculpt", Radius: 4, Points: []ControlPoint{{0, 0, 100}}},
	}
	for x := range int32(120) {
		layers[0].Points = append(layers[0].Points, ControlPoint{X: x, Z: x / 4, HeightCM: 32})
	}
	data, err := EncodeLandscape(layers)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeLandscape(data)
	if err != nil || !reflect.DeepEqual(got, layers) {
		t.Fatal("changed layers", got, err)
	}
	if copy, err := EncodeLandscape(got); err != nil || copy != data {
		t.Fatal("noncanonical array", err)
	}
}

func TestInvalidSceneLayers(t *testing.T) {
	for _, asset := range []string{"tree\xff", strings.Repeat("&", 64)} {
		l := Layer{Mode: "plant", Radius: 2, Spacing: 1, Points: []ControlPoint{{}}, Asset: asset}
		if _, err := CompileLandscape([]Layer{l}); err == nil {
			t.Errorf("approved an unrepresentable prop name %q", asset)
		}
	}
	for _, lines := range [][]string{
		{"0 0 0"}, {`{"mode":"road","radius":4}`},
		{`{"mode":"road","radius":1}`, "0 4 42 extra"},
		{`{"mode":"road","radius":1,"bad":true}`, "0 4 42"},
		{`{"mode":"road","radius":128}`, "0 4 0", "500 4 0"},
		{`{"mode":"river","radius":4}`, "4 4 150"},
		{`{"mode":"plant","radius":4}`, "0 0 0"},
		{`{"mode":"paint","radius":4,"biome":"sand"}`, "0 0 0"},
		{`{"mode":"sculpt","radius":4}`, "-2147483648 0 0"},
	} {
		a, err := core.NewTextArray(lines)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeLandscape(a); err == nil {
			t.Error("accepted", lines)
		}
	}
}

func TestSceneLayerRebuild(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Landscape = []worlds.Stroke{{Mode: worlds.RoadSpline, Points: []procedural.Point{{Y: 200}}, Radius: 2}}
	cfg.Props = tree()
	g := newRig(t, cfg, parts{physics: true, render: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 0, 0)
	g.tick()
	m := g.mapOf()
	check := func(y float32, b worlds.Biome) {
		t.Helper()
		if err := m.Err(); err != nil {
			t.Fatal(err)
		}
		if got, ok := m.Height(0, 0); !ok || got != y {
			t.Fatalf("height %v want %v", got, y)
		}
		if got, ok := m.Biome(0, 0); !ok || got != b {
			t.Fatalf("biome %v want %v", got, b)
		}
	}
	check(2, worlds.Path)
	set := func(layers ...Layer) {
		t.Helper()
		data, err := EncodeLandscape(layers)
		if err != nil {
			t.Fatal(err)
		}
		g.edit().Landscape = data
		g.tick()
	}
	raise := Layer{Mode: "sculpt", Radius: 2, Points: []ControlPoint{{HeightCM: 125}}}
	river := Layer{Mode: "river", Radius: 3, Points: []ControlPoint{{-5, 0, -200}, {0, 0, -150}, {6, 0, -300}}}
	plant := Layer{Mode: "plant", Radius: 1, Asset: "tree", Spacing: 3, Points: []ControlPoint{{}}}
	set(raise, plant)
	check(3.25, worlds.Path)
	if len(g.props()) != 1 {
		t.Fatal("missing tree")
	}
	set(raise, plant, river)
	check(-1.5, worlds.Water)
	if len(g.props()) != 0 {
		t.Fatal("river left tree")
	}
	river.Disabled = true
	set(raise, plant, river)
	check(3.25, worlds.Path)
	if len(g.props()) != 1 {
		t.Fatal("tree not restored")
	}
	set()
	check(2, worlds.Path)
	bad, _ := core.NewTextArray([]string{"bad"})
	g.edit().Landscape = bad
	if m.Err() == nil {
		t.Fatal("accepted malformed scene")
	}
	set(raise)
	check(3.25, worlds.Path)
}

func TestTerrainPropSites(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	g := newRig(t, cfg, parts{})
	m := g.mapOf()
	if !m.HasProp("tree") || m.HasProp("oak") {
		t.Fatal("incorrect mesh registration")
	}
	if !m.VisitPropSites(procedural.Cell{}, func(procedural.Instance) bool { return false }) {
		t.Fatal("unexpected site without terrain")
	}
	g.terrain(terrainID, small())
	cell, ok := m.PatchCell(-3, 0)
	if !ok {
		t.Fatal("no terrain patch")
	}
	plant := Layer{Mode: "plant", Radius: 1, Spacing: 3, Asset: "oak", Points: []ControlPoint{{X: -3}}}
	clear := plant
	clear.Asset = ""
	for _, layers := range [][]Layer{{plant}, {plant, clear}} {
		data, err := EncodeLandscape(layers)
		if err != nil {
			t.Fatal(err)
		}
		g.edit().Landscape = data
		var sites []procedural.Instance
		done := m.VisitPropSites(cell, func(site procedural.Instance) bool {
			sites = append(sites, site)
			return false
		})
		if done != (len(sites) == 0) {
			t.Fatal("incorrect completion flag")
		}
		if len(layers) == 1 {
			if len(sites) != 1 || sites[0].Asset != "oak" || sites[0].X != -3 || sites[0].Z != 0 {
				t.Fatal(sites)
			}
		} else if len(sites) != 0 {
			t.Fatal("cleared prop", sites)
		}
	}
}

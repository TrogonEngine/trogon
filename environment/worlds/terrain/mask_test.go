package terrain

import (
	"maps"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

func TestLayerBiomeMask(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{})
	g.terrain(terrainID, small())
	m := g.mapOf()
	grade := Layer{Mode: "road", Radius: 12, Points: []ControlPoint{{HeightCM: 100}}}
	paint := Layer{Mode: "paint", Radius: 2, Biome: "grass", Points: []ControlPoint{{}}}
	lift := Layer{Mode: "sculpt", Radius: 10, Mask: "grass", Points: []ControlPoint{{HeightCM: 150}}}
	check := func(center, edge float32, layers ...Layer) {
		t.Helper()
		data, err := EncodeLandscape(layers)
		if err != nil {
			t.Fatal(err)
		}
		g.edit().Landscape = data
		for x, want := range map[int]float32{0: center, 4: edge} {
			if y, ok := m.Height(float32(x), 0); !ok || y != want {
				t.Fatalf("at %d: got %v, want %v (%v)", x, y, want, m.Err())
			}
		}
	}
	check(2.5, 1, grade, paint, lift)
	check(1, 1, grade, lift, paint)
	lift.Exclude = true
	check(1, 2.5, grade, paint, lift)
	paint.Disabled = true
	check(2.5, 2.5, grade, paint, lift)
}

func TestMaskedPlanting(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{})
	g.terrain(terrainID, small())
	m := g.mapOf()
	ground := Layer{Mode: "paint", Radius: 14, Biome: "grass", Points: []ControlPoint{{}}}
	wood := Layer{Mode: "paint", Radius: 10, Biome: "forest", Points: []ControlPoint{{}}}
	plant := Layer{Mode: "plant", Radius: 12, Spacing: 1, Mask: "forest", Asset: "oak", Points: []ControlPoint{{}}}
	sites := func(layers ...Layer) map[procedural.Cell]string {
		t.Helper()
		data, err := EncodeLandscape(layers)
		if err != nil {
			t.Fatal(err)
		}
		if back, err := DecodeLandscape(data); err != nil || !reflect.DeepEqual(back, layers) {
			t.Fatal("round trip", back, err)
		}
		g.edit().Landscape = data
		got := map[procedural.Cell]string{}
		for _, x := range []float32{-1, 0} {
			for _, z := range []float32{-1, 0} {
				cell, ok := m.PatchCell(x, z)
				if !ok {
					t.Fatal(m.Err())
				}
				m.VisitPropSites(cell, func(p procedural.Instance) bool {
					c := procedural.Cell{X: p.X, Z: p.Z}
					if _, exists := got[c]; exists || p.X*p.X+p.Z*p.Z > 100 {
						t.Fatal("duplicate or outside mask", c)
					}
					got[c] = p.Asset
					return true
				})
			}
		}
		return got
	}
	full := sites(ground, wood, plant)
	if len(full) != 317 {
		t.Fatal("full coverage", len(full))
	}
	plant.Density = 35
	sparse := sites(ground, wood, plant)
	plant.Density = 70
	denser := sites(ground, wood, plant)
	if len(sparse) == 0 || len(sparse) >= len(denser) || len(denser) >= len(full) {
		t.Fatal("density", len(sparse), len(denser))
	}
	for c := range sparse {
		if denser[c] != "oak" {
			t.Fatal("lost existing site", c)
		}
	}
	plant.Density = 35
	plant.Radius = 14
	if !maps.Equal(sparse, sites(ground, wood, plant)) {
		t.Fatal("resizing redistributed sites")
	}
	clear := plant
	clear.Asset = ""
	clear.Density = 0
	clear.Exclude = true
	if !maps.Equal(sparse, sites(ground, wood, plant, clear)) {
		t.Fatal("cleared excluded sites")
	}
	clear.Exclude = false
	if len(sites(ground, wood, plant, clear)) != 0 {
		t.Fatal("clear left sites")
	}
}

func TestLayerMaskValidation(t *testing.T) {
	for _, l := range []Layer{
		{Mode: "road", Mask: "sand"}, {Mode: "road", Exclude: true}, {Mode: "paint", Biome: "rock", Density: 50},
		{Mode: "plant", Spacing: 1, Density: -1}, {Mode: "plant", Spacing: 1, Density: 101},
	} {
		l.Radius = 2
		l.Points = []ControlPoint{{}}
		if _, err := CompileLandscape([]Layer{l}); err == nil {
			t.Error("accepted", l)
		}
	}
	all := worlds.Water.Mask() | worlds.Forest.Mask() | worlds.Path.Mask() | worlds.Grass.Mask() | worlds.Rock.Mask()
	if all != worlds.AllBiomes {
		t.Error("missing biome", all)
	}
}

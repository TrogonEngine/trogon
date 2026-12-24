package terrain

import (
	"testing"

	"github.com/trogonengine/trogon/procedural"
	"github.com/trogonengine/trogon/worlds"
)

func TestLandscapeLayers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	cfg.Landscape = []worlds.Stroke{
		{Mode: worlds.RoadSpline, Points: []procedural.Point{{X: -10, Z: 4, Y: 300}, {X: 0, Z: 6, Y: 300}, {X: 10, Z: 4, Y: 300}}, Radius: 2},
		{Mode: worlds.Sculpt, Points: []procedural.Point{{X: 0, Z: 6, Y: 75}}, Radius: 2},
		{Mode: worlds.Sculpt, Points: []procedural.Point{{X: 0, Z: 6, Y: -500}}, Radius: 2, Disabled: true},
		{Mode: worlds.RiverSpline, Points: []procedural.Point{{X: -12, Z: -5, Y: -200}, {X: 12, Z: -5, Y: -200}}, Radius: 3},
		{Mode: worlds.PaintBiome, Points: []procedural.Point{{X: 8, Z: 10}}, Radius: 2, Biome: worlds.Forest},
		{Mode: worlds.Plant, Points: []procedural.Point{{X: 8, Z: 10}}, Radius: 1, Asset: "tree", Spacing: 2},
	}
	g := newRig(t, cfg, parts{physics: true, render: true})
	cfg.Landscape[1].Points[0].Y = 999
	g.terrain(terrainID, small())
	g.focus(focusID, 0, 0)
	g.tick()
	m := g.mapOf()
	if err := m.Err(); err != nil {
		t.Fatal(err)
	}
	if got := g.props(); len(got) != 1 {
		t.Fatal("vegetation", got)
	}
	check := func(x, z, h float32, want worlds.Biome) {
		t.Helper()
		if y, ok := m.Height(x, z); !ok || y != h {
			t.Fatal("height", x, z, y, h)
		}
		if b, ok := m.Biome(x, z); !ok || b != want {
			t.Fatal("biome", b)
		}
	}
	check(0, 6, 3.75, worlds.Path)
	check(10, 4, 3, worlds.Path)
	check(0, -5, -2, worlds.Water)
	if b, _ := m.Biome(8, 10); b != worlds.Forest {
		t.Fatal("paint", b)
	}
	samples := 0
	for _, gr := range g.space.grounds {
		for i, h := range gr.Heights {
			x, z := gr.Origin[0]+float32(i%17), gr.Origin[2]+float32(i/17)
			if y, ok := m.Height(x, z); !ok || y != h {
				t.Fatalf("seam at %v,%v height %v, physics %v", x, z, y, h)
			}
			samples++
		}
	}
	if samples != 9*17*17 {
		t.Fatal(samples)
	}
	g.walk(focusID, 500, 500)
	g.tick()
	g.walk(focusID, 0, 0)
	g.tick()
	check(0, 6, 3.75, worlds.Path)
	check(0, -5, -2, worlds.Water)
	t.Log("matched collider samples", samples)
}

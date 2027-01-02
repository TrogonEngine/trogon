package terrain

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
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

// Water stands wherever strokes cut dry ground below it: also at the banks
// of a river and in a pit, which keep the biome they had. Only a path stays
// dry, as the floor of a passage must.
func TestStrokesBelowWater(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Landscape = []worlds.Stroke{
		{Mode: worlds.RoadSpline, Points: []procedural.Point{{Y: 60}}, Radius: 128},
		{Mode: worlds.PaintBiome, Points: []procedural.Point{{}}, Radius: 128, Biome: worlds.Grass},
		{Mode: worlds.RiverSpline, Points: []procedural.Point{{X: -60, Z: -20, Y: -200}, {X: -35, Z: 9, Y: -200}, {X: -10, Z: -12, Y: -200}, {X: 14, Z: 14, Y: -200}, {X: 38, Z: -7, Y: -200}, {X: 60, Z: 20, Y: -200}}, Radius: 8},
		{Mode: worlds.Sculpt, Points: []procedural.Point{{X: 8, Z: 56, Y: -400}}, Radius: 5},
		{Mode: worlds.RoadSpline, Points: []procedural.Point{{X: 40, Z: -40, Y: -200}}, Radius: 5},
		{Mode: worlds.PaintBiome, Points: []procedural.Point{{X: 40, Z: -40}}, Radius: 5, Biome: worlds.Path},
	}
	g := newRig(t, cfg, parts{render: true})
	c := small()
	c.PathZ = 1000
	g.terrain(terrainID, c)
	g.scene.eye = mgl32.Vec3{8, 5, 8}
	g.settle()
	m := g.mapOf()
	if err := m.Err(); err != nil {
		t.Fatal(err)
	}
	ground, water := g.drawn(16)
	for c := range ground {
		wet := false
		for z := range int32(17) {
			for x := range int32(17) {
				h, _ := m.Height(float32(c.X*16+x), float32(c.Z*16+z))
				b, _ := m.Biome(float32(c.X*16+x), float32(c.Z*16+z))
				wet = wet || h <= 0 && b != worlds.Path
			}
		}
		if _, ok := water[c]; ok != wet {
			t.Errorf("patch %v: water %v, ground below it %v", c, ok, wet)
		}
	}
	if _, ok := water[procedural.Cell{X: 0, Z: 3}]; !ok {
		t.Error("the pit is dry")
	}
	if _, ok := water[procedural.Cell{X: 2, Z: -3}]; ok {
		t.Error("the path is flooded")
	}
}

// The network that games route and bake navigation on has the ground and
// the vegetation that strokes leave, not those from before.
func TestStrokesReachNetwork(t *testing.T) {
	open := func(strokes ...worlds.Stroke) (*Map, *worlds.Network) {
		t.Helper()
		cfg := DefaultConfig()
		cfg.Props = tree()
		cfg.Landscape = strokes
		g := newRig(t, cfg, parts{})
		g.terrain(terrainID, DefaultTerrain())
		m := g.mapOf()
		if err := m.Err(); err != nil {
			t.Fatal(err)
		}
		n, _ := m.Network()
		return m, n
	}
	_, plain := open()
	hub, tree := plain.Landmarks[0].Cell, plain.Props[len(plain.Props)-1]
	planted := procedural.Cell{X: hub.X + 20, Z: hub.Z}
	m, n := open(
		worlds.Stroke{Mode: worlds.Sculpt, Radius: 6, Points: []procedural.Point{{X: hub.X, Z: hub.Z, Y: 300}}},
		worlds.Stroke{Mode: worlds.RiverSpline, Radius: 4, Points: []procedural.Point{{X: hub.X - 10, Z: hub.Z + 12, Y: -200}, {X: hub.X + 10, Z: hub.Z + 12, Y: -200}}},
		worlds.Stroke{Mode: worlds.Plant, Radius: 1, Spacing: 256, Points: []procedural.Point{{}}, Asset: "tree"},
		worlds.Stroke{Mode: worlds.Plant, Radius: 12, Spacing: 1, Points: []procedural.Point{{X: hub.X, Z: hub.Z}}},
		worlds.Stroke{Mode: worlds.Plant, Radius: 1, Spacing: 1, Points: []procedural.Point{{X: planted.X, Z: planted.Z}}, Asset: "tree"},
		// Beyond the region of the network.
		worlds.Stroke{Mode: worlds.Plant, Radius: 1, Spacing: 1, Points: []procedural.Point{{X: plain.Region.MaxX + 5}}, Asset: "tree"},
	)
	for z := n.Region.MinZ; z < n.Region.MaxZ; z++ {
		for x := n.Region.MinX; x < n.Region.MaxX; x++ {
			h, b, _ := n.Ground(procedural.Cell{X: x, Z: z})
			y, _ := m.Height(float32(x), float32(z))
			if is, _ := m.Biome(float32(x), float32(z)); float32(float64(h)/100) != y || b != is {
				t.Fatalf("network has %d cm of %v at %d,%d; the ground is %v m of %v", h, b, x, z, y, is)
			}
		}
	}
	was, _, _ := plain.Ground(hub)
	if now := n.Landmarks[0].HeightCM; now != was+300 || plain.Landmarks[0].HeightCM != was {
		t.Errorf("the hub is at %d cm, and was at %d", now, was)
	}
	found := map[procedural.Cell]string{}
	for i, p := range n.Props {
		c := procedural.Cell{X: p.X, Z: p.Z}
		if h, _, ok := n.Ground(c); !ok || h != p.Y {
			t.Errorf("prop %+v on ground at %d cm, in the region %v", p, h, ok)
		}
		if dx, dz := c.X-hub.X, c.Z-hub.Z; dx*dx+dz*dz <= 144 {
			t.Errorf("a cleared prop at %v", c)
		}
		found[c] = n.PropID(i)
	}
	if found[planted] == "" {
		t.Error("no planted tree")
	}
	if id := found[procedural.Cell{X: tree.X, Z: tree.Z}]; id != plain.PropID(len(plain.Props)-1) {
		t.Errorf("the ID of an untouched tree is now %q", id)
	}
	if n.Revision() != plain.Revision() {
		t.Error("strokes changed the revision that edits refer to")
	}
}

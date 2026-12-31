package gfx

import (
	"math"
	"testing"
)

func TestSurfaceFieldGraph(t *testing.T) {
	field := SurfaceField{Size: [3]int{16, 32, 24}, Cell: .1, AOReach: 2, ShadowReach: 3}
	g := SurfaceGraph{Field: &field, Nodes: []PixelNode{{Op: "field_distance"}, {Op: "field_shadow"}, {Op: "field_ao"}}, Outputs: map[string]int{"roughness": 1, "glow.red": 2, "wetness": 3}}
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*SurfaceGraph){
		func(g *SurfaceGraph) { g.Field = nil },
		func(g *SurfaceGraph) { g.Field.Min[0] = float32(math.Inf(1)) },
		func(g *SurfaceGraph) { g.Field.ShadowSlope = -1 },
		func(g *SurfaceGraph) { g.Field.AOReach = float32(math.NaN()) },
		func(g *SurfaceGraph) { g.Field.Size = [3]int{1024, 1024, 1024} },
		func(g *SurfaceGraph) { g.DirectionalLightmap = true },
		func(g *SurfaceGraph) { g.Outputs = map[string]int{"opacity": 1} },
		func(g *SurfaceGraph) { g.Nodes = []PixelNode{{Op: "mask_b"}}; g.Outputs = nil },
	} {
		copy, settings := g, field
		copy.Field = &settings
		change(&copy)
		if copy.Validate() == nil {
			t.Fatalf("accepted invalid graph: %+v", copy)
		}
	}
}

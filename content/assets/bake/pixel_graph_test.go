package bake

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestSurfaceFieldRoundTrip(t *testing.T) {
	id := assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211")
	tex := assets.MustParseGUID("ef13f88f-d82b-4ee5-b623-1672ecedbe60")
	field := gfx.SurfaceField{Min: [3]float32{-1, 2, -3}, Size: [3]int{12, 15, 18}, Cell: .05, ShadowReach: 6, ShadowSlope: .1, AOReach: .5}
	f := MaterialFile{
		SchemaVersion: 1,
		Surface:       &gfx.SurfaceGraph{Field: &field},
		Textures:      map[string]MaterialTexture{"occlusion": {Texture: tex}},
		Graph:         &MaterialGraph{Nodes: []MaterialNode{{Name: "distance", Function: "field_distance"}}, Outputs: map[string]int{"roughness": 1}},
	}
	m, err := f.Material()
	if err != nil {
		t.Fatal(err)
	}
	_, m, err = assets.DecodeMaterial(assets.EncodeMaterial(id, m), assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	s := m.MaterialDesc(nil).Surface
	if s == nil || s.Field == nil || *s.Field != field || len(s.Nodes) != 1 || s.Nodes[0].Op != "field_distance" || s.Outputs["roughness"] != 1 {
		t.Fatalf("lost distance field settings or graph: %+v", s)
	}
}

func TestPixelGraphRoundTrip(t *testing.T) {
	g := MaterialGraph{Nodes: []MaterialNode{{Name: "mix", Function: "multiply", Inputs: []int{2, 3}}, {Name: "slope", Function: "slope"}, {Name: "gain", Function: "parameter", Value: .25}}, Outputs: map[string]int{"wetness": 1}}
	f := MaterialFile{SchemaVersion: 1, Graph: &g}
	m, err := f.Material()
	if err != nil {
		t.Fatal(err)
	}
	id := assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211")
	_, m, err = assets.DecodeMaterial(assets.EncodeMaterial(id, m), assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	s := m.MaterialDesc(nil).Surface
	if s == nil || s.Outputs["wetness"] != 3 || s.Nodes[1].Value != .25 {
		t.Fatalf("bad graph: %+v", s)
	}
	g.Outputs["opacity"] = 1
	if _, err := f.Material(); err == nil {
		t.Fatal("a view-space slope cannot drive the visibility passes")
	}
	g.Nodes[1].Function = "u"
	m, err = f.Material()
	if err != nil {
		t.Fatal(err)
	}
	_, m, err = assets.DecodeMaterial(assets.EncodeMaterial(id, m), assets.DefaultLimits())
	if err != nil || m.Surface == nil || m.Surface.Outputs["opacity"] != 3 || m.AlphaMode != assets.AlphaBlend {
		t.Fatalf("procedural opacity did not survive baking: %v", err)
	}
	// Only plain coordinates sample a map alike in every visibility pass.
	f.Surface = &gfx.SurfaceGraph{Triplanar: true}
	if _, err := f.Material(); err != nil {
		t.Fatal(err)
	}
	g.Nodes[1].Function = "mask_a"
	if _, err := f.Material(); err == nil {
		t.Fatal("a triplanar map cannot drive the visibility passes")
	}
}

func TestWeatherMaskRoundTrip(t *testing.T) {
	g := MaterialGraph{Nodes: []MaterialNode{{Name: "shelter", Function: "parameter"}, {Name: "map", Function: "mask_g"}}, Outputs: map[string]int{"weather_exposure": 1}}
	f := MaterialFile{SchemaVersion: 1, Graph: &g}
	for i, n := range g.Nodes {
		g.Outputs["weather_exposure"] = i + 1
		m, err := f.Material()
		if err != nil {
			t.Fatal(err)
		}
		id := assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211")
		_, m, err = assets.DecodeMaterial(assets.EncodeMaterial(id, m), assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		s := m.MaterialDesc(nil).Surface
		if s == nil || s.Outputs["weather_exposure"] != 1 || len(s.Nodes) != 1 || s.Nodes[0].Op != n.Function || s.Nodes[0].Value != 0 {
			t.Fatalf("lost %s mask: %+v", n.Function, s)
		}
	}
	g.Outputs["weather_exposure"] = 1
	g.Nodes[0].Value = 1.25
	if _, err := f.Material(); err == nil {
		t.Fatal("accepted invalid exposure")
	}
}

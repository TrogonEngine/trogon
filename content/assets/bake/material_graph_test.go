package bake

import "testing"

func TestMaterialGraph(t *testing.T) {
	g := MaterialGraph{Nodes: []MaterialNode{{Name: "a", Function: "parameter", Value: .25}, {Name: "b", Function: "invert", Inputs: []int{1}}, {Name: "blend", Function: "mix", Inputs: []int{1, 2, 1}}}, Outputs: map[string]int{"roughness": 3}, Instances: []MaterialInstance{{Name: "variant", Overrides: map[string]float32{"a": .5}}}}
	f := MaterialFile{SchemaVersion: 1, Graph: &g}
	if m, err := f.Material(); err != nil || m.Roughness != .375 {
		t.Fatal(m, err)
	}
	g.Active = 1
	if m, err := f.Material(); err != nil || m.Roughness != .5 {
		t.Fatal(m, err)
	}
	for _, breakGraph := range []func(*MaterialGraph){
		func(g *MaterialGraph) { g.Nodes[1].Inputs[0] = 3 },
		func(g *MaterialGraph) { g.Nodes[0].Function = "multiply" },
		func(g *MaterialGraph) { g.Outputs["roughness"] = 4 },
		func(g *MaterialGraph) { g.Instances[0].Overrides["b"] = 1 },
		func(g *MaterialGraph) { g.Nodes[2].Name = "a" },
	} {
		cp := g.Clone()
		breakGraph(&cp)
		f.Graph = &cp
		if _, err := f.Material(); err == nil {
			t.Fatal("accepted invalid graph", cp)
		}
	}
}

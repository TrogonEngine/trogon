package gfx

import (
	"math"
	"testing"
)

func TestShaderDimensions(t *testing.T) {
	g := SurfaceGraph{Nodes: []PixelNode{
		{Op: "time"}, {Op: "uniform", Value: 15}, {Op: "xyz", Inputs: []int{2}},
		{Op: "normal"}, {Op: "mix", Inputs: []int{3, 4, 1}},
		{Op: "xz", Inputs: []int{5}}, {Op: "rotate2d", Inputs: []int{6, 1}},
		{Op: "length", Inputs: []int{7}}, {Op: "w", Inputs: []int{2}},
		{Op: "clamp", Inputs: []int{1, 3, 9}},
		{Op: "uv"}, {Op: "noise2d", Inputs: []int{11}},
	}, Outputs: map[string]int{"glow": 5, "roughness": 8, "color": 10, "opacity": 12}}
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
	widths, err := g.NodeWidths()
	if err != nil || widths != ([129]int{0, 1, 4, 3, 3, 3, 2, 2, 1, 1, 3, 2, 1}) {
		t.Fatal(widths[:13], err)
	}
	if !g.Animated() {
		t.Fatal("indirect time dependency missing")
	}
	for _, outputs := range []map[string]int{{"color": 1}, {"color": 3, "red": 1}, {"glow": 3, "glow.blue": 1}, {"metallic": 2}, {"normal": 8}, {"opacity": 8}, {"opacity": 9}, {"roughness": 0}} {
		g.Outputs = outputs
		if g.Validate() == nil {
			t.Fatalf("accepted invalid outputs %v", outputs)
		}
	}
	g.Outputs = map[string]int{"color": 3}
	if g.Animated() {
		t.Fatal("unreachable clock advanced the scene")
	}
	for _, node := range []PixelNode{
		{Op: "uniform", Value: 16}, {Op: "uniform", Value: -1}, {Op: "uniform", Value: .5}, {Op: "uniform", Value: float32(math.NaN())},
		{Op: "w", Inputs: []int{4}}, {Op: "xyz", Inputs: []int{7}}, {Op: "x", Inputs: []int{1}},
		{Op: "cross", Inputs: []int{6, 7}}, {Op: "add", Inputs: []int{3, 7}},
		{Op: "dot", Inputs: []int{1, 1}}, {Op: "normalize", Inputs: []int{1}},
		{Op: "vec3", Inputs: []int{3, 1, 1}}, {Op: "rotate2d", Inputs: []int{1, 7}},
		{Op: "vec4", Inputs: []int{1, 1, 1, 1, 1}}, {Op: "noise", Inputs: []int{4, 6}},
		{Op: "sin", Inputs: []int{13}}, {Op: "not_an_instruction"},
	} {
		bad := g
		bad.Nodes = append(bad.Nodes, node)
		if bad.Validate() == nil {
			t.Errorf("accepted %v", node)
		}
	}
}

func TestTextureNodeTypes(t *testing.T) {
	g := SurfaceGraph{Nodes: []PixelNode{
		{Op: "uv"}, {Op: "parameter", Value: 1},
		{Op: "texture_size", Value: 31, Inputs: []int{2}},
		{Op: "texel_fetch", Value: 1, Inputs: []int{3, 2}},
		{Op: "sample_grad", Value: 17, Inputs: []int{1, 1, 1}},
		{Op: "sample_lod", Value: 0, Inputs: []int{1, 2}},
		{Op: "sample", Value: 31, Inputs: []int{1}},
		{Op: "w", Inputs: []int{7}},
	}, Outputs: map[string]int{"metallic": 8}}
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
	if g.TextureMask() != 0x80020003 {
		t.Fatalf("texture mask %08x", g.TextureMask())
	}
	g.Outputs["opacity"] = 8
	if g.Validate() == nil {
		t.Fatal("allowed a sample in opacity")
	}
	delete(g.Outputs, "opacity")
	for _, n := range []PixelNode{
		{Op: "sample", Value: -1, Inputs: []int{1}},
		{Op: "sample_lod", Value: .25, Inputs: []int{1, 2}},
		{Op: "texture_size", Value: 32, Inputs: []int{2}},
		{Op: "texture_size", Inputs: []int{1}},
		{Op: "texel_fetch", Inputs: []int{1, 1}},
		{Op: "sample", Inputs: []int{2}},
		{Op: "sample_grad", Inputs: []int{1, 1, 2}},
	} {
		bad := g
		bad.Nodes = append(bad.Nodes, n)
		if bad.Validate() == nil {
			t.Errorf("accepted %v", n)
		}
	}
}

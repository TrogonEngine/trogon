package pixelshader

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestShaderLanguages(t *testing.T) {
	graph := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{
		{Op: "uniform", Value: 15},
		{Op: "xyz", Inputs: []int{1}},
		{Op: "time"},
		{Op: "multiply", Inputs: []int{2, 3}},
		{Op: "mix", Inputs: []int{2, 4, 3}},
	}, Outputs: map[string]int{"color": 5}}
	for _, tc := range []struct {
		lang      Language
		slot, mix string
	}{
		{WGSL, "frame.shader_uniforms[15]", "let px5: vec3<f32> = mix(px2,px4,vec3<f32>(px3));"},
		{GLSL, "shaderUniforms[15]", "vec3 n5=mix(n2,n4,vec3(n3));"},
	} {
		code, err := tc.lang.Emit(graph, map[string]string{"time": "clockValue"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Reusing an input shares one temporary even across several consumers.
		if strings.Count(code, tc.slot) != 1 || strings.Count(code, "clockValue") != 1 || !strings.Contains(code, tc.mix) {
			t.Errorf("unexpected shader code:\n%s", code)
		}
		if _, err := tc.lang.Emit(graph, nil, nil); err == nil {
			t.Error("missing clock input accepted")
		}
	}
}

func TestShaderPassSelection(t *testing.T) {
	graph := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{
		{Op: "uniform", Value: 10},
		{Op: "xyz", Inputs: []int{1}},
		{Op: "uv"},
		{Op: "length", Inputs: []int{3}},
	}, Outputs: map[string]int{"color": 2, "opacity": 4}}
	if err := graph.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []Language{GLSL, WGSL} {
		selected := [129]bool{3: true, 4: true}
		code, err := lang.Emit(graph, map[string]string{"uv": "sampleUV"}, &selected)
		if err != nil || !strings.Contains(code, "sampleUV") || !strings.Contains(code, "length(") || strings.Count(code, ";") != 2 {
			t.Fatalf("opacity branch = %q, %v", code, err)
		}
		selected[1] = true
		if _, err := lang.Emit(graph, map[string]string{"uv": "sampleUV"}, &selected); err == nil {
			t.Error("fragment-only uniform accepted in a visibility pass")
		}
	}
}

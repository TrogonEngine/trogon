package main

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/scene3d"
	"testing"
)

func TestStudySave(t *testing.T) {
	const source = `{"meshes":[{"kind":"box","rotation":[0,0.3,1],"graph":{"nodes":[{"op":"uniform","value":15},{"op":"xyz","inputs":[1]}],"outputs":{"color":2}}},{"kind":"sphere"}],"uniforms":[[1,0,0,1]]}`
	original, e, err := parseRecipe(source)
	if err != nil {
		t.Fatal(err)
	}
	e.shaders.Time, e.shaders.Paused = 4.5, true
	e.shaders.Uniforms[15] = scene3d.Vec4{.25, .5, .75, 1}
	var first, second *object
	original.Visit(func(o *object) {
		if o.Geometry != nil && first == nil {
			first = o
		}
	})
	first.Position = v{1, 2, 3}
	first.Scale = v{-2, .5, 4}
	first.Material.Metallic = .42
	first.Material.Roughness = .16
	first.Material.Base = scene3d.RGB(0x326678)
	first.Rotation = mgl32.QuatRotate(.7, v{1, 0, 0}).Mul(first.Rotation)
	saved, err := saveStudy(source, original, e.shaders)
	if err != nil {
		t.Fatal(err)
	}
	model, settings, err := parseRecipe(string(saved))
	if err != nil {
		t.Fatal(err)
	}
	model.Visit(func(o *object) {
		if o.Geometry != nil && second == nil {
			second = o
		}
	})
	if settings.shaders != e.shaders || first.Position != second.Position || first.Scale != second.Scale ||
		!first.Rotation.Mat4().ApproxEqual(second.Rotation.Mat4()) ||
		second.Material.Metallic != .42 || second.Material.Roughness != .16 || second.Material.Hex() != 0x326678 ||
		second.Material.Graph.Outputs["color"] != 2 {
		t.Fatalf("lost state in %s", saved)
	}
	for _, input := range []string{
		`{"meshes":[{"kind":"box","quaternion":[0,0,0,0]}]}`,
		`{"meshes":[{"kind":"box"}],"uniforms":[[1,0,1]]}`,
		`{"meshes":[{"kind":"sphere","graph":{"nodes":[{"op":"normal"}],"outputs":{"red":1}}}]}`,
	} {
		if _, _, err := parseRecipe(input); err == nil {
			t.Fatal(input)
		}
	}
}

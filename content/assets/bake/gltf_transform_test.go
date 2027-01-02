package bake_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The "Rotation" quad of Khronos's TextureTransformTest has a marker where
// the arrow of its texture ends without the rotation, one where it ends with
// it and one where it ends with the opposite rotation. The quad is a metre
// wide around the origin, with UV (0, 0) at its top left.
func TestImportTextureRotationDirection(t *testing.T) {
	uv := func(x, y float32) []float32 { return []float32{x + 0.5, 0.5 - y} }
	unrotated := uv(0.27781745930520228, -0.27781745930520228)
	correct := uv(-0.079048224398401251, -0.51626748576241543)
	opposite := uv(0.51626748576241543, 0.079048224398401251)
	out, w := bakeOK(t, triangle(t, func(g *glb, _, prim, mat map[string]any) {
		prim["attributes"].(map[string]any)["TEXCOORD_0"] = g.vec2s(append(append([]float32{0, 0}, correct...), opposite...)...)
		mat["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["extensions"] = map[string]any{
			"KHR_texture_transform": map[string]any{"rotation": math.Pi / 8}}
	}))
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	m := out["mesh/0"].(*assets.Mesh)
	if got := attr(t, m, assets.AttrUV0, 1, 2); !near32(got, unrotated, 1e-6) {
		t.Errorf("the correct marker shows %v of the texture, want the arrow's end at %v", got, unrotated)
	}
	if got := attr(t, m, assets.AttrUV0, 2, 2); near32(got, unrotated, 0.1) {
		t.Errorf("the arrow ends at the marker of the opposite rotation")
	}
}

// A scale of zero hides a node until an animation makes it grow.
func TestImportZeroScale(t *testing.T) {
	out, _ := bakeOK(t, cubeWith(t, func(d map[string]any) { at(d, "nodes", 1)["scale"] = []float64{0, 0, 0} }))
	if got := out[""].(*assets.Model).Nodes[1].Scale; got != [3]float32{} {
		t.Errorf("scale %v, want 0", got)
	}
	out, _ = bakeOK(t, cubeWith(t, func(d map[string]any) { delete(at(d, "nodes", 1), "scale") }))
	if got := out[""].(*assets.Model).Nodes[1].Scale; got != [3]float32{1, 1, 1} {
		t.Errorf("without a scale: %v, want 1", got)
	}
}

// Tangents follow the UV set that the normal map is sampled with.
func TestImportTangentsOfSecondUVSet(t *testing.T) {
	for name, c := range map[string]struct {
		normal map[string]any
		want   []float32
	}{
		"first set":  {map[string]any{"index": 0}, []float32{-1, 0, 0, 1}},
		"second set": {map[string]any{"index": 0, "texCoord": 1}, []float32{1, 0, 0, 1}},
		"second set by the transform": {map[string]any{"index": 0, "extensions": map[string]any{
			"KHR_texture_transform": map[string]any{"texCoord": 1}}}, []float32{1, 0, 0, 1}},
		"a missing set": {map[string]any{"index": 0, "texCoord": 2}, []float32{-1, 0, 0, 1}},
	} {
		out, _ := bakeOK(t, triangle(t, func(g *glb, _, prim, mat map[string]any) {
			a := prim["attributes"].(map[string]any)
			a["TEXCOORD_0"] = g.vec2s(1, 0, 0, 0, 1, 1) // turned by 180 degrees
			a["TEXCOORD_1"] = g.vec2s(0, 1, 1, 1, 0, 0)
			mat["normalTexture"] = c.normal
		}))
		if got := attr(t, out["mesh/0"].(*assets.Mesh), assets.AttrTangent, 0, 4); !near32(got, c.want, 1e-6) {
			t.Errorf("%s: tangent %v, want %v", name, got, c.want)
		}
	}
}

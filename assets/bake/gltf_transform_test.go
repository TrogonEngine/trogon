package bake_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/assets"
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

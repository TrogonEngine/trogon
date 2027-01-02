package bake_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The specular colour has no upper bound. Its product with the reflectance
// of the index of refraction stops at 1, before the specular factor.
func TestImportBrightSpecularColour(t *testing.T) {
	src := func(color []float64) []byte {
		return triangle(t, func(_ *glb, _, _, mat map[string]any) {
			mat["extensions"] = map[string]any{
				"KHR_materials_specular": map[string]any{"specularFactor": 0.5, "specularColorFactor": color},
				"KHR_materials_ior":      map[string]any{"ior": 1.5}, // reflects 0.04
			}
		})
	}
	out, w := bakeOK(t, src([]float64{1, 2, 50}))
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	f0 := out["material/0"].(*assets.Material).Optics.DielectricF0
	if !near32(f0[:], []float32{0.02, 0.04, 0.5}, 1e-7) {
		t.Errorf("reflectance %v", f0)
	}
	if _, err := importBytes(t, "m.glb", src([]float64{1, -1, 1}), nil); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "invalid specularColorFactor") {
		t.Errorf("negative colour: %v", err)
	}
}

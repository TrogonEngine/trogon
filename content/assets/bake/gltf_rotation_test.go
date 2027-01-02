package bake_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Rotation keys may be normalised integers of four kinds, splines and their
// tangents included. Other outputs are floats only.
func TestImportPackedRotations(t *testing.T) {
	spin := func(path, mode string, times []float32, output func(g *glb) int) []byte {
		return triangle(t, func(g *glb, doc, _, _ map[string]any) {
			doc["animations"] = []any{map[string]any{"name": "spin",
				"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 0, "path": path}}},
				"samplers": []any{map[string]any{"input": g.scalar(times...), "output": output(g), "interpolation": mode}}}}
		})
	}
	for _, c := range []struct {
		name           string
		component, one int
		signed         bool
	}{{"byte", 5120, 127, true}, {"unsigned byte", 5121, 255, false}, {"short", 5122, 32767, true}, {"unsigned short", 5123, 65535, false}} {
		half := -c.one // half a turn back about X
		if !c.signed {
			half = c.one
		}
		sign := float32(half / c.one)
		want := [][4]float32{{0, 0, 0, 1}, {sign, 0, 0, 0}}
		check := func(mode string, src []byte) {
			out, w := bakeOK(t, src)
			if w != "" {
				t.Errorf("%s %s: warnings %s", c.name, mode, w)
			}
			keys := out[""].(*assets.Model).Animations[0].Channels[0].Keys
			first, last := keys[0], keys[len(keys)-1]
			if first.Value != want[0] || last.Value != want[1] || first.Tick != 0 || last.Tick != 60 {
				t.Errorf("%s %s: from %+v to %+v, want %v", c.name, mode, first, last, want)
			}
		}
		check("LINEAR", spin("rotation", "LINEAR", []float32{0, 1}, func(g *glb) int {
			return g.quantized(c.component, 4, true, 0, 0, 0, c.one, half, 0, 0, 0)
		}))
		check("CUBICSPLINE", spin("rotation", "CUBICSPLINE", []float32{0, 1}, func(g *glb) int {
			return g.quantized(c.component, 4, true,
				0, 0, 0, 0, 0, 0, 0, c.one, 0, 0, 0, 0,
				0, 0, 0, 0, half, 0, 0, 0, 0, 0, 0, 0)
		}))
	}
	for name, src := range map[string][]byte{
		"plain integers": spin("rotation", "LINEAR", []float32{0, 1}, func(g *glb) int {
			return g.quantized(5122, 4, false, 0, 0, 0, 1, 1, 0, 0, 0)
		}),
		"packed translation": spin("translation", "LINEAR", []float32{0, 1}, func(g *glb) int {
			return g.quantized(5122, 3, true, 0, 0, 0, 1, 0, 0)
		}),
	} {
		if _, err := importBytes(t, "m.glb", src, nil); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "invalid animation output") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

package bake_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Files may animate nodes that are not there to animate: a channel with no
// node is for an extension, and one outside the scene moves nothing.
func TestImportSkipsChannelsWithoutNode(t *testing.T) {
	move := func(targets ...map[string]any) []byte {
		return triangle(t, func(g *glb, doc, _, _ map[string]any) {
			doc["nodes"] = []any{map[string]any{"mesh": 0}, map[string]any{"name": "elsewhere"}}
			doc["scenes"] = []any{map[string]any{"nodes": []int{0}}}
			sampler := map[string]any{"input": g.scalar(0, 1), "output": g.vec3(0, 0, 0, 1, 2, 3)}
			var channels []any
			for _, target := range targets {
				target["path"] = "translation"
				channels = append(channels, map[string]any{"sampler": 0, "target": target})
			}
			doc["animations"] = []any{map[string]any{"name": "move", "samplers": []any{sampler}, "channels": channels}}
		})
	}
	out, w := bakeOK(t, move(map[string]any{}, map[string]any{"node": 1}, map[string]any{"node": 0}))
	clips := out[""].(*assets.Model).Animations
	if len(clips) != 1 || len(clips[0].Channels) != 1 || clips[0].Channels[0].Node != 0 || clips[0].Channels[0].Keys[1].Value != [4]float32{1, 2, 3} {
		t.Errorf("clips %+v", clips)
	}
	for _, want := range []string{`animation "move": a channel targets no node; not baked`, `animation "move": node 1 is not in the baked scene; its channels are not baked`} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings lack %q:\n%s", want, w)
		}
	}
	// A clip with no other channel is left out.
	out, _ = bakeOK(t, move(map[string]any{"node": 1}))
	if clips := out[""].(*assets.Model).Animations; len(clips) != 0 {
		t.Errorf("clips %+v", clips)
	}
	if _, err := importBytes(t, "m.glb", move(map[string]any{"node": 2}), nil); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "node 2 of 2") {
		t.Errorf("a node that is not in the file: %v", err)
	}
}

// Skins may share one accessor of inverse bind matrices, which then has more
// of them than the smaller skin has joints.
func TestImportSpareBindMatrices(t *testing.T) {
	matrices := func(n int) []byte {
		return triangle(t, func(g *glb, doc, prim, _ map[string]any) {
			a := prim["attributes"].(map[string]any)
			a["JOINTS_0"] = g.quantized(5121, 4, false, make([]int, 12)...)
			a["WEIGHTS_0"] = g.floats("VEC4", 4, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0)
			doc["nodes"] = []any{map[string]any{"mesh": 0, "skin": 0}, map[string]any{}, map[string]any{}}
			doc["scenes"] = []any{map[string]any{"nodes": []int{0, 1, 2}}}
			var m []float32
			for i := range n {
				m = append(m, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, float32(i+1), 0, 0, 1)
			}
			doc["skins"] = []any{map[string]any{"joints": []int{1, 2}, "inverseBindMatrices": g.floats("MAT4", 16, m...)}}
		})
	}
	out, w := bakeOK(t, matrices(3))
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	b := out[""].(*assets.Model).Bindings[0]
	if len(b.InverseBind) != 2 || b.InverseBind[0][12] != 1 || b.InverseBind[1][12] != 2 {
		t.Errorf("inverse bind %v", b.InverseBind)
	}
	if _, err := importBytes(t, "m.glb", matrices(1), nil); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "wrong inverse bind count") {
		t.Errorf("too few matrices: %v", err)
	}
}

package bake_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestGLTFKeepsIDs(t *testing.T) {
	// Two cubes under the named IDs; nil leaves an element without extras.
	file := func(swap bool, meshIDs ...any) map[string]assets.Asset {
		t.Helper()
		doc, bin := splitGLB(t, glbtest.Cube())
		id := func(v any) map[string]any { return map[string]any{bake.IDExtra: v} }
		first := doc["meshes"].([]any)[0].(map[string]any)
		second := maps.Clone(first)
		first["name"], second["name"] = "one", "two"
		first["extras"], second["extras"] = id(meshIDs[0]), id(meshIDs[1])
		meshes := []any{first, second}
		if swap {
			slices.Reverse(meshes)
		}
		doc["meshes"] = meshes
		doc["materials"].([]any)[0].(map[string]any)["extras"] = id("skin")
		doc["images"].([]any)[0].(map[string]any)["extras"] = id("photo")
		in, err := importBytes(t, "a.glb", glbtest.GLB(mustJSON(t, doc), bin), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := decoded(t, in)
		got["warnings"] = nil
		for _, w := range in.Warnings() {
			got["warning: "+w] = nil
		}
		mesh, _ := got["mesh/id/a"].(*assets.Mesh)
		if mesh == nil || !slices.Contains(mesh.Materials, in.GUIDOf(assets.KindMaterial, "material/id/skin")) {
			t.Errorf("mesh a does not use the material by its ID: %+v", mesh)
		}
		mat, _ := got["material/id/skin"].(*assets.Material)
		if mat == nil || mat.Textures[assets.SlotBaseColor].Texture != in.GUIDOf(assets.KindTexture, "image/id/photo/srgb") || got["image/id/photo/srgb"] == nil {
			t.Errorf("the material does not use the image by its ID: %+v", mat)
		}
		return got
	}
	for _, swap := range []bool{false, true} {
		got := file(swap, "a", "b")
		if a, b := got["mesh/id/a"].(*assets.Mesh).Name, got["mesh/id/b"].(*assets.Mesh).Name; a != "one" || b != "two" {
			t.Errorf("swapped %t: a is %q and b is %q", swap, a, b)
		}
	}
	for name, c := range map[string]struct {
		id   any
		warn string
	}{
		"twice": {"a", "also that of mesh 0"}, "a path": {"../b", "letters"}, "empty": {"", "letters"},
		"long": {strings.Repeat("x", 65), "letters"}, "a number": {7, "letters"},
	} {
		got := file(false, "a", c.id)
		if got["mesh/1"] == nil {
			t.Errorf("%s: the second mesh is not under its index", name)
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(got)), func(k string) bool {
			return strings.HasPrefix(k, "warning: ") && strings.Contains(k, c.warn)
		}) {
			t.Errorf("%s: no warning about %q", name, c.warn)
		}
	}
}

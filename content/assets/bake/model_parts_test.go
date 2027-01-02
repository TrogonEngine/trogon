package bake_test

import (
	"encoding/json/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestReviewedModelParts(t *testing.T) {
	data := glbtest.Cube()
	makeInput := func(parts []bake.ModelPart) *bake.ImportContext {
		settings, err := json.Marshal(bake.GLTFSettings{Parts: parts})
		if err != nil {
			t.Fatal(err)
		}
		return bake.NewImportContext("cube.glb", testGUID, data, settings, assets.Limits{}, nil)
	}
	parts, err := bake.ModelParts(t.Context(), makeInput(nil))
	if err != nil || len(parts) != 3 {
		t.Fatal(parts, err)
	}
	parts[0].Target = "mesh/id/previous"
	parts[1].Target = "material/19"
	parts[2].Target = "image/id/previous"
	in := makeInput(parts)
	imp := bake.GLTFImporter{}
	if err = imp.Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	bake.CheckListing(t, imp, in)
	got := decoded(t, in)
	if !slices.Contains(got["mesh/id/previous"].(*assets.Mesh).Materials, in.GUIDOf(assets.KindMaterial, "material/19")) ||
		got["material/19"].(*assets.Material).Textures[assets.SlotBaseColor].Texture != in.GUIDOf(assets.KindTexture, "image/id/previous/srgb") {
		t.Fatal("links between remapped parts lost")
	}
	parts[0].Name += "changed"
	if err = imp.Import(t.Context(), makeInput(parts)); err == nil {
		t.Fatal("stale mapping accepted")
	}
	if _, err = bake.ModelParts(t.Context(), makeInput(parts)); err != nil {
		t.Fatal("cannot refresh review", err)
	}
	for _, key := range []string{"mesh/00", "mesh/id/", "material/0", "mesh/../name", "mesh/1"} {
		if bake.ValidateModelParts([]bake.ModelPart{{Source: "mesh/0", Target: key}, {Source: "mesh/1", Target: "mesh/1"}}) == nil {
			t.Fatal("bad target", key)
		}
	}
}

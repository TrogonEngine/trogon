package browser

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
)

func TestModelReviewMatching(t *testing.T) {
	old := []bake.ModelPart{
		{Source: "mesh/0", Name: "Door", Target: "mesh/0", Symbol: "Door"},
		{Source: "mesh/1", Name: "Roof", Target: "mesh/1"},
		{Source: "mesh/id/X", Name: "House", Target: "mesh/7"},
		{Source: "material/0", Name: "Wall", Target: "material/0"}}
	now := slices.Clone(old)
	now[0].Name = "Roof"
	now[1].Name = "Window"
	now[2].Name = "Building"
	for i := range now {
		now[i].Target = now[i].Source
		now[i].Symbol = ""
	}
	r := matchParts(old, now)
	if !slices.Equal(r.Match, []int{1, -1, 2, 3}) {
		t.Fatal(r.Match)
	}
	out, err := r.Parts()
	if err != nil || out[1].Target == "mesh/0" || out[1].Target == "mesh/1" || out[2].Target != "mesh/7" {
		t.Fatal(out, err)
	}
	if r.Assign(1, 3) == nil || r.Assign(1, 0) != nil {
		t.Fatal("kind check")
	}
	out, err = r.Parts()
	if err != nil || out[1].Target != "mesh/0" || out[1].Symbol != "Door" {
		t.Fatal(out, err)
	}
	if r.Assign(0, 0) != nil || !slices.Equal(r.Match, []int{0, 1, 2, 3}) || r.Incoming[0].Symbol != "Door" {
		t.Fatal("swap")
	}
}
func TestReviewModelSourceRace(t *testing.T) {
	root, _ := setup(t)
	file := twoPlates(t)
	item, err := Import(t.Context(), root, "plates.glb", file)
	if err != nil {
		t.Fatal(err)
	}
	old, err := ReadImportSettings(root, item)
	if err != nil {
		t.Fatal(err)
	}
	review, err := old.ReviewModel(t.Context(), root, item)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := review.Parts()
	if err != nil || len(parts) != 4 {
		t.Fatal(parts, err)
	}
	raw, err := json.Marshal(parts)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]jsontext.Value{"parts": raw}
	if err = root.WriteFile(item.Path, append(file, 0), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Reimport(t.Context(), root, item, old, values); !errors.Is(err, document.ErrExternal) {
		t.Fatal(err)
	}
	if err = root.WriteFile(item.Path, file, 0600); err != nil {
		t.Fatal(err)
	}
	next, _, err := Reimport(t.Context(), root, item, old, values)
	if err != nil {
		t.Fatal(err)
	}
	r, err := next.ReviewModel(t.Context(), root, item)
	if err != nil || !slices.Equal(r.Match, []int{0, 1, 2, 3}) {
		t.Fatal(r, err)
	}
}

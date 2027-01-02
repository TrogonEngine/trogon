package browser

import (
	"errors"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"slices"
	"testing"
)

func TestAssetMetadata(t *testing.T) {
	root, img := setup(t)
	it, err := Import(t.Context(), root, "photo.png", img)
	if err != nil {
		t.Fatal(err)
	}
	d, err := ReadMetadata(root, it)
	if err != nil {
		t.Fatal(err)
	}
	d.Symbol = "bad()"
	if d.Save(t.Context(), root) == nil {
		t.Fatal("invalid Go symbol accepted")
	}
	d.Symbol = "Photo"
	d.Tags = []string{"sky", " cloud", "sky"}
	if err = d.Save(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if err = d.Save(t.Context(), root); !errors.Is(err, document.ErrExternal) {
		t.Fatal(err)
	}
	d, err = ReadMetadata(root, it)
	if err != nil || d.Symbol != "Photo" || !slices.Equal(d.Tags, []string{"cloud", "sky"}) {
		t.Fatal(d, err)
	}
}

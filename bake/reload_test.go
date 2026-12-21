package bake

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReloadRejectsInvalidMeta(t *testing.T) {
	root := t.TempDir()
	writePackTree(t, root)
	b := openBaker(t, root, packImporters(nil)...)
	if err := b.BakeAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	g, _ := b.GUIDOf("t.png")
	name := "t.png.meta"
	orig, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"{", `{"schema_version":1,"guid":"` + g.String() + `","importer":"bad"}`} {
		writeFiles(t, root, map[string]string{name: data})
		changed, err := b.Changed(t.Context(), []string{name})
		if err == nil || !slices.Contains(changed, g) {
			t.Fatal("missing failed texture", changed, err)
		}
		if _, err := b.Open(t.Context(), g); err == nil {
			t.Fatal("served stale settings on bad metadata")
		}
		writeFiles(t, root, map[string]string{name: string(orig)})
		changed, err = b.Changed(t.Context(), []string{name})
		if err != nil || !slices.Contains(changed, g) {
			t.Fatal("no recovery", changed, err)
		}
		if _, err := b.Open(t.Context(), g); err != nil {
			t.Fatal(err)
		}
	}
}

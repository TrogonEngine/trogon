package studio

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
)

// TestLibraryListsChangedPaths checks that updating the listing by the
// changed paths gives what a whole listing gives.
func TestLibraryListsChangedPaths(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	material := []byte(`{"schema_version":1}`)
	add := func(name string) {
		t.Helper()
		if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := browser.Import(ctx, root, name, material); err != nil {
			t.Fatal(err)
		}
	}
	var l library
	check := func(what string, changed ...string) {
		t.Helper()
		got, err := l.list(ctx, root, changed)
		want, wantErr := browser.ListContext(ctx, root)
		if (err == nil) != (wantErr == nil) || !slices.Equal(got, want) {
			t.Fatalf("%s: got %v %v, want %v %v", what, got, err, want, wantErr)
		}
	}
	add("a.material")
	add("a/x.material")
	add("b.material")
	check("first listing")
	add("a/y.material")
	check("added", "a/y.material", "a/y.material.meta")
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	check("untracked", "notes.txt")
	if err := root.Remove("b.material"); err != nil {
		t.Fatal(err)
	}
	check("removed source", "b.material")
	if err := root.Remove("b.material.meta"); err != nil {
		t.Fatal(err)
	}
	check("removed sidecar", "b.material.meta")
	add("c/d/e.material")
	check("new folder", "c")
	if err := os.RemoveAll(filepath.Join(dir, "c")); err != nil {
		t.Fatal(err)
	}
	check("folder gone", "c")
	// A copied sidecar gives two files one GUID: only the whole listing
	// finds the first of them.
	meta, err := root.ReadFile("a.material.meta")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("z.material", material, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("z.material.meta", meta, 0o600); err != nil {
		t.Fatal(err)
	}
	check("duplicate GUID", "z.material.meta")
	if err := root.Remove("z.material.meta"); err != nil {
		t.Fatal(err)
	}
	check("after a failed listing", "z.material.meta")
	check("again", "a.material")
}

// BenchmarkLibraryList is the listing behind one watcher report in a
// folder of 2000 assets: the whole folder, or the one changed file.
func BenchmarkLibraryList(b *testing.B) {
	dir := b.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	for i := range 2000 {
		name := filepath.Join(string(rune('a'+i%20)), "m"+string(rune('a'+i/20%26))+string(rune('a'+i/520))+".material")
		if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			b.Fatal(err)
		}
		if _, err := browser.Import(ctx, root, filepath.ToSlash(name), []byte(`{"schema_version":1}`)); err != nil {
			b.Fatal(err)
		}
	}
	for _, mode := range []string{"whole", "changed"} {
		b.Run(mode, func(b *testing.B) {
			var l library
			if _, err := l.list(ctx, root, nil); err != nil {
				b.Fatal(err)
			}
			var changed []string
			if mode == "changed" {
				changed = []string{"c/mba.material"}
			}
			b.ResetTimer()
			for range b.N {
				items, err := l.list(ctx, root, changed)
				if err != nil || len(items) == 0 {
					b.Fatal(err)
				}
			}
		})
	}
}

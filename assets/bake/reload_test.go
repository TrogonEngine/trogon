package bake

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/assets"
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

func TestReloadFollowsRename(t *testing.T) {
	for _, to := range []string{"boulder.wgsl", "stone.wgsl"} {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"rock.wgsl": "fn f() {}\n"})
		b := openBaker(t, root)
		if err := b.BakeAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		g, _ := b.GUIDOf("rock.wgsl")
		for _, ext := range []string{"", MetaExt} {
			if err := os.Rename(filepath.Join(root, "rock.wgsl"+ext), filepath.Join(root, to+ext)); err != nil {
				t.Fatal(err)
			}
		}
		paths := []string{"rock.wgsl", "rock.wgsl.meta", to, to + MetaExt}
		slices.Sort(paths)
		if changed, err := b.Changed(t.Context(), paths); err != nil || !slices.Contains(changed, g) {
			t.Errorf("%s: changed %v, error %v", to, changed, err)
		}
		if _, err := b.Open(t.Context(), g); err != nil {
			t.Errorf("%s: %v", to, err)
		}
		if now, _ := b.GUIDOf(to); now != g {
			t.Errorf("%s has GUID %v, want %v", to, now, g)
		}
	}
}

// Sources that exchange their names keep their GUIDs, in one batch.
func TestReloadFollowsSwap(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n", "b.wgsl": "fn b() {}\n"})
	b := openBaker(t, root)
	if err := b.BakeAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	ga, _ := b.GUIDOf("a.wgsl")
	gb, _ := b.GUIDOf("b.wgsl")
	for _, m := range [][2]string{{"a.wgsl", "c"}, {"b.wgsl", "a.wgsl"}, {"c", "b.wgsl"}} {
		for _, ext := range []string{"", MetaExt} {
			if err := os.Rename(filepath.Join(root, m[0]+ext), filepath.Join(root, m[1]+ext)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := b.Changed(t.Context(), []string{"a.wgsl", "a.wgsl.meta", "b.wgsl", "b.wgsl.meta"}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]assets.GUID{"a.wgsl": gb, "b.wgsl": ga} {
		if got, _ := b.GUIDOf(p); got != want {
			t.Errorf("%s has GUID %v, want %v", p, got, want)
		}
		if _, err := b.Open(t.Context(), want); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if p := b.Problems(); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

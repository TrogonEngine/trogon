package bake

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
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

// A copy takes the GUID over once the original gives it up, in a later batch.
func TestReloadFollowsCopy(t *testing.T) {
	for name, giveUp := range map[string]func(root string) error{
		"deleted": func(root string) error {
			return errors.Join(os.Remove(filepath.Join(root, "rock.wgsl")), os.Remove(filepath.Join(root, "rock.wgsl.meta")))
		},
		"new GUID": func(root string) error {
			return os.WriteFile(filepath.Join(root, "rock.wgsl.meta"), []byte(`{"schema_version": 1, "guid": "`+assets.NewGUID().String()+`", "importer": "wgsl"}`), 0o644)
		},
	} {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"rock.wgsl": "fn f() {}\n"})
		b := openBaker(t, root)
		if err := b.BakeAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		g, _ := b.GUIDOf("rock.wgsl")
		for _, ext := range []string{"", MetaExt} {
			data, err := os.ReadFile(filepath.Join(root, "rock.wgsl"+ext))
			if err != nil {
				t.Fatal(err)
			}
			writeFiles(t, root, map[string]string{"boulder.wgsl" + ext: string(data), "stone.wgsl" + ext: string(data)})
		}
		if _, err := b.Changed(t.Context(), []string{"boulder.wgsl", "boulder.wgsl.meta", "stone.wgsl", "stone.wgsl.meta"}); err == nil {
			t.Errorf("%s: the copies have the GUID of a source that is still there", name)
		}
		if err := os.Remove(filepath.Join(root, "boulder.wgsl")); err != nil {
			t.Fatal(err)
		}
		if err := giveUp(root); err != nil {
			t.Fatal(err)
		}
		if changed, err := b.Changed(t.Context(), []string{"rock.wgsl", "rock.wgsl.meta"}); err != nil || !slices.Contains(changed, g) {
			t.Errorf("%s: changed %v, error %v", name, changed, err)
		}
		if now, _ := b.GUIDOf("stone.wgsl"); now != g {
			t.Errorf("%s: the copy has GUID %v, want %v", name, now, g)
		}
		if _, err := b.Open(t.Context(), g); err != nil {
			t.Errorf("%s: %v", name, err)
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

// A file that comes back after its reader failed on it is a change of the
// reader, and so is one that the reader named first.
func TestReloadRetriesMissingFile(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "#include \"inc.wgsl\"\nfn a() {}\n"})
	b := openBaker(t, root)
	g, _ := b.GUIDOf("a.wgsl")
	if err := b.BakeAll(t.Context()); err == nil {
		t.Fatal("baked without the include")
	}
	for range 2 {
		writeFiles(t, root, map[string]string{"inc.wgsl": "fn i() {}\n"})
		if changed, err := b.Changed(t.Context(), []string{"inc.wgsl"}); err != nil || !slices.Contains(changed, g) {
			t.Fatalf("include added: changed %v, error %v", changed, err)
		}
		if err := os.Remove(filepath.Join(root, "inc.wgsl")); err != nil {
			t.Fatal(err)
		}
		if changed, err := b.Changed(t.Context(), []string{"inc.wgsl"}); err == nil || !slices.Contains(changed, g) {
			t.Fatalf("include removed: changed %v, error %v", changed, err)
		}
	}
}

// The same for a source that is read by its GUID.
func TestReloadRetriesMissingSource(t *testing.T) {
	root := t.TempDir()
	id := assets.NewGUID()
	writeFiles(t, root, map[string]string{"level.ref": id.String()})
	b := openBaker(t, root, packImporters(nil)...)
	g, _ := b.GUIDOf("level.ref")
	if err := b.BakeAll(t.Context()); err == nil {
		t.Fatal("baked without the source")
	}
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n", "a.wgsl.meta": `{"schema_version": 1, "guid": "` + id.String() + `", "importer": "wgsl"}`})
	if changed, err := b.Changed(t.Context(), []string{"a.wgsl", "a.wgsl.meta"}); err != nil || !slices.Contains(changed, g) {
		t.Fatalf("changed %v, error %v", changed, err)
	}
}

// An importer may go on without a file. Its cached bake holds only while the
// file is missing.
func TestMissingIncludeAppears(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"m.mtlx": `<?xml version="1.0"?><materialx version="1.39"><include href="nodes.xml"/>
<my_tint name="T" type="color3"/>
<standard_surface name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="T"/></standard_surface>
<surfacematerial name="M" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S"/></surfacematerial></materialx>`})
	b := openBaker(t, root)
	first, err := b.Bake(t.Context(), "m.mtlx")
	if err != nil || len(first.Warnings) == 0 {
		t.Fatalf("%+v, %v", first, err)
	}
	if r, err := openBaker(t, root).Bake(t.Context(), "m.mtlx"); err != nil || !r.Cached {
		t.Errorf("still missing: %+v, %v", r, err)
	}
	g := first.Outputs[0].GUID
	old, err := b.Open(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"nodes.xml": `<?xml version="1.0"?><materialx version="1.39"><nodedef name="ND_my_tint" node="my_tint"><output name="out" type="color3"/></nodedef>
<nodegraph name="NG_my_tint" nodedef="ND_my_tint"><constant name="c" type="color3"><input name="value" type="color3" value="1,0,0"/></constant><output name="out" type="color3" nodename="c"/></nodegraph></materialx>`})
	restarted, err := openBaker(t, root).Open(t.Context(), g)
	if err != nil || bytes.Equal(restarted, old) {
		t.Errorf("a new baker served the bake without the include, error %v", err)
	}
	if changed, err := b.Changed(t.Context(), []string{"nodes.xml"}); err != nil || !slices.Contains(changed, g) {
		t.Errorf("changed %v, error %v", changed, err)
	}
	if got, err := b.Open(t.Context(), g); err != nil || !bytes.Equal(got, restarted) {
		t.Errorf("the running baker differs from a new one, error %v", err)
	}
}

// slowImporter bakes the bytes of dep.txt. It waits after it read them.
type slowImporter struct{ read, wait chan struct{} }

func (slowImporter) Name() string         { return "slow" }
func (slowImporter) Version() int         { return 1 }
func (slowImporter) Extensions() []string { return []string{".slow"} }
func (s slowImporter) Import(_ context.Context, in *ImportContext) error {
	data, err := in.ReadFile("dep.txt")
	if err != nil {
		return err
	}
	s.read <- struct{}{}
	<-s.wait
	in.Emit("", &assets.Blob{Data: data})
	return nil
}

func TestReloadDuringFirstBake(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.slow": "x", "dep.txt": "old"})
	imp := slowImporter{make(chan struct{}, 2), make(chan struct{})}
	b := openBaker(t, root, imp)
	g, _ := b.GUIDOf("a.slow")
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = b.Open(t.Context(), g)
	}()
	<-imp.read
	writeFiles(t, root, map[string]string{"dep.txt": "new"})
	reported := make(chan struct{})
	var changed []assets.GUID
	var err error
	go func() {
		defer close(reported)
		changed, err = b.Changed(t.Context(), []string{"dep.txt"})
	}()
	// It has to wait for the bake.
	select {
	case <-reported:
	case <-time.After(50 * time.Millisecond):
	}
	close(imp.wait)
	<-first
	<-reported
	if err != nil || !slices.Contains(changed, g) {
		t.Errorf("changed %v, error %v", changed, err)
	}
	if data, err := b.Open(t.Context(), g); err != nil || !bytes.Contains(data, []byte("new")) {
		t.Errorf("served the old bytes, error %v", err)
	}
}

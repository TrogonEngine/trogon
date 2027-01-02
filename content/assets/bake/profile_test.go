package bake

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

type profileImporter struct {
	Importer
	target     string
	generation int
}

func (i profileImporter) Version() int { return i.Importer.Version() + i.generation }
func (i profileImporter) Import(ctx context.Context, in *ImportContext) error {
	if in.Target != i.target {
		return fmt.Errorf("target %q, want %q", in.Target, i.target)
	}
	return i.Importer.Import(ctx, in)
}

func TestBakeProfileInputs(t *testing.T) {
	root := t.TempDir()
	writePackTree(t, root)
	rec := &recorder{}
	all := []string{"cube.glb", "level.ref", "m.material", "shaders/a.wgsl", "shaders/b.wgsl", "shaders/c.wgsl", "shaders/common.wgsl", "t.png"}
	run := func(target string, version int, limits assets.Limits, want []string) {
		t.Helper()
		cfg := Config{Root: root, Target: target, Limits: limits}
		cfg.Importers = packImporters(func(imp Importer) Importer {
			change := 0
			if imp.Name() == "texture" {
				change = version
			}
			return recording{profileImporter{imp, target, change}, rec}
		})
		got := exportPack(t, cfg, t.TempDir())
		if paths := rec.take(); !slices.Equal(paths, want) {
			t.Fatalf("%s version %d: imported %v, want %v", target, version, paths, want)
		}
		cfg.Root = t.TempDir()
		copyTree(t, root, cfg.Root)
		samePack(t, got, exportPack(t, cfg, t.TempDir()))
		rec.take()
		t.Logf("target %q texture revision +%d imported %v, %d objects match clean", target, version, want, len(got))
	}
	lim := assets.DefaultLimits()
	run("desktop", 0, lim, all)
	run("desktop", 0, lim, nil)
	run("desktop", 1, lim, []string{"t.png"})
	run("mobile", 1, lim, all)
	run("desktop", 1, lim, nil)
	lim.MaxTextureSize = 8
	run("desktop", 1, lim, all)
	run("desktop", 1, lim, nil)
}

func TestRemovedPackInputs(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	writePackTree(t, root)
	cfg := Config{Root: root}
	original := exportPack(t, cfg, out)
	for _, p := range []string{"shaders/c.wgsl", "shaders/c.wgsl.meta"} {
		if err := os.Remove(filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	after := exportPack(t, cfg, out)
	if len(after) != len(original)-1 {
		t.Fatal("removed shader was retained")
	}
	clean := t.TempDir()
	copyTree(t, root, clean)
	samePack(t, after, exportPack(t, Config{Root: clean}, t.TempDir()))
	include := filepath.Join(root, "shaders/common.wgsl")
	if err := os.Remove(include); err != nil {
		t.Fatal(err)
	}
	b := openBaker(t, root, packImporters(nil)...)
	if err := b.Export(t.Context(), out); err == nil {
		t.Fatal("missing include served from cache")
	}
	samePack(t, after, readPack(t, out))
	writeFiles(t, root, map[string]string{"shaders/common.wgsl": "const A = 19;\n"})
	clean = t.TempDir()
	copyTree(t, root, clean)
	samePack(t, exportPack(t, cfg, out), exportPack(t, Config{Root: clean}, t.TempDir()))
}

func TestManifestChecksBeforePublish(t *testing.T) {
	c := cache{dir: t.TempDir()}
	sum, err := c.writeObject([]byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	const key = "test"
	m := manifest{SchemaVersion: ManifestSchemaVersion, Source: "first", Outputs: []manifestOutput{{Kind: assets.KindTexture, GUID: assets.NewGUID(), Object: sum}}}
	if err := c.writeManifest(t.Context(), key, &m); err != nil {
		t.Fatal(err)
	}
	bad, err := c.writeObject([]byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	m.Source = "second"
	m.Outputs = append(m.Outputs, manifestOutput{Kind: assets.KindTexture, GUID: assets.NewGUID(), Object: bad})
	if err := os.WriteFile(c.objectPath(bad), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.writeManifest(t.Context(), key, &m); !errors.Is(err, assets.ErrCorrupt) {
		t.Fatal(err)
	}
	got, err := c.readManifest(key)
	if err != nil || got.Source != "first" {
		t.Fatal("replaced valid manifest", got, err)
	}
}

package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A consuming asset reads the material by GUID. This exercises the real
// reverse dependency graph for both the source and the sidecar.
type materialConsumer struct{ bake.RawImporter }

func (materialConsumer) Name() string { return "test.consumer" }
func (materialConsumer) Import(_ context.Context, in *bake.ImportContext) error {
	id, err := assets.ParseGUID(string(in.Source))
	if err != nil {
		return err
	}
	_, data, err := in.ReadSource(id)
	if err != nil {
		return err
	}
	in.Emit("", &assets.Blob{Data: data})
	return nil
}

type materialState struct {
	index                                []Item
	preview, material, consumer, sidecar []byte
	textures                             []assets.GUID
	dependants                           []string
}

// Reopen from disk with the indicated cache. A cancelled operation must
// leave the same source, indices and pixel output even after restarting.
func reopened(t *testing.T, dir, cache string, item Item) materialState {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	b, err := bake.Open(bake.Config{Root: dir, CacheDir: cache, Log: slog.New(slog.DiscardHandler), Importers: append(bake.DefaultImporters(),
		materialConsumer{bake.RawImporter{Exts: []string{".ref"}}})})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.BakeAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if problems := b.Problems(); len(problems) != 0 {
		t.Fatal(problems)
	}
	index, err := List(root)
	if err != nil || !slices.Contains(index, item) || len(index) != 4 {
		t.Fatalf("index: %+v %v", index, err)
	}
	img, err := Thumbnail(t.Context(), root, item)
	if err != nil {
		t.Fatal(err)
	}
	side, err := root.ReadFile(item.Path + bake.MetaExt)
	if err != nil {
		t.Fatal(err)
	}
	data, err := b.Open(t.Context(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, mat, err := assets.DecodeMaterial(data, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	id, ok := b.GUIDOf("level.ref")
	if !ok {
		t.Fatal("consumer missing")
	}
	ref, err := b.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	deps := b.Dependants(item.Path)
	if !slices.Equal(deps, []string{"level.ref", item.Path}) || !slices.Equal(deps, b.Dependants(item.Path+bake.MetaExt)) {
		t.Fatalf("wrong source or sidecar dependants: %v", deps)
	}
	return materialState{index, img.Pix, data, ref, side, mat.Dependencies(), deps}
}

type stopRead struct{ cancel context.CancelFunc }

func (r stopRead) Read(p []byte) (int, error) {
	r.cancel()
	return copy(p, "{"), nil
}

func TestMaterialReimport(t *testing.T) {
	for _, phase := range []string{"reading", "converting", "previewing", "publishing"} {
		t.Run(phase, func(t *testing.T) {
			root, png := setup(t)
			ctx := t.Context()
			a, err := Import(ctx, root, "a.png", png)
			if err != nil {
				t.Fatal(err)
			}
			b, err := Import(ctx, root, "b.png", png)
			if err != nil {
				t.Fatal(err)
			}
			source := func(tex Item, green int) []byte {
				return fmt.Appendf(nil, `{"schema_version":1,"emissive":[0,%d,0],"textures":{"base_color":{"texture":"%s"}}}`, green, tex.ID)
			}
			old, next := source(a, 0), source(b, 1)
			item, err := Import(ctx, root, "wall.material", old)
			if err != nil {
				t.Fatal(err)
			}
			if err := root.WriteFile("level.ref", []byte(item.ID.String()), 0600); err != nil {
				t.Fatal(err)
			}
			cache := t.TempDir()
			before := reopened(t, root.Name(), cache, item)
			clean := t.TempDir()
			if err := os.CopyFS(clean, root.FS()); err != nil {
				t.Fatal(err)
			}
			job, cancel := context.WithCancel(ctx)
			defer cancel()
			var input io.Reader = bytes.NewReader(next)
			if phase == "reading" {
				input = stopRead{cancel}
			}
			// Run on an asset worker. Publication is interrupted with the
			// complete replacement on disk but before its final rename.
			done := make(chan error, 1)
			go func() {
				img, err := ReimportMaterial(job, root, item, input, func(step string) {
					if step == phase && phase != "reading" {
						cancel()
					}
				})
				if img != nil {
					err = errors.New("published a cancelled preview")
				}
				done <- err
			}()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			entries, err := fs.ReadDir(root.FS(), ".")
			if err != nil || len(entries) != 8 {
				t.Fatalf("unexpected files: %v, %v", entries, err)
			}
			if got := reopened(t, root.Name(), cache, item); !reflect.DeepEqual(before, got) {
				t.Fatal("cancellation changed the saved material, preview or dependencies")
			}
			if err := root.Close(); err != nil {
				t.Fatal(err)
			}
			retry, err := os.OpenRoot(root.Name())
			if err != nil {
				t.Fatal(err)
			}
			defer retry.Close()
			img, err := ReimportMaterial(ctx, retry, item, bytes.NewReader(next), nil)
			if err != nil {
				t.Fatal(err)
			}
			result := reopened(t, retry.Name(), cache, item)
			if err := os.WriteFile(clean+"/wall.material", next, 0600); err != nil {
				t.Fatal(err)
			}
			want := reopened(t, clean, t.TempDir(), item)
			if !reflect.DeepEqual(result, want) || !bytes.Equal(result.preview, img.Pix) ||
				bytes.Equal(result.preview, before.preview) || bytes.Equal(result.consumer, before.consumer) ||
				!bytes.Equal(result.sidecar, before.sidecar) || !slices.Equal(result.textures, []assets.GUID{b.ID}) {
				t.Fatal("retry does not match a clean material, preview and dependency graph")
			}
		})
	}
}

func TestMaterialReimportConflict(t *testing.T) {
	root, _ := setup(t)
	const original = `{"schema_version":1}`
	const next = `{"schema_version":1,"metallic":1}`
	const external = `{"schema_version":1,"roughness":0.2}`
	item, err := Import(t.Context(), root, "wall.material", []byte(original))
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"bad JSON", fmt.Sprintf(`{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, assets.NewGUID())} {
		if _, err := ReimportMaterial(t.Context(), root, item, strings.NewReader(source), nil); err == nil {
			t.Fatal("invalid replacement accepted")
		}
	}
	if data, err := root.ReadFile(item.Path); err != nil || string(data) != original {
		t.Fatal("bad input replaced the source", err)
	}
	for _, name := range []string{item.Path, item.Path + bake.MetaExt} {
		_, err := ReimportMaterial(t.Context(), root, item, strings.NewReader(next), func(step string) {
			if step == "publishing" {
				if err := root.WriteFile(name, []byte(external), 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
		if !errors.Is(err, document.ErrExternal) {
			t.Fatalf("missed concurrent edit of %s: %v", name, err)
		}
		if data, err := root.ReadFile(item.Path); err != nil || string(data) != external {
			t.Fatal("overwrote external edit", err)
		}
	}
}

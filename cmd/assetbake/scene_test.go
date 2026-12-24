package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	runtimeassets "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/assets/bake/glbtest"
	"github.com/trogonengine/trogon/assets/pak"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/world"
)

func TestScenePackage(t *testing.T) {
	id := func(n int) assets.GUID { return assets.MustParseGUID(fmt.Sprintf("12340000-0000-4000-8000-%012d", n)) }
	mesh := assets.DeriveGUID(id(1), assets.KindMesh, "mesh/0")
	var texture bytes.Buffer
	if err := png.Encode(&texture, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	files := []struct {
		name, importer string
		data           []byte
	}{
		{"cube.glb", "gltf", glbtest.Cube()},
		{"paint.png", "texture", texture.Bytes()},
		{"paint.material", "material", fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, id(2))},
		{"model.prefab", "world.scene", fmt.Appendf(nil, `{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{"position":[1,0,0]},"gfx.mesh_instance":{"mesh":"%s","material":"%s"}}}]}`, id(10), mesh, id(3))},
		{"level.scene", "world.scene", fmt.Appendf(nil, `{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s"}]}`, id(11), id(4))},
	}
	install := t.TempDir()
	path := filepath.Join(install, "game.pak")
	var original []byte
	for runNum := range 2 {
		// Remove the authoring tree and cache at subtest exit.
		if !t.Run(fmt.Sprintf("build%d", runNum), func(t *testing.T) {
			root, cache := t.TempDir(), t.TempDir()
			for n := range files {
				i := n
				if runNum == 1 {
					i = len(files) - 1 - n
				}
				f := files[i]
				meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: id(i + 1), Importer: f.importer}).Marshal()
				if err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(root, f.name)
				if err := os.WriteFile(target, f.data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target+bake.MetaExt, meta, 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"pak", "-root", root, "-cache", cache, "-out", path, "-target", "desktop"}
			if err := run(args, io.Discard); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("desktop %d bytes sha256=%x", len(b), sha256.Sum256(b))
			if original == nil {
				original = b
			} else if !bytes.Equal(original, b) {
				t.Fatal("different bytes across roots or creation orders")
			}
			// A new unrelated asset must stay out of a map bundle even with
			// a warm cache. The map references a prefab, a generated glTF mesh
			// and a material whose texture is only referenced indirectly.
			unused := filepath.Join(root, "unused.material")
			writeSidecar(t, unused, "material")
			if err := os.WriteFile(unused, []byte(`{"schema_version":1,"roughness":0.25}`), 0600); err != nil {
				t.Fatal(err)
			}
			if runNum == 1 {
				cache = t.TempDir()
			}
			selected := []string{"pak", "-root", root, "-cache", cache, "-out", path, "-target", "desktop", "-entry", "level.scene", "-json"}
			var report bytes.Buffer
			if err := run(selected, &report); err != nil {
				t.Fatal(err)
			}
			var got pakReport
			want := []string{"cube.glb", "level.scene", "model.prefab", "paint.material", "paint.png"}
			if err := json.Unmarshal(report.Bytes(), &got); err != nil || !got.Published || !slices.Equal(got.Sources, want) {
				t.Fatal(report.String(), err)
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
				t.Fatal("selected map differed from the complete intended pack", err)
			}
			if err := os.Remove(filepath.Join(root, "level.scene.meta")); err != nil {
				t.Fatal(err)
			}
			if err := run(args, io.Discard); err == nil || !strings.Contains(err.Error(), "has no .meta") {
				t.Fatalf("untracked scene: %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "level.scene.meta")); !os.IsNotExist(err) {
				t.Fatal("preflight created sidecar")
			}
		}) {
			return
		}
	}
	// Feed the actual publication step a truncated staging file.
	tmp, err := os.CreateTemp(install, ".partial-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.Write(original[:len(original)-1]); err != nil {
		tmp.Close()
		t.Fatal(err)
	}
	if _, _, err := publishPak(tmp, path); !errors.Is(err, pak.ErrFormat) {
		t.Fatalf("truncated staging file: %v", err)
	} else {
		t.Log(err)
	}
	if err := os.Remove(tmp.Name()); err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, installed) {
		t.Fatal("previous install replaced", err)
	}

	t.Chdir(install)
	lim := assets.DefaultLimits()
	src, err := runtimeassets.OpenPakFile("game.pak", lim)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := src.Pak().Verify(); err != nil {
		t.Fatal(err)
	}
	decoded := map[assets.GUID]assets.Asset{}
	for _, guid := range src.Pak().GUIDs() {
		b, err := src.Open(t.Context(), guid)
		if err != nil {
			t.Fatal(err)
		}
		actual, a, err := assets.Decode(b, lim)
		if err != nil || actual != guid {
			t.Fatal(guid, actual, err)
		}
		decoded[guid] = a
	}
	types, err := sceneTypes()
	if err != nil {
		t.Fatal(err)
	}
	for _, guid := range []assets.GUID{id(4), id(5)} {
		scene, ok := decoded[guid].(*assets.Scene)
		if !ok {
			t.Fatal("missing scene or prefab", guid)
		}
		store := world.NewStore(types)
		if err := world.LoadScene(store, scene); err != nil {
			t.Fatal(err)
		}
		if store.Len() != 1 {
			t.Fatal("missing instantiated prefab", store.Len())
		}
		instance, ok := store.Get(store.At(0), gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		if !ok || instance.Mesh != mesh.UUID() || instance.Material != id(3).UUID() {
			t.Fatal("scene references changed", instance)
		}
	}
	if _, ok := decoded[mesh].(*assets.Mesh); !ok {
		t.Fatal("missing mesh")
	}
	mat, ok := decoded[id(3)].(*assets.Material)
	if !ok || !slices.ContainsFunc(mat.Textures[:], func(ref assets.TextureRef) bool { return ref.Texture == id(2) }) {
		t.Fatal("missing material texture reference")
	}
	if _, ok := decoded[id(2)].(*assets.Texture); !ok {
		t.Fatal("missing texture")
	}
	t.Logf("loaded both scenes and decoded %d entries with only game.pak installed", len(decoded))
}

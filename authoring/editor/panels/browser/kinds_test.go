package browser

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"math"
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func writeKindSource(t *testing.T, root *os.Root, name, imp string, id assets.GUID, data []byte) {
	t.Helper()
	m := bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: id, Importer: imp}
	side, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(name+bake.MetaExt, side, 0600); err != nil {
		t.Fatal(err)
	}
	if data != nil {
		if err := root.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReferenceKinds(t *testing.T) {
	root, texture := setup(t)
	model, err := Import(t.Context(), root, "cube.glb", glbtest.Cube())
	if err != nil {
		t.Fatal(err)
	}
	derived := func(kind assets.Kind, name string) uuid.UUID {
		return assets.DeriveGUID(model.ID, kind, name).UUID()
	}
	want := map[uuid.UUID]string{
		model.ID.UUID():                             "asset:model",
		derived(assets.KindMesh, "mesh/0"):          "asset:mesh",
		derived(assets.KindMaterial, "material/0"):  "asset:material",
		derived(assets.KindTexture, "image/0/srgb"): "asset:texture",
	}
	for _, tc := range []struct{ name, importer, kind string }{
		{"paint.material", "material", "asset:material"},
		{"color.PNG", "", "asset:texture"},
		{"lighting.wgsl", "wgsl", "asset:shader"},
		{"pump.wav", "wav", "asset:blob"},
		{"room.scene", "scene", "asset:scene"},
		{"rack.prefab", "world.scene", "asset:scene"},
		{"misc.bin", "raw", "asset:blob"},
	} {
		id := assets.NewGUID()
		writeKindSource(t, root, tc.name, tc.importer, id, []byte{})
		want[id.UUID()] = tc.kind
	}
	if err := root.WriteFile("untracked.png", texture, 0600); err != nil {
		t.Fatal(err)
	}
	writeKindSource(t, root, "gone.png", "texture", assets.NewGUID(), nil)
	writeKindSource(t, root, "future.custom", "custom", assets.NewGUID(), []byte{})
	for i := range 2 {
		got, err := ReferenceKinds(root)
		if err != nil || !maps.Equal(got, want) {
			t.Fatalf("pass %d: %v, %v, want %v", i, got, err, want)
		}
		if i == 0 {
			if _, err := Move(root, model, "moved.glb"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := root.Stat("untracked.png.meta"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("created metadata: %v", err)
	}
}

func TestReferenceKindsAmbiguous(t *testing.T) {
	for _, name := range []string{"a.png", "z.png", "copy.glb"} {
		t.Run(name, func(t *testing.T) {
			root, _ := setup(t)
			src := assets.NewGUID()
			writeKindSource(t, root, "cube.glb", "gltf", src, glbtest.Cube())
			id := assets.DeriveGUID(src, assets.KindTexture, "image/0/srgb")
			if name == "copy.glb" {
				id = src
			}
			writeKindSource(t, root, name, "", id, []byte{})
			var previous string
			for range 3 {
				got, err := ReferenceKinds(root)
				if got != nil || err == nil || !strings.Contains(err.Error(), "cube.glb") || !strings.Contains(err.Error(), name) || previous != "" && err.Error() != previous {
					t.Fatalf("ambiguous %s: %v %v, previous %q", name, got, err, previous)
				}
				previous = err.Error()
			}
		})
	}
}

func TestReferenceKindsPlaceholders(t *testing.T) {
	root, _ := setup(t)
	for _, tc := range []struct{ name, src string }{
		{"blank.glb", ""},
		{"pending.glb", "version https://git-lfs.github.com/spec/v1\n"},
		{"waiting.gltf", `{"asset":{"version":"2.0"},"buffers":[{"byteLength":4,"uri":"missing.bin"}]}`},
	} {
		writeKindSource(t, root, tc.name, "gltf", assets.NewGUID(), []byte(tc.src))
	}
	index, err := ReferenceKinds(root)
	if err != nil || len(index) != 3 {
		t.Fatal(index, err)
	}
	for _, kind := range index {
		if kind != "asset:model" {
			t.Fatalf("invented %s", kind)
		}
	}
}

func TestReferenceKindsRejectInvalid(t *testing.T) {
	for _, tc := range []struct{ name, imp, data string }{
		{"wrong.png", "material", ""},
		{"broken.glb", "gltf", "broken data"},
		{"outside.gltf", "gltf", `{"asset":{"version":"2.0"},"buffers":[{"byteLength":4,"uri":"../outside.bin"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := setup(t)
			writeKindSource(t, root, "a.png", "texture", assets.NewGUID(), []byte{})
			writeKindSource(t, root, tc.name, tc.imp, assets.NewGUID(), []byte(tc.data))
			if got, err := ReferenceKinds(root); got != nil || err == nil {
				t.Fatal(got, err)
			}
		})
	}
	root, _ := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := ReferenceKindsContext(ctx, root); got != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(got, err)
	}
}

func TestReferenceKindsFromList(t *testing.T) {
	root, data := setup(t)
	first, err := Import(t.Context(), root, "red.png", data)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Import(t.Context(), root, "blue.png", data)
	if err != nil {
		t.Fatal(err)
	}
	items, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	index, err := ReferenceKindsFromList(t.Context(), root, items)
	if err != nil || len(index) != 2 || index[first.ID.UUID()] != "asset:texture" || index[second.ID.UUID()] != "asset:texture" {
		t.Fatal(index, err)
	}
	for _, bad := range []Item{
		{Path: second.Path, ID: first.ID, Importer: first.Importer},
		{Path: first.Path, ID: second.ID, Importer: first.Importer},
		{Path: "RED.png", ID: second.ID, Importer: first.Importer},
		{Path: "../outside.png", ID: second.ID, Importer: first.Importer},
		{Path: "zero.png", Importer: first.Importer},
	} {
		if index, err := ReferenceKindsFromList(t.Context(), root, []Item{first, bad}); err == nil || index != nil {
			t.Fatal(bad, index, err)
		}
	}
}

func TestReferenceKindsReadLimits(t *testing.T) {
	root, _ := setup(t)
	writeKindSource(t, root, "cube.glb", "gltf", assets.NewGUID(), []byte{})
	if err := root.WriteFile("cube.glb.meta", make([]byte, (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if index, err := ReferenceKinds(root); index != nil || err == nil || !strings.Contains(err.Error(), "invalid asset file") {
		t.Fatal(index, err)
	}
}

// The importer skips point primitives. Keep mesh/1 indexed as authored
// and leave mesh/0 unresolved.
func TestReferenceKindsMeshOrdinals(t *testing.T) {
	root, _ := setup(t)
	const doc = `{
		"asset":{"version":"2.0"},
		"buffers":[{"byteLength":36}],
		"bufferViews":[{"buffer":0,"byteLength":36}],
		"accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
		"meshes":[{"primitives":[{"mode":0,"attributes":{"POSITION":0}}]},{"primitives":[{"attributes":{"POSITION":0}}]}],
		"nodes":[{"mesh":1}],"scenes":[{"nodes":[0]}]
	}`
	var triangle []byte
	for _, v := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		triangle = binary.LittleEndian.AppendUint32(triangle, math.Float32bits(v))
	}
	id := assets.NewGUID()
	writeKindSource(t, root, "triangle.glb", "gltf", id, glbtest.GLB([]byte(doc), triangle))
	got, err := ReferenceKinds(root)
	if err != nil {
		t.Fatal(err)
	}
	if got[id.UUID()] != "asset:model" || got[assets.DeriveGUID(id, assets.KindMaterial, "material/default").UUID()] != "asset:material" {
		t.Fatalf("model or implicit material missing: %v", got)
	}
	if got[assets.DeriveGUID(id, assets.KindMesh, "mesh/0").UUID()] != "" || got[assets.DeriveGUID(id, assets.KindMesh, "mesh/1").UUID()] != "asset:mesh" {
		t.Fatalf("expected only mesh/1: %v", got)
	}
}

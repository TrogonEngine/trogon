package merge

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func sidecar(t *testing.T, id assets.GUID, importer, settings string) []byte {
	t.Helper()
	m := bake.Meta{SchemaVersion: 1, GUID: id, Importer: importer}
	if settings != "" {
		m.Settings = []byte(settings)
	}
	b, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAddedMetaModel(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	put := func(name string, data []byte) {
		t.Helper()
		if err := root.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"assets", "assets/models"} {
		if err := root.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	a, b := assets.NewGUID(), assets.NewGUID()
	left, right := sidecar(t, a, "gltf", ""), sidecar(t, b, "gltf", "")
	def := assets.DeriveGUID(a, assets.KindMaterial, "material/default")
	notEmitted := assets.DeriveGUID(b, assets.KindMaterial, "material/0")
	// One triangle with an external position buffer and no material.
	// Only the importer's default material should participate in lookup.
	const name = "assets/models/block.gltf"
	var buf []byte
	for _, v := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(v))
	}
	withBuffer := func(path string) []byte {
		return fmt.Appendf(nil, `{
			"asset":{"version":"2.0"},
			"buffers":[{"byteLength":36,"uri":%q}],
			"bufferViews":[{"buffer":0,"byteLength":36}],
			"accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
			"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],
			"nodes":[{"mesh":0}],"scenes":[{"nodes":[0]}]
		}`, path)
	}
	block := withBuffer("block.bin")
	put(name, block)
	put("assets/models/block.bin", buf)
	check := func() {
		t.Helper()
		r, side, err := AddedMetaAt(t.Context(), root, name, left, right, func(id assets.GUID) bool { return id == def || id == notEmitted })
		if err != nil || side != Ours || len(r.Conflicts) != 1 {
			t.Fatal(side, err)
		}
	}
	check()
	if _, err := root.Stat(name + ".meta"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("sidecar created", err)
	}

	reject := func(file string, other []byte) {
		t.Helper()
		for _, pair := range [][2][]byte{{left, other}, {other, left}} {
			r, side, err := AddedMetaAt(t.Context(), root, file, pair[0], pair[1], func(id assets.GUID) bool { return id == a || id == def })
			if err == nil || side != "" || len(r.Conflicts) != 1 || !bytes.Equal(r.Data, pair[0]) {
				t.Fatalf("%s: a partial scan suggested %q, err %v", file, side, err)
			}
		}
	}
	reject(name, sidecar(t, b, "gltf", `{"scale":-1}`))
	reject(name, sidecar(t, b, "gltf", `{"unknown":true}`))
	reject(name, sidecar(t, b, "texture", ""))
	for _, path := range []string{
		"../other.glb", "/cube.glb", "a/../b.glb", "assets/.engine/cube.glb",
		"assets\\cube.glb", "C:/cube.glb", "assets/models/BLOCK.gltf", name + ".meta", "assets/models/missing.glb",
	} {
		reject(path, right)
	}
	put("outside.bin", buf)
	for _, ref := range []string{"missing.bin", "../../outside.bin", "../../../outside.bin", "https://example.org/model.bin"} {
		put(name, withBuffer(ref))
		reject(name, right)
	}
	put(name, block)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, side, err := AddedMetaAt(ctx, root, name, left, right, func(id assets.GUID) bool { return true })
	if !errors.Is(err, context.Canceled) || side != "" || len(r.Conflicts) != 1 {
		t.Fatal("cancelled", side, err)
	}
	r, side, err = AddedMetaAt(ctx, root, name, left, sidecar(t, a, "gltf", `{"scale":2}`), func(id assets.GUID) bool { t.Fatal("scanned settings change"); return true })
	if err != nil || side != "" || len(r.Conflicts) != 1 {
		t.Fatal("same GUID", side, err)
	}
	for _, bad := range [][]byte{
		nil, []byte("version https://git-lfs.github.com/spec/v1\n"), []byte("{"),
		append(bytes.Clone(block), []byte("{}")...),
		bytes.Replace(block, []byte(`"meshes":`), []byte(`"meshes":[], "meshes":`), 1),
	} {
		put(name, bad)
		reject(name, right)
	}
	cube := glbtest.Cube()
	overflow := bytes.Clone(cube)
	binary.LittleEndian.PutUint32(overflow[12:], ^uint32(0))
	for _, bad := range [][]byte{
		cube[:20], overflow, append(bytes.Clone(cube), 0),
		glbtest.GLB([]byte(`{"asset":{"version":"2.0"},"meshes":[],"meshes":[]}`), nil),
	} {
		put("assets/model.glb", bad)
		reject("assets/model.glb", right)
	}
	put("assets/model.glb", cube)
	ctx, cancel = context.WithCancel(t.Context())
	r, side, err = AddedMetaAt(ctx, root, "assets/model.glb", left, right, func(id assets.GUID) bool {
		cancel()
		return true
	})
	if !errors.Is(err, context.Canceled) || side != "" || len(r.Conflicts) != 1 {
		t.Fatal("cancelled after first candidate", side, err)
	}
	t.Run("links", func(t *testing.T) {
		put(name, block)
		for link, target := range map[string]string{"assets/models/symlink.gltf": "block.gltf", "assets/link": "models", "assets/models/link.bin": "block.bin"} {
			if err := root.Symlink(target, link); err != nil {
				t.Skip(err)
			}
		}
		reject("assets/models/symlink.gltf", right)
		reject("assets/link/block.gltf", right)
		put(name, withBuffer("link.bin"))
		reject(name, right)
	})
}

func TestAddedMetaModelSharedInput(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	a, b := assets.NewGUID(), assets.NewGUID()
	put := func(data []byte) {
		if err := root.WriteFile("model.glb", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(glbtest.Cube())
	first := true
	r, side, err := AddedMetaAt(t.Context(), root, "model.glb", sidecar(t, a, "gltf", ""), sidecar(t, b, "gltf", ""), func(id assets.GUID) bool {
		if first {
			first = false
			put([]byte("concurrent edit"))
		}
		return id == assets.DeriveGUID(b, assets.KindMesh, "mesh/0")
	})
	if err != nil || side != Theirs || len(r.Conflicts) != 1 {
		t.Fatal(side, err)
	}
}

func TestAddedMetaRevisions(t *testing.T) {
	const source = "assets/model.gltf"
	// Export the fixture's two chunks as separate files. The same buffer
	// URI carries unrelated data in the two revisions.
	revision := func(id assets.GUID, glb []byte) MetaRevision {
		t.Helper()
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { root.Close() })
		if err := root.Mkdir("assets", 0755); err != nil {
			t.Fatal(err)
		}
		end := 20 + int(binary.LittleEndian.Uint32(glb[12:]))
		model := bytes.Replace(glb[20:end], []byte(`"buffers":[{`), []byte(`"buffers":[{"uri":"model.bin",`), 1)
		if err := root.WriteFile(source, model, 0600); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile("assets/model.bin", glb[end+8:], 0600); err != nil {
			t.Fatal(err)
		}
		return MetaRevision{Root: root, Data: sidecar(t, id, "gltf", "")}
	}
	a, b := assets.NewGUID(), assets.NewGUID()
	grid, cube := revision(a, glbtest.Grid(2)), revision(b, glbtest.Cube())
	// Both possible texture GUIDs occur in the project, but only the
	// cube emits a texture. Neither revision alone can answer correctly.
	lookup := func(id assets.GUID) bool {
		return id == assets.DeriveGUID(a, assets.KindTexture, "image/0/srgb") || id == assets.DeriveGUID(b, assets.KindTexture, "image/0/srgb")
	}
	check := func(other MetaRevision, fail bool) {
		t.Helper()
		for i, pair := range [][2]MetaRevision{{grid, other}, {other, grid}} {
			r, side, err := AddedMetaRevisions(t.Context(), source, pair[0], pair[1], lookup)
			want := []Side{Theirs, Ours}[i]
			if fail {
				want = ""
			}
			if (err != nil) != fail || side != want || len(r.Conflicts) != 1 || !bytes.Equal(r.Data, pair[0].Data) || !bytes.Equal(r.Conflicts[0].Theirs, pair[1].Data) {
				t.Fatalf("reversed=%t: got %q, want %q, err %v", i == 1, side, want, err)
			}
		}
	}
	check(cube, false)
	check(MetaRevision{Data: cube.Data}, true)
	// Even identical source JSON does not imply identical dependencies.
	same := revision(b, glbtest.Grid(2))
	if err := same.Root.Remove("assets/model.bin"); err != nil {
		t.Fatal(err)
	}
	check(same, true)
	if err := cube.Root.Remove("assets/model.bin"); err != nil {
		t.Fatal(err)
	}
	check(cube, true) // never borrow the other revision's buffer
	if err := cube.Root.WriteFile("assets/model.bin", []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	check(cube, true)
	if err := cube.Root.Remove(source); err != nil {
		t.Fatal(err)
	}
	check(cube, true)
}

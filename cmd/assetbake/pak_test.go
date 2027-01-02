package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func writePakTree(t *testing.T, root string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 8))
	for y := range 8 {
		for x := range 16 {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 16), uint8(y * 32), 7, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"t.png":      buf.Bytes(),
		"m.material": []byte(`{"schema_version": 1, "roughness": 0.5}`),
		"cube.glb":   glbtest.Cube(),
	} {
		writeSidecar(t, filepath.Join(root, name), map[string]string{"t.png": "texture", "m.material": "material", "cube.glb": "gltf"}[name])
		if err := os.WriteFile(filepath.Join(root, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBakePak: "assetbake pak" writes a pak that opens and verifies; a
// second clean bake of a copy of the tree in another directory gives the
// same bytes, and a re-bake through a warm cache does too.
func TestBakePak(t *testing.T) {
	root := t.TempDir()
	writePakTree(t, root)
	cache := t.TempDir()
	first := filepath.Join(t.TempDir(), "game.pak")
	var out bytes.Buffer
	if err := run([]string{"pak", "-root", root, "-out", first, "-cache", cache}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "entries") {
		t.Fatalf("output %q", out.String())
	}
	a, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	r, err := pak.OpenBytes(a, pak.DefaultLimits())
	if err != nil || r.Verify() != nil || r.Len() < 3 {
		t.Fatalf("pak: %v, %d entries", err, r.Len())
	}

	// Copying the existing sidecars preserves the GUIDs.
	other := filepath.Join(t.TempDir(), "elsewhere", "assets")
	copyDir(t, root, other)
	second := filepath.Join(t.TempDir(), "game.pak")
	if err := run([]string{"pak", "-root", other, "-out", second}, io.Discard); err != nil {
		t.Fatal(err)
	}
	warm := filepath.Join(t.TempDir(), "game.pak")
	if err := run([]string{"pak", "-root", root, "-out", warm, "-cache", cache}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{second, warm} {
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s differs from the first pak (%v)", p, err)
		}
	}
	if err := run([]string{"pak", "-root", root}, io.Discard); err == nil {
		t.Fatal("no -out accepted")
	}
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
}

func TestPakExplicitEntries(t *testing.T) {
	root, dst := t.TempDir(), filepath.Join(t.TempDir(), "game.pak")
	writePakTree(t, root)
	args := []string{"pak", "-root", root, "-out", dst}
	for _, name := range []string{"", "../t.png", "t.png.meta", "T.png", "missing.scene"} {
		if err := run(append(args, "-entry", name), io.Discard); err == nil || !strings.Contains(err.Error(), "unknown asset entry") {
			t.Fatalf("%q: %v", name, err)
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatal("invalid selection published an archive")
		}
	}
	var first []byte
	for _, flags := range [][]string{
		{"-entry", "t.png", "-entry", "m.material"},
		{"-entry", "m.material", "-entry", "t.png", "-entry", "t.png"},
	} {
		if err := run(append(args, flags...), io.Discard); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		p, err := pak.OpenBytes(data, pak.DefaultLimits())
		if err != nil || p.Len() != 2 || p.Verify() != nil {
			t.Fatal("expected exactly the two requested assets", err)
		}
		if first != nil && !bytes.Equal(first, data) {
			t.Fatal("entry order or duplicates changed the pack")
		}
		first = data
	}
}

func TestPakPreflightDoesNotWrite(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dst := filepath.Join(out, "game.pak")
	cache := filepath.Join(out, "cache")
	if err := os.WriteFile(dst, []byte("old pack"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bare.wgsl"), []byte("fn f() {}"), 0600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"pak", "-root", root, "-cache", cache, "-out", dst}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "bare.wgsl: has no .meta") {
		t.Fatal(err)
	}
	for _, dir := range []string{root, out} {
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
			t.Fatal(dir, files, err)
		}
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "old pack" {
		t.Fatal(string(data), err)
	}
}

// writeSidecar simulates importing a source before making a release.
// Replacing its bytes later must preserve the existing GUID.
func writeSidecar(t *testing.T, source, importer string) {
	t.Helper()
	if _, err := os.Stat(source + bake.MetaExt); err == nil {
		return
	}
	meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.NewGUID(), Importer: importer}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source+bake.MetaExt, meta, 0600); err != nil {
		t.Fatal(err)
	}
}

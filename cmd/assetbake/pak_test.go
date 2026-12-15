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

	"github.com/trogonengine/assets/bake/glbtest"
	"github.com/trogonengine/assets/pak"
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

	// The .meta files the first bake wrote give the copy the same GUIDs.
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

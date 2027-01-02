package assets_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/content/assets/pak"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// bakePak bakes root with a fresh cache and returns its pak.
func bakePak(t *testing.T, root string) []byte {
	t.Helper()
	b, err := bake.Open(bake.Config{Root: root, CacheDir: t.TempDir(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	outs, err := b.Objects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]pak.Entry, len(outs))
	for i, o := range outs {
		entries[i] = pak.Entry{GUID: o.GUID, Data: o.Data}
	}
	var buf bytes.Buffer
	if err := pak.Write(&buf, entries); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeTree(t *testing.T, root string) {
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

// TestPakFromBake: the baked outputs written as a pak open through
// PakSource from bytes and from a file, two clean bakes of copies of one
// tree give the same pak hash (M6.11), and the pak serves the bytes the
// baker produced.
func TestPakFromBake(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src)
	first := bakePak(t, src) // writes the .meta files the copy keeps
	other := filepath.Join(t.TempDir(), "x", "assets")
	if err := os.CopyFS(other, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	second := bakePak(t, other)
	if !bytes.Equal(first, second) {
		t.Fatal("two clean bakes give different paks")
	}
	s, err := assets.OpenPakBytes(first, contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if s.Pak().Len() < 3 {
		t.Fatalf("%d entries", s.Pak().Len())
	}
	p := filepath.Join(t.TempDir(), "game.pak")
	if err := os.WriteFile(p, first, 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := assets.OpenPakFile(p, contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Close()
	if err := fs.Pak().Verify(); err != nil {
		t.Fatal(err)
	}
	for _, g := range s.Pak().GUIDs() {
		a, err := s.Open(t.Context(), g)
		b, err2 := fs.Open(t.Context(), g)
		if err != nil || err2 != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s: %v %v", g, err, err2)
		}
	}
}

// TestCorruptPakEntry: a damaged entry in a baked pak fails its own read
// with its GUID named; the other entries still load.
func TestCorruptPakEntry(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src)
	b := bakePak(t, src)
	p, err := pak.OpenBytes(b, pak.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	gs := p.GUIDs()
	victim := gs[len(gs)/2]
	data, _ := p.Read(victim)
	at := bytes.Index(b, data)
	if at < 0 || len(data) == 0 {
		t.Fatal("victim not found")
	}
	b[at+len(data)/2] ^= 0x55
	p, err = pak.OpenBytes(b, pak.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Read(victim); err == nil || !strings.Contains(err.Error(), victim.String()) {
		t.Errorf("damaged entry: %v", err)
	}
	for _, g := range gs {
		if g != victim {
			if _, err := p.Read(g); err != nil {
				t.Errorf("%s: %v", g, err)
			}
		}
	}
}

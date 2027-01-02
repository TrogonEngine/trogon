package bake_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestAVIFTexture(t *testing.T) {
	data, err := os.ReadFile("testdata/teal.avif")
	if err != nil {
		t.Fatal(err)
	}
	lim := assets.DefaultLimits()
	pix, w, h, err := bake.DecodeImage(data, lim)
	if err != nil {
		t.Fatal(err)
	}
	if w != 12 || h != 8 || len(pix) != 384 || pix[0] > 45 || pix[1] < 176 || pix[2] < 105 || pix[2] > 132 || pix[3] != 255 {
		t.Fatalf("unexpected AVIF pixels %dx%d %v", w, h, pix[:min(4, len(pix))])
	}
	in := bake.NewImportContext("teal.avif", testGUID, data, nil, lim, nil)
	if err := (bake.TextureImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
}

func TestAVIFBounds(t *testing.T) {
	data, err := os.ReadFile("testdata/teal.avif")
	if err != nil {
		t.Fatal(err)
	}
	lim := assets.DefaultLimits()
	decode := func(ctx context.Context, kind string, opts any, b []byte, n int) ([]byte, error) {
		t.Fatalf("unexpected decoder invocation for %d-byte file", len(b))
		return nil, nil
	}
	test := func(b []byte, expected error) {
		t.Helper()
		_, _, _, err := bake.DecodeAVIF(context.Background(), b, lim, decode)
		if !errors.Is(err, expected) {
			t.Fatalf("expected %v, got %v", expected, err)
		}
	}
	for i := range bytes.Index(data, []byte("mdat")) - 4 {
		test(data[:i], assets.ErrCorrupt)
	}
	for _, field := range []string{"ftyp", "pitm", "iprp", "ipma", "ispe", "meta", "ipco"} {
		test(bytes.Replace(data, []byte(field), []byte("oops"), 1), assets.ErrCorrupt)
	}
	overflow := bytes.Clone(data)
	binary.BigEndian.PutUint32(overflow[bytes.Index(data, []byte("ispe"))+8:], 0xffffffff)
	test(overflow, assets.ErrLimit)
	lim.MaxFileBytes = 380
	test(data, assets.ErrLimit)
	lim = assets.DefaultLimits()
	lim.MaxTextureSize = 4
	test(data, assets.ErrLimit)
}

func TestAVIFMaterial(t *testing.T) {
	data, err := os.ReadFile("testdata/teal.avif")
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"asset":{"version":"2.0"},"extensionsUsed":["EXT_texture_avif"],
	"images":[{"uri":"fallback.png"},{"uri":"teal.avif","mimeType":"image/avif"}],
	"textures":[{"source":0,"extensions":{"EXT_texture_avif":{"source":1}}}],
	"materials":[{"pbrMetallicRoughness":{"baseColorTexture":{"index":0}}}],"nodes":[{}]}`
	required := strings.Replace(doc, `"extensionsUsed"`, `"extensionsRequired"`, 1)
	files := map[string][]byte{"teal.avif": data}
	if _, err := importBytes(t, "tile.gltf", []byte(required), files); err != nil {
		t.Fatal(err)
	}
	png := encodePNG(t, make([]byte, 64), 4, 4)
	files["teal.avif"] = png
	if _, err := importBytes(t, "bad.gltf", []byte(required), files); !errors.Is(err, assets.ErrCorrupt) {
		t.Fatal("accepted a PNG as AVIF", err)
	}
	t.Setenv("PATH", t.TempDir())
	delete(files, "teal.avif")
	files["fallback.png"] = png
	in, err := importBytes(t, "optional.gltf", []byte(doc), files)
	if err != nil || len(in.Warnings()) != 1 || len(decoded(t, in)) != 3 {
		t.Fatal("failed to load core fallback", err)
	}
}

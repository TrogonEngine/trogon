package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

// Compare the CLI, a real .meta asset import, and the binary embedded
// in the game. This also catches stale files after changing the baker.
func TestSkyAsset(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	src := filepath.Join(root, "sky_day.hdr")
	data, err := os.ReadFile("testdata/sky_day.hdr")
	check(err)
	check(os.WriteFile(src, data, 0600))
	const meta = `{"schema_version":1,"guid":"299fa541-2c42-499d-b454-e6592c8af2ee","importer":"hdr","settings":{"face_size":16}}`
	check(os.WriteFile(src+".meta", []byte(meta), 0600))
	b, err := bake.Open(bake.Config{Root: root})
	check(err)
	defer b.Close()
	id, ok := b.GUIDOf("sky_day.hdr")
	if !ok {
		t.Fatal("HDR importer missing")
	}
	container, err := b.Open(t.Context(), id)
	check(err)
	guid, asset, err := assets.Decode(container, assets.DefaultLimits())
	check(err)
	blob, ok := asset.(*assets.Blob)
	if !ok || guid != id {
		t.Fatal("invalid sky container")
	}
	m, err := ibl.Decode(blob.Data)
	check(err)
	if m.Size != 16 || len(m.Specular) != 5 {
		t.Fatal("unexpected sky size")
	}
	dst := filepath.Join(t.TempDir(), "sky.ibl")
	check(run([]string{"sky", "-size", "16", "-out", dst, src}, io.Discard))
	baked, err := os.ReadFile(dst)
	check(err)
	if !bytes.Equal(blob.Data, baked) {
		t.Fatal("CLI and importer disagree")
	}
	check(run([]string{"sky", "-check", "-size", "16", "-out", dst, src}, io.Discard))
	large := filepath.Join(root, "large.ibl")
	check(run([]string{"sky", "-out", large, src}, io.Discard))
	check(run([]string{"sky", "-check", "-out", large, src}, io.Discard))
	// Malformed inputs and a failed check must leave the previous sky intact.
	for _, args := range [][]string{
		{"sky", "-size", "33", "-out", dst, src},
		{"sky", "-size", "4294967312", "-out", dst, src},
		{"sky", "-size", "8", "-check", "-out", dst, src},
		{"sky", "-out", src, src},
	} {
		if run(args, io.Discard) == nil {
			t.Fatal("accepted", args)
		}
	}
	check(os.WriteFile(src, data[:100], 0600))
	if run([]string{"sky", "-out", dst, src}, io.Discard) == nil {
		t.Fatal("truncated source")
	}
	now, err := os.ReadFile(dst)
	check(err)
	if !bytes.Equal(now, baked) {
		t.Fatal("overwrote previous bake")
	}
}

func TestHDRImportFailure(t *testing.T) {
	data, err := os.ReadFile("testdata/sky_day.hdr")
	if err != nil {
		t.Fatal(err)
	}
	for _, settings := range []string{`{"face_size":0}`, `{"foo":32}`, `{"face_size":16,"face_size":64}`} {
		in := bake.NewImportContext("a.hdr", assets.NewGUID(), data, []byte(settings), assets.DefaultLimits(), nil)
		if (bake.HDRImporter{}).Import(t.Context(), in) == nil || len(in.Outputs()) != 0 {
			t.Fatal(settings)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	in := bake.NewImportContext("a.hdr", assets.NewGUID(), data, nil, assets.DefaultLimits(), nil)
	if err := (bake.HDRImporter{}).Import(ctx, in); !errors.Is(err, context.Canceled) || len(in.Outputs()) != 0 {
		t.Fatal(err)
	}
}

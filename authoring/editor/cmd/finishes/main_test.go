package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

func TestExport(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "assets", "finishes")
	if err := export(dest, 32); err != nil {
		t.Fatal(err)
	}
	if err := export(dest, 32); err == nil {
		t.Fatal("accepted existing directory")
	}
	for _, f := range surfaces.Library {
		data, err := os.ReadFile(filepath.Join(dest, string(f)+".material.meta"))
		if err != nil {
			t.Fatal(err)
		}
		m, err := bake.ParseMeta(data)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := material.Open(dir, m.GUID)
		if err != nil {
			t.Fatal(f, err)
		}
		maps, err := doc.PreviewTextures()
		if err != nil || len(maps) != 3 {
			t.Fatal(f, err, len(maps))
		}
	}
}

func TestScanLibrary(t *testing.T) {
	src, root := t.TempDir(), t.TempDir()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 32, 32)), nil); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "assets", "stone")
	for i, key := range []string{"diff", "nor_gl", "rough", "disp"} {
		if err := os.WriteFile(filepath.Join(src, "stone_"+key+"_2k.jpg"), b.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if _, err := exportScans(src, dest); err == nil {
				t.Fatal("accepted incomplete material")
			}
			if _, err := os.Stat(dest); !os.IsNotExist(err) {
				t.Fatal("published partial library")
			}
		}
	}
	if n, err := exportScans(src, dest); err != nil || n != 1 {
		t.Fatal(err, n)
	}
	if _, err := exportScans(src, dest); err == nil {
		t.Fatal("overwrote GUIDs")
	}
	data, err := os.ReadFile(filepath.Join(dest, "stone.material.meta"))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := bake.ParseMeta(data)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := material.Open(root, meta.GUID)
	if err != nil {
		t.Fatal(err)
	}
	maps, err := doc.PreviewTextures()
	if err != nil || len(maps) != 3 {
		t.Fatal(err, len(maps))
	}
}

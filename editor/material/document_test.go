package material_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/editor/material"
)

func TestMaterialDocument(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	project := t.TempDir()
	dir := filepath.Join(project, "assets")
	check(os.Mkdir(dir, 0700))
	write := func(name string, data []byte) { check(os.WriteFile(filepath.Join(dir, name), data, 0600)) }
	meta := func(name, kind string) assets.GUID {
		m := bake.Meta{SchemaVersion: 1, GUID: assets.NewGUID(), Importer: kind}
		data, err := m.Marshal()
		check(err)
		write(name+".meta", data)
		return m.GUID
	}
	id := meta("room.material", "material")
	write("room.material", []byte(`{"schema_version":1,"base_color":[0.25,0.7,0.4,0.5]}`))
	imageFile := func(path string) {
		f, err := os.Create(path)
		check(err)
		check(png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2))))
		check(f.Close())
	}
	tex := meta("tile.png", "texture")
	imageFile(filepath.Join(dir, "tile.png"))
	outside := filepath.Join(t.TempDir(), "remote.png")
	imageFile(outside)
	check(os.Symlink(outside, filepath.Join(dir, "escape.png")))
	meta("escape.png", "texture")
	doc, err := material.Open(project, id)
	check(err)
	paths, err := doc.Textures()
	check(err)
	if len(paths) != 1 || paths[0] != "assets/tile.png" {
		t.Fatal(paths)
	}
	for _, name := range []string{"assets/escape.png", "assets/room.material", "../remote.png", outside} {
		if doc.SetTexture(assets.SlotBaseColor, name) == nil || doc.Dirty() {
			t.Fatal("accepted", name)
		}
	}
	check(doc.SetTexture(assets.SlotBaseColor, paths[0]))
	previews, err := doc.PreviewTextures()
	check(err)
	if len(previews) != 1 || previews[tex].Width != 2 {
		t.Fatal("missing preview map")
	}
	hdr := [3]float32{3.8124, .1234567, 2}
	check(doc.SetEmission(hdr))
	doc.Undo()
	if doc.Values().Emissive != ([3]float32{}) {
		t.Fatal("undo")
	}
	doc.Redo()
	check(doc.Save())
	reopened, err := material.Open(project, id)
	check(err)
	v := reopened.Values()
	if v.Emissive != hdr || v.Textures[assets.SlotBaseColor].Texture != tex || v.BaseColor[3] != .5 {
		t.Fatal(v)
	}
	doc.Undo()
	check(doc.SetEmission([3]float32{4, 5, 6}))
	if !doc.Dirty() {
		t.Fatal("new branch at old cursor reported clean")
	}
	write("room.material", []byte("external edit"))
	if doc.Save() == nil {
		t.Fatal("stale save")
	}
}
func TestDisplayRoundTrip(t *testing.T) {
	for v := range 256 {
		if material.SRGB(material.Linear(byte(v))) != byte(v) {
			t.Fatal(v)
		}
	}
	rgb, ok := material.ParseHex("#ff8000")
	if !ok || rgb[0] != 1 || rgb[1] > .22 || rgb[1] < .21 || rgb[2] != 0 {
		t.Fatal(rgb)
	}
}

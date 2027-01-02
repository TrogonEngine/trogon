package browser

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"
)

func TestPreviewCache(t *testing.T) {
	root := newProject(t)
	tex, err := ImportFile(t.Context(), root, "assets", filepath.Join("testdata", "import", "checker.png"))
	if err != nil {
		t.Fatal(err)
	}
	first, hit, err := Preview(t.Context(), root, tex, nil)
	if err != nil || hit {
		t.Fatal("first preview", hit, err)
	}
	// 16 × 8 fits as 48 × 24 in the middle, clear above and below.
	if first.RGBAAt(0, 0).A != 0 || first.RGBAAt(1, Size/2).A != 255 {
		t.Fatal(first.RGBAAt(0, 0), first.RGBAAt(1, Size/2))
	}
	key, err := ThumbKey(t.Context(), root, tex, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(path.Join(ThumbDir, key[:2], key+".png")); err != nil {
		t.Fatal("not cached", err)
	}
	cached, hit, err := Preview(t.Context(), root, tex, nil)
	if err != nil || !hit || cached.RGBAAt(1, Size/2) != first.RGBAAt(1, Size/2) {
		t.Fatal("second preview", hit, err)
	}
	// A duplicate draws the same: its key leaves out the GUID.
	cp, err := Duplicate(t.Context(), root, tex, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, hit, err := Preview(t.Context(), root, cp, nil); err != nil || !hit {
		t.Fatal("duplicate preview", hit, err)
	}
	// New pixels make a new key.
	red := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range red.Pix {
		red.Pix[i] = 255
		if i%4 == 1 || i%4 == 2 {
			red.Pix[i] = 0
		}
	}
	f, err := root.Create(tex.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, red), f.Close()); err != nil {
		t.Fatal(err)
	}
	if again, err := ThumbKey(t.Context(), root, tex, nil); err != nil || again == key {
		t.Fatal("same key after a change", err)
	}
	changed, hit, err := Preview(t.Context(), root, tex, nil)
	if err != nil || hit || changed.RGBAAt(Size/2, Size/2) != (color.RGBA{255, 0, 0, 255}) {
		t.Fatal("changed preview", hit, err, changed.RGBAAt(Size/2, Size/2))
	}

	// A material's key follows its texture, which the index links.
	mat, err := Import(t.Context(), root, "assets/coat.material", fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, cp.ID))
	if err != nil {
		t.Fatal(err)
	}
	index, err := Inspect(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, hit, err := Preview(t.Context(), root, mat, index); err != nil || hit {
		t.Fatal("material", hit, err)
	}
	before, _ := ThumbKey(t.Context(), root, mat, index)
	b, err := root.ReadFile(tex.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(cp.Path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if after, _ := ThumbKey(t.Context(), root, mat, index); after == before {
		t.Fatal("the material's key ignores its texture")
	}

	// Models, including an untracked one, and screens draw too.
	model, err := ImportFile(t.Context(), root, "assets", filepath.Join("testdata", "import", "tri.gltf"))
	if err != nil {
		t.Fatal(err)
	}
	if img, _, err := Preview(t.Context(), root, model, nil); err != nil || opaque(img) == 0 {
		t.Fatal("model preview", err)
	}
	if err := os.CopyFS(filepath.Join(root.Name(), "parts"), os.DirFS("../character/testdata/parts")); err != nil {
		t.Fatal(err)
	}
	if img, _, err := Preview(t.Context(), root, Item{Path: "parts/hair_a.gltf"}, nil); err != nil || opaque(img) == 0 {
		t.Fatal("untracked model preview", err)
	}
	if err := root.WriteFile("assets/hud.screen", []byte("Column {\n    padding: 100\n    Text { text: \"Score\"; size: 120 }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if img, _, err := Preview(t.Context(), root, Item{Path: "assets/hud.screen"}, nil); err != nil || opaque(img) == 0 {
		t.Fatal("screen preview", err)
	}
	if _, _, err := Preview(t.Context(), root, Item{Path: "assets/room.scene"}, nil); !errors.Is(err, ErrNoPreview) {
		t.Fatal(err)
	}
	// The cache stays out of the index.
	if list, err := List(root); err != nil || len(list) != 4 {
		t.Fatal(list, err)
	}
	if _, err := fs.Stat(root.FS(), ThumbDir); err != nil {
		t.Fatal(err)
	}
}

func opaque(img *image.RGBA) int {
	n := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			n++
		}
	}
	return n
}

// A new picture inside a form, or inside a form of that form, gives the screen
// a new preview.
func TestPreviewOfForms(t *testing.T) {
	root, _ := setup(t)
	linkOK(t, root.MkdirAll("ui/icons", 0o755))
	paint := func(c color.NRGBA) {
		t.Helper()
		var b bytes.Buffer
		linkOK(t, png.Encode(&b, image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{c})))
		linkOK(t, root.WriteFile("ui/icons/key.png", b.Bytes(), 0o644))
	}
	for name, text := range map[string]string{
		"ui/Badge.screen":  "Image { source: \"icons/key.png\"; width: 200; height: 200 }\n",
		"ui/hud.screen":    "Column { Badges {}; Badge {} }\n",
		"ui/Badges.screen": "Column { Badge {} }\n",
		"ui/menu.screen":   "Column { Badges {} }\n",
	} {
		linkOK(t, root.WriteFile(name, []byte(text), 0o644))
	}
	preview := func(name string) (*image.RGBA, bool) {
		t.Helper()
		index, err := Inspect(t.Context(), root)
		linkOK(t, err)
		img, hit, err := Preview(t.Context(), root, Item{Path: name}, index)
		linkOK(t, err)
		return img, hit
	}
	for _, name := range []string{"ui/hud.screen", "ui/menu.screen"} {
		paint(color.NRGBA{255, 0, 0, 255})
		red, _ := preview(name)
		if _, hit := preview(name); !hit {
			t.Error(name, "is drawn again without a change")
		}
		paint(color.NRGBA{0, 0, 255, 255})
		if blue, hit := preview(name); hit || bytes.Equal(red.Pix, blue.Pix) {
			t.Error(name, "keeps the old picture")
		}
	}
}

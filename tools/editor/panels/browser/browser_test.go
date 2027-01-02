package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func setup(t *testing.T) (*os.Root, []byte) {
	t.Helper()
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 232, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return r, buf.Bytes()
}

func TestImportKeepsGUID(t *testing.T) {
	root, b := setup(t)
	i, err := Import(t.Context(), root, "sample.png", b)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir("room", 0755); err != nil {
		t.Fatal(err)
	}
	first, err := root.ReadFile("sample.png.meta")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Sample.png", "room/Blue.png"} {
		before := i
		i, err = Move(root, i, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := root.Stat(before.Path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		side, err := root.ReadFile(name + bake.MetaExt)
		if err != nil || !bytes.Equal(side, first) {
			t.Fatal(err)
		}
		list, err := List(root)
		if err != nil || len(list) != 1 || list[0] != i || i.ID != before.ID {
			t.Fatal(list, err)
		}
	}
	img, err := Thumbnail(t.Context(), root, i)
	if err != nil || img.RGBAAt(0, 0).R != 232 {
		t.Fatal(err)
	}
	if err := root.WriteFile("occupied.png", []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Move(root, i, "occupied.png"); err == nil {
		t.Fatal("overwritten")
	}
	if data, err := root.ReadFile("occupied.png"); err != nil || string(data) != "keep me" {
		t.Fatal(err)
	}
	if _, err := root.Stat("occupied.png.meta"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := Move(root, i, "../escape.png"); err == nil {
		t.Fatal("escaped root")
	}
}

type panicImporter struct{ bake.TextureImporter }

func (panicImporter) Import(context.Context, *bake.ImportContext) error { panic("decoder") }

func TestCancelledImportLeavesNothing(t *testing.T) {
	root, b := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Import(ctx, root, "file.png", b); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Import(t.Context(), root, "file.png", []byte("invalid")); err == nil {
		t.Fatal("invalid png")
	}
	if _, err := decode(t.Context(), root, panicImporter{}, "file.png", &bake.Meta{}, b); err == nil {
		t.Fatal("panic lost")
	}
	if entries, err := fs.ReadDir(root.FS(), "."); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestMeshThumbnail(t *testing.T) {
	root, _ := setup(t)
	item, err := Import(t.Context(), root, "cube.glb", glbtest.Cube())
	if err != nil {
		t.Fatal(err)
	}
	im, err := Thumbnail(t.Context(), root, item)
	if err != nil {
		t.Fatal(err)
	}
	if im.RGBAAt(Size/2, Size/2).A == 0 {
		t.Fatal("center of cube is transparent")
	}
}

func TestRecoverMovedAsset(t *testing.T) {
	root, b := setup(t)
	item, err := Import(t.Context(), root, "one.png", b)
	if err != nil {
		t.Fatal(err)
	}
	h, err := History(nil).Refresh(t.Context(), root, []Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Mkdir("new", 0700); err != nil {
		t.Fatal(err)
	}
	if err = root.Rename(item.Path, "new/two.png"); err != nil {
		t.Fatal(err)
	}
	h, err = h.Refresh(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = root.WriteFile("same.png", b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = h.Recover(t.Context(), root); err == nil {
		t.Fatal("accepted ambiguous content")
	}
	if err = root.WriteFile("same.png", []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := h.Recover(t.Context(), root)
	if err != nil || got.ID != item.ID || got.Path != "new/two.png" {
		t.Fatal(got, err)
	}
	items, err := List(root)
	if err != nil || len(items) != 1 || items[0] != got {
		t.Fatal(items, err)
	}
	if _, err = root.Stat("one.png.meta"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("orphan remains", err)
	}
}

func TestRefuseReferencedSubmesh(t *testing.T) {
	root, _ := setup(t)
	item, err := Import(t.Context(), root, "cube.glb", glbtest.Cube())
	if err != nil {
		t.Fatal(err)
	}
	mesh := assets.DeriveGUID(item.ID, assets.KindMesh, "mesh/0")
	if err = root.WriteFile("room.scene", []byte(`{"mesh":"`+mesh.String()+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Archive(t.Context(), root, item, nil); err == nil || !strings.Contains(err.Error(), "room.scene") {
		t.Fatal(err)
	}
	if err = root.Remove("room.scene"); err != nil {
		t.Fatal(err)
	}
	if _, err = Archive(t.Context(), root, item, func(ids References) error {
		if !ids[mesh.UUID()] {
			t.Fatal("omitted baked mesh")
		}
		return fs.ErrPermission
	}); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if _, err = Archive(t.Context(), root, item, nil); err != nil {
		t.Fatal(err)
	}
}

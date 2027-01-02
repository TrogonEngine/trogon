package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestMaterialSphere(t *testing.T) {
	root, png := setup(t)
	tex, err := Import(t.Context(), root, "a.png", png)
	if err != nil {
		t.Fatal(err)
	}
	source := func(id assets.GUID) []byte {
		return fmt.Appendf(nil, `{"schema_version":1,"base_color":[0.5,1,1,1],"metallic":0,"alpha_mode":"mask","textures":{"base_color":{"texture":"%s"}}}`, id)
	}
	item, err := Import(t.Context(), root, "mat.material", source(tex.ID))
	if err != nil {
		t.Fatal(err)
	}
	before, err := Thumbnail(t.Context(), root, item)
	if err != nil {
		t.Fatal(err)
	}
	if c := before.RGBAAt(Size*13/48, Size*13/48); c.R < 150 || c.R > 190 || c.A != 255 {
		t.Fatalf("red quadrant: %v", c)
	}
	for _, p := range []image.Point{{1, 1}, {Size * 34 / 48, Size * 13 / 48}, {Size * 13 / 48, Size * 34 / 48}, {Size * 34 / 48, Size * 34 / 48}} {
		if before.RGBAAt(p.X, p.Y).A != 0 {
			t.Fatalf("expected transparent pixel at %v", p)
		}
	}
	moved, err := Move(root, tex, "b.png")
	if err != nil {
		t.Fatal(err)
	}
	after, err := Thumbnail(t.Context(), root, item)
	if err != nil || !bytes.Equal(before.Pix, after.Pix) {
		t.Fatal("move broke reference", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Thumbnail(ctx, root, item); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Import(t.Context(), root, tex.Path, png); err != nil {
		t.Fatal(err)
	}
	if _, err := ThumbnailFromList(t.Context(), root, item, []Item{item, tex}); err == nil || !strings.Contains(err.Error(), "changed asset") {
		t.Fatalf("stale index accepted replacement: %v", err)
	}
	if err := root.Remove(moved.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := Thumbnail(t.Context(), root, item); err == nil || !strings.Contains(err.Error(), "missing base_color") {
		t.Fatal(err)
	}
	if err := root.WriteFile(item.Path, source(item.ID), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Thumbnail(t.Context(), root, item); err == nil || !strings.Contains(err.Error(), "not a texture") {
		t.Fatal(err)
	}
}

func TestSphereLinearEmission(t *testing.T) {
	m := assets.DefaultMaterial()
	m.BaseColor = [4]float32{0, 0, 0, 0.5}
	m.Emissive = [3]float32{.25, 2, 4}
	m.AlphaMode = assets.AlphaBlend
	var maps sphereMaps
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{255, 128, 0, 0})
	maps[assets.SlotEmissive] = img
	got := maps.shade(&m, mgl32.Vec3{0, 0, 1}, 0, 0)
	want := color.NRGBA{material.SRGB(.25), material.SRGB(2 * material.Linear(128)), 0, 128}
	if got != want {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestSphereSurfaceMaps(t *testing.T) {
	m := assets.DefaultMaterial()
	m.BaseColor = [4]float32{.45, .45, .45, 1}
	n := mgl32.Vec3{0, 0, 1}
	var maps sphereMaps
	plain := maps.shade(&m, n, 0, 0)
	for slot, c := range map[assets.TextureSlot]color.NRGBA{
		assets.SlotMetallicRoughness: {0, 128, 0, 255},
		assets.SlotNormal:            {255, 128, 128, 255},
		assets.SlotOcclusion:         {0, 255, 255, 255},
	} {
		tex := image.NewNRGBA(image.Rect(0, 0, 1, 1))
		tex.SetNRGBA(0, 0, c)
		maps[slot] = tex
		if got := maps.shade(&m, n, 0, 0); got == plain {
			t.Errorf("%s has no effect", slot)
		}
		maps[slot] = nil
	}
}

package browser

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/ktx2"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A material with KTX2 textures has the thumbnail and the live preview that
// one with .png files has.
func TestKTX2Material(t *testing.T) {
	r, _ := setup(t)
	linkOK(t, r.MkdirAll("assets", 0o755))
	texture := func(name string, pixel []byte, s bake.TextureSettings) assets.GUID {
		tex, _, err := bake.BakeTexture(name, bytes.Repeat(pixel, 64), 8, 8, s, assets.DefaultLimits())
		linkOK(t, err)
		f, err := ktx2.FromTexture(tex)
		linkOK(t, err)
		data, err := f.Encode()
		linkOK(t, err)
		item, err := Import(t.Context(), r, name, data)
		linkOK(t, err)
		return item.ID
	}
	color := texture("assets/color.ktx2", []byte{200, 0, 0, 255}, bake.TextureSettings{Compression: "bc7"})
	normal := texture("assets/normal.ktx2", []byte{128, 128, 255, 255}, bake.TextureSettings{Compression: "bc5", NormalMap: true})
	linkOK(t, r.WriteFile("assets/normal.ktx2.meta", []byte(`{"schema_version":1,"guid":"`+normal.String()+`","importer":"ktx2","settings":{"normal_map":true}}`), 0o644))
	m, err := Import(t.Context(), r, "assets/a.material", []byte(`{"schema_version":1,"textures":{"base_color":{"texture":"`+color.String()+`"},"normal":{"texture":"`+normal.String()+`"}}}`))
	linkOK(t, err)
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	img, _, err := Preview(t.Context(), r, m, g)
	linkOK(t, err)
	if c := img.RGBAAt(Size/2, Size/2); c.R < 80 || c.R < c.G+40 {
		t.Error("the ball is not red and lit:", c)
	}
	d, err := material.Open(r.Name(), m.ID)
	linkOK(t, err)
	maps, err := d.PreviewTextures()
	linkOK(t, err)
	if p := maps[normal].Mips[0]; len(p) != 8*8*4 || p[2] < 250 {
		t.Error("the normal map is not flat:", p[:4])
	}
	if p := maps[color].Mips[0]; len(p) != 8*8*4 || p[0] < 190 || p[1] > 10 {
		t.Error("the color map is not red:", p[:4])
	}
	list, err := d.Textures()
	if want := []string{"assets/color.ktx2", "assets/normal.ktx2"}; err != nil || !slices.Equal(list, want) {
		t.Error(list, err)
	}
	linkOK(t, d.SetTexture(assets.SlotEmissive, "assets/color.ktx2"))
}

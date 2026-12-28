package virtualtexture

import (
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

func TestPBRReservedSlots(t *testing.T) {
	c := fixture(t)
	for _, desc := range []gfx.MaterialDesc{
		{Shader: "custom"},
		{Features: []string{"UNLIT"}},
		{Alpha: gfx.AlphaMask},
		{Alpha: gfx.AlphaBlend},
		{Textures: gfx.MaterialTextures{BaseColor: 1}},
		{Textures: gfx.MaterialTextures{MetallicRoughness: 1}},
	} {
		// Reject invalid descriptors before uploading either texture.
		if b, err := c.BindPBR(nil, desc); err == nil || b != nil {
			t.Fatalf("accepted %+v", desc)
		}
	}
}

type tightBudget struct{ gfx.Renderer }

func (tightBudget) StreamingHeadroom() uint64 { return 0 }
func TestAtlasHeadroom(t *testing.T) {
	if b, err := fixture(t).Bind(tightBudget{}); b != nil || err != ErrAtlasBudget {
		t.Fatal("expected atomic budget rejection", err)
	}
}

type materialProbe struct {
	gfx.Renderer
	desc gfx.MaterialDesc
}

func (*materialProbe) UploadTexture(*gfx.TextureData) (gfx.TextureID, error) { return 1, nil }

func (r *materialProbe) CreateMaterial(d *gfx.MaterialDesc) (gfx.MaterialID, error) {
	r.desc = *d
	return 1, nil
}

func TestPackedRoughnessKeepsFlatNormals(t *testing.T) {
	base := texture("colour", 8, gfx.FormatRGBA8UnormSRGB)
	detail := texture("detail", 8, gfx.FormatRGBA8Unorm)
	for _, normal := range []*gfx.TextureData{nil, &detail} {
		cache, err := FromMaterial(&base, normal, &detail, 4, 2, true)
		if err != nil {
			t.Fatal(err)
		}
		var r materialProbe
		if _, err := cache.BindPBR(&r, gfx.MaterialDesc{Params: gfx.MaterialParams{NormalScale: 2}}); err != nil {
			t.Fatal(err)
		}
		scale := r.desc.Params.NormalScale
		if normal != nil {
			if scale != 2 {
				t.Errorf("authored normal scale changed to %g", scale)
			}
		} else if scale == 0 || scale/255 > 1e-8 {
			t.Errorf("the packed neutral byte 128 tilts a flat surface at scale %g", scale)
		}
	}
}

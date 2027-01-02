package scenerender

import (
	"log/slog"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

type materialPageAssets struct {
	*roomAssets
	detail assets.Texture
}

func (r *materialPageAssets) Texture(h assets.Handle) (*assets.Texture, bool) {
	if h == 4 {
		return &r.detail, true
	}
	return &r.tex, true
}

func TestVirtualMaterialLayouts(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h, detail int
		uv           uint8
		paged        bool
	}{
		{"opaque", 1024, 1024, 0, 0, true}, {"mask", 1024, 1024, 0, 0, true}, {"blend", 1024, 1024, 0, 0, false}, {"graph", 1024, 1024, 0, 0, true},
		{"rectangle", 2048, 1024, 0, 0, true}, {"non-POT", 1536, 1536, 0, 0, true},
		{"normal", 1024, 1024, 1024, 0, true}, {"normal-uv1", 1024, 1024, 1024, 1, true}, {"normal-small", 1024, 1024, 512, 0, true}, {"mr-small-uv1", 1024, 1024, 512, 1, true},
		{"narrow", 1024, 256, 0, 0, false}, {"normal-large", 1024, 1024, 2048, 0, false}, {"graph-normal", 1024, 1024, 1024, 0, false},
		{"height", 1024, 1024, 0, 0, false}, {"iris", 1024, 1024, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dev := null.New(null.Config{})
			defer dev.Close()
			r, err := render.New(dev, render.Config{VirtualTextures: true, ShadowSize: 64, ProbeSize: 16})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			reg := &materialPageAssets{roomAssets: &roomAssets{t: t, held: map[assets.Handle]bool{}, meshes: meshes{rev: 1}, mat: assets.DefaultMaterial(), tex: assets.Texture{Name: "art", Format: assets.TexRGBA8SRGB, Width: uint32(tc.w), Height: uint32(tc.h), Mips: [][]byte{make([]byte, tc.w*tc.h*4)}}}}
			reg.mat.Textures[assets.SlotBaseColor] = assets.TextureRef{Texture: assets.GUID{15: 3}}
			switch tc.name {
			case "graph-normal":
				reg.mat.Surface = &gfx.SurfaceGraph{Detail: .3}
			case "height":
				reg.mat.Surface = &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "height"}}, Outputs: map[string]int{"red": 1}}
			case "iris":
				reg.mat.Optics.IrisDepth = .1
			case "graph":
				reg.mat.Surface = &gfx.SurfaceGraph{Detail: .3}
				reg.mat.AlphaMode = assets.AlphaMask
			case "mask":
				reg.mat.AlphaMode = assets.AlphaMask
			case "blend":
				reg.mat.AlphaMode = assets.AlphaBlend
			}
			slot, bit := assets.SlotNormal, gfx.TexNormal
			if tc.name == "mr-small-uv1" {
				slot, bit = assets.SlotMetallicRoughness, gfx.TexMetallicRoughness
			}
			if tc.detail > 0 {
				reg.detail = assets.Texture{Name: "n", Format: assets.TexRGBA8, Width: uint32(tc.detail), Height: uint32(tc.detail), Mips: [][]byte{make([]byte, tc.detail*tc.detail*4)}}
				reg.mat.Textures[slot] = assets.TextureRef{Texture: assets.GUID{15: 4}, TexCoord: tc.uv}
			}
			p := NewPlugin(Config{})
			p.reg, p.log, p.r = reg, slog.New(slog.DiscardHandler), r
			defer p.Shutdown(nil)
			p.refresh()
			guid := uuid.UUID{15: 2}
			id := p.materialFor(guid)
			mat := p.materials[guid]
			t.Logf("%s %dx%d pages=%t ordinaryBase=%t ordinaryNormal=%t", tc.name, tc.w, tc.h, mat.pages != nil, mat.tex.BaseColor != 0, mat.tex.Normal != 0)
			if tc.uv == 1 && (mat.pages == nil || !mat.pages.bothUV || mat.tex.UV1&bit == 0) {
				t.Fatal("missing separate UV request")
			}
			if tc.detail > 0 && tc.paged && (mat.tex.Normal != 0 || mat.tex.MetallicRoughness != 0) {
				t.Fatal("paged detail duplicated in ordinary textures")
			}
			if id == 0 || (mat.pages != nil) != tc.paged || (mat.tex.BaseColor != 0) == tc.paged {
				t.Fatal("unexpected base residency")
			}
			if !tc.paged {
				return
			}
			// A decal reads whole maps.
			mat.whole = true
			p.refresh()
			if mat.pages != nil || mat.tex.BaseColor == 0 {
				t.Fatal("a decal's material is still paged")
			}
		})
	}
}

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
		{Alpha: gfx.AlphaMask, Surface: &gfx.SurfaceGraph{Triplanar: true}},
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

func TestPageable(t *testing.T) {
	for _, tc := range []struct {
		desc gfx.MaterialDesc
		want bool
	}{
		{gfx.MaterialDesc{}, true},
		{gfx.MaterialDesc{Alpha: gfx.AlphaMask, Surface: &gfx.SurfaceGraph{Detail: .5, Nodes: []gfx.PixelNode{{Op: "roughness_map"}}, Outputs: map[string]int{"red": 1}}}, true},
		{gfx.MaterialDesc{Surface: &gfx.SurfaceGraph{UVScale: 2}}, false},
		{gfx.MaterialDesc{Surface: &gfx.SurfaceGraph{Displacement: 1}}, false},
		{gfx.MaterialDesc{Surface: &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "height"}}}}, false},
		{gfx.MaterialDesc{Alpha: gfx.AlphaMask, Surface: &gfx.SurfaceGraph{Outputs: map[string]int{"opacity": 1}}}, false},
		{gfx.MaterialDesc{Params: gfx.MaterialParams{Optics: gfx.MaterialOptics{IrisDepth: .1}}}, false},
	} {
		if got := Pageable(&tc.desc); got != tc.want {
			t.Errorf("%+v: %t", tc.desc, got)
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

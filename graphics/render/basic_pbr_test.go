package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestBasicPBRSelection(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	for _, tc := range []struct {
		name   string
		params gfx.MaterialParams
		basic  bool
	}{
		{"plain", gfx.MaterialParams{}, true},
		{"wet metal", gfx.MaterialParams{Metallic: 1, Wetness: .75}, true},
		{"glass", gfx.MaterialParams{GlassIOR: 1.5}, false},
		{"coat", gfx.MaterialParams{Clearcoat: .01}, false},
		{"anisotropic", gfx.MaterialParams{Anisotropy: -.4}, false},
		{"sheen", gfx.MaterialParams{Sheen: .5}, false},
		{"subsurface", gfx.MaterialParams{Subsurface: mgl32.Vec3{0, .01, 0}}, false},
		{"scatter", gfx.MaterialParams{Scatter: mgl32.Vec3{.2, 0, 0}}, false},
		{"film", gfx.MaterialParams{Optics: gfx.MaterialOptics{Film: .3, FilmThickness: 300}}, false},
		{"iris", gfx.MaterialParams{Optics: gfx.MaterialOptics{IrisDepth: .2}}, false},
		{"strand", gfx.MaterialParams{Optics: gfx.MaterialOptics{Strand: true}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desc := gfx.MaterialDesc{Params: tc.params, Alpha: gfx.AlphaMask}
			if tc.params.GlassIOR > 0 {
				desc.Alpha = gfx.AlphaBlend
			}
			id, err := r.CreateMaterial(&desc)
			if err != nil {
				t.Fatal(err)
			}
			m := r.mustMaterial(id)
			for _, k := range []gfx.PipelineKey{m.lit, m.capture, r.skinKey(m.lit)} {
				if basic := k.Features&litBasic != 0; basic != tc.basic {
					t.Errorf("%s basic = %v, want %v", k.Shader, basic, tc.basic)
				}
				if masked := k.Features&LitAlphaMask != 0; masked != (desc.Alpha == gfx.AlphaMask) {
					t.Errorf("%s lost alpha mode %v", k.Shader, desc.Alpha)
				}
			}
		})
	}
}

// Compare the same material with the general program. Include both the
// environment and a nearby point light, with wetness and tinted specular.
func TestBasicPBRPixels(t *testing.T) {
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	p := gfx.MaterialParams{
		BaseColor: mgl32.Vec4{.4, .15, .6, 1}, Roughness: .48, Metallic: .2, Wetness: .15,
		Optics: gfx.MaterialOptics{UseDielectricF0: true, DielectricF0: mgl32.Vec3{.03, .04, .05}},
	}
	id := s.surface(p)
	white := mgl32.Vec3{1, 1, 1}
	s.p.Environment.Sky = weather.Sky{Zenith: white, Horizon: white, Ground: white}
	s.p.Sun.Direction = mgl32.Vec3{0, 0, -1}
	s.p.Sun.Color = white.Mul(.4)
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{1, 1, -1}, Color: white, Intensity: 2, Range: 6}}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: id, Transform: mgl32.Translate3D(0, 0, -3), Color: white.Vec4(1)}}
	fast := s.draw()
	if fast.NRGBAAt(32, 32).G == 0 {
		t.Fatal("unlit comparison")
	}
	// Switch IDs as well as pipelines so a cached batch cannot reuse the first draw.
	reference := s.surface(p)
	s.p.Instances[0].Material = reference
	m := s.r.mustMaterial(reference)
	if m.lit.Features&litBasic == 0 {
		t.Fatal("ordinary material used general path")
	}
	m.lit.Features &^= litBasic
	if err := s.r.Pipelines().Prewarm(m.lit); err != nil {
		t.Fatal(err)
	}
	general := s.draw()
	for i, x := range fast.Pix {
		if delta := int(x) - int(general.Pix[i]); delta < -1 || delta > 1 {
			t.Fatalf("channel %d: %d vs %d", i, x, general.Pix[i])
		}
	}
}

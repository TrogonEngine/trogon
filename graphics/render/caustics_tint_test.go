package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Photons reflect off a mirror as the camera paths do, whatever gives it
// its colour. The paths of a scene reference hold the same light.
func TestReferenceCausticMirrorTint(t *testing.T) {
	s := referenceCausticStage(t)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.8660254, -.5, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	texel := make([]byte, 4*4*4)
	for i := range 16 {
		copy(texel[i*4:], []byte{255, 128, 0, 255})
	}
	map8, err := s.r.UploadTexture(&gfx.TextureData{Label: "copper", Width: 4, Height: 4, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{texel}})
	if err != nil {
		t.Fatal(err)
	}
	s.put(shapes.CubeMesh(), polished(.9, .2), mgl32.Vec3{1.52, .5, 0}, mgl32.Vec3{.02, .5, .8})
	textured := gfx.MaterialDesc{Params: polished(.9, .2)}
	textured.Textures.BaseColor = map8
	partly := gfx.MaterialDesc{Params: polished(.9, .2)}
	partly.Params.Metallic = .6
	film := gfx.MaterialDesc{Params: polished(.3, .2)}
	film.Params.Optics = gfx.MaterialOptics{Film: 1, FilmIOR: 1.5, FilmThickness: 420}
	for _, c := range []struct {
		name string
		desc gfx.MaterialDesc
	}{{"texture", textured}, {"partly metal", partly}, {"film", film}} {
		id, err := s.r.CreateMaterial(&c.desc)
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances[1].Material = id
		set := ReferenceSettings{Samples: 512, Bounces: 2, Centred: true, Seed: 83, Scene: true}
		_, paths := objectLight(captureCaustics(t, s, set), 1)
		set.Caustics = ReferenceCaustics{Photons: 1 << 17, Radius: .08}
		_, mapped := objectLight(captureCaustics(t, s, set), 1)
		t.Log(c.name, "paths", paths, "photons", mapped)
		for k := range 3 {
			if math.Abs(float64(mapped[k]-paths[k])) > .06*float64(paths[0]) {
				t.Errorf("%s: photons bring %v, the paths %v", c.name, mapped, paths)
				break
			}
		}
	}
}

// The coating of a glass caster colours the light it lets through, with
// photons and without.
func TestReferenceCausticFilm(t *testing.T) {
	s := referenceCausticStage(t)
	m := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true, Film: 1, FilmIOR: 2.4, FilmThickness: 300}}
	s.put(shapes.CubeMesh(), m, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	for _, spectral := range []bool{false, true} {
		c := ReferenceSettings{Samples: 16, Bounces: 1, Centred: true, Seed: 83, Spectral: spectral}
		off, _ := objectLight(captureCaustics(t, s, c), 1)
		c.Caustics = ReferenceCaustics{Photons: 1 << 17, Radius: .08}
		on, photons := objectLight(captureCaustics(t, s, c), 1)
		straight := off.Sub(on)
		t.Log("spectral", spectral, "straight light", straight, "photons", photons)
		for k := range 3 {
			if math.Abs(float64(photons[k]/straight[k]-1)) > .06 {
				t.Errorf("spectral %v: photons bring %v, straight light was %v", spectral, photons, straight)
				break
			}
		}
	}
}

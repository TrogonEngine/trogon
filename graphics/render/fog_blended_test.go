package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

// Each program made from lit.wgsl shows the fog in front of a pane, and
// nothing beside it.
func TestFogOverBlendedMaterials(t *testing.T) {
	s := fogStage(t)
	white := gfx.TextureData{Width: 32, Height: 32, Format: gfx.FormatRGBA8UnormSRGB}
	for l := range gfx.MipCount(32, 32) {
		level := make([]byte, gfx.LevelBytes(white.Format, 32, 32, l))
		for i := range level {
			level[i] = 255
		}
		white.Mips = append(white.Mips, level)
	}
	data, err := neuraltexture.Compress(&white)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.r.UploadTexture(&white)
	if err != nil {
		t.Fatal(err)
	}
	neural, err := s.r.UploadNeuralBaseColor("white", data)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.r.RegisterVertexMaterial("still", "fn deform(v:VSIn,prior:bool)->VSIn { return v; }", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.r.RegisterShader(s.r.MaterialProgram("own", "#include \"lit.wgsl\"", "UNLIT")); err != nil {
		t.Fatal(err)
	}
	s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(solid()), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: placed(mgl32.Vec3{-6, -2, -9}, mgl32.Vec3{12, 4, .1})})
	for name, d := range map[string]gfx.MaterialDesc{
		"ordinary": {}, "neural": {Textures: gfx.MaterialTextures{BaseColor: neural}}, "graph": {Surface: &gfx.SurfaceGraph{UVScale: 2}},
		"vertex": {Shader: "still"}, "own": {Shader: "own"},
	} {
		if d.Textures.BaseColor == 0 {
			d.Textures.BaseColor = plain
		}
		d.Alpha, d.Features = gfx.AlphaBlend, []string{"UNLIT"}
		d.Params = gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .99}, Roughness: 1}
		if s.p.Instances[1].Material, err = s.r.CreateMaterial(&d); err != nil {
			t.Fatal(name, err)
		}
		s.p.FogVolumes = nil
		s.draw()
		clear := s.hdr()[32*64+32][0]
		s.fog(weather.FogBox, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{2, 4, 4}, .3)
		s.draw()
		hdr := s.hdr()
		near(t, name+" behind the fog", hdr[32*64+32][0]/clear, float32(math.Exp(-1.2)), .03)
		near(t, name+" beside the fog", hdr[32*64+6][0]/clear, 1, .03)
	}
}

package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

// neuralPicture encodes a picture whose texel at (x, y), in the unit square,
// is grey.
func neuralPicture(t *testing.T, side uint32, grey func(x, y float32) byte) []byte {
	t.Helper()
	tex := gfx.TextureData{Width: side, Height: side, Format: gfx.FormatRGBA8UnormSRGB}
	for l := range gfx.MipCount(side, side) {
		w, h := gfx.MipSize(side, side, l)
		level := make([]byte, 0, w*h*4)
		for i := range w * h {
			v := grey((float32(i%w)+.5)/float32(w), (float32(i/w)+.5)/float32(h))
			level = append(level, v, v, v, 255)
		}
		tex.Mips = append(tex.Mips, level)
	}
	data, err := neuraltexture.Compress(&tex)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// neuralDecalStage looks down at a floor that a decal of two metres lies on.
func neuralDecalStage(t *testing.T) (*stage, gfx.Decal) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.28, -1, .1}, Color: mgl32.Vec3{2, 2, 2}}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{.5, .5, .5, 1}, Roughness: .9}),
		Color: white, Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(4, 1, 4))}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 10, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.3, 1, .1)
	return s, gfx.Decal{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(2, 2, .5)), Color: white}
}

// The words of a small resident map fill a texture of one row. The border of
// the picture must not depend on that.
func TestNeuralDecalBorder(t *testing.T) {
	s, decal := neuralDecalStage(t)
	data := neuralPicture(t, 32, func(_, y float32) byte {
		if y < .125 {
			return 20
		}
		return 230
	})
	plain, err := s.r.UploadNeuralTexture("decoded", data)
	if err != nil {
		t.Fatal(err)
	}
	resident, err := s.r.UploadNeuralBaseColor("resident", data)
	if err != nil {
		t.Fatal(err)
	}
	var rows [2][128]int
	for i, id := range []gfx.TextureID{plain, resident} {
		if decal.Material, err = s.r.CreateMaterial(&gfx.MaterialDesc{Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}, Textures: gfx.MaterialTextures{BaseColor: id}}); err != nil {
			t.Fatal(err)
		}
		s.p.Decals = []gfx.Decal{decal}
		img := s.draw()
		for y := range rows[i] {
			rows[i][y] = int(img.NRGBAAt(64, y).R)
		}
	}
	for y, want := range rows[0] {
		if got := rows[1][y]; got < want-40 || got > want+40 {
			t.Fatalf("row %d is %d, with the decoded texture %d", y, got, want)
		}
	}
}

// A sheet of decals keeps the picture of a texture that the GPU decoded.
func TestNeuralDecalSheet(t *testing.T) {
	s, decal := neuralDecalStage(t)
	stripes := neuralPicture(t, 128, func(x, _ float32) byte { return 20 + 210*byte(int(x*8)%2) })
	id, err := s.r.UploadNeuralTextureGPU("stripes", stripes)
	if err != nil {
		t.Fatal(err)
	}
	if decal.Material, err = s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .9}, Textures: gfx.MaterialTextures{BaseColor: id}}); err != nil {
		t.Fatal(err)
	}
	away := decal
	away.Material = s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, 1}, Roughness: .9})
	away.Transform = mgl32.Translate3D(50, 0, 0).Mul4(away.Transform)
	if err := s.r.SetSurfaceDecals(func(gfx.Decal) bool { return true }); err != nil {
		t.Fatal(err)
	}
	s.p.Decals = []gfx.Decal{decal, away}
	img := s.draw()
	lo, hi := byte(255), byte(0)
	for x := 40; x < 88; x++ {
		v := img.NRGBAAt(x, 64).G
		lo, hi = min(lo, v), max(hi, v)
	}
	if hi < lo+100 {
		t.Fatalf("the stripes span %d to %d", lo, hi)
	}
}

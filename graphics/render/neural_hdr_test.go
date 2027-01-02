package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

func neonSign() *gfx.TextureData {
	const side = 128
	raw := make([]byte, side*side*8)
	for k := range side * side {
		x, y := k%side, k/side
		var color mgl32.Vec3
		if x >= 24 && x < 36 && y >= 24 && y < 104 || x >= 36 && x < 96 && (y >= 24 && y < 36 || y >= 56 && y < 68 || y >= 92 && y < 104) {
			color = mgl32.Vec3{32, 6, .375}
		}
		if x >= 100 && x < 108 && y >= 24 && y < 104 {
			color = mgl32.Vec3{.5, 2, 16}
		}
		for c, v := range color.Vec4(1) {
			ibl.PutF16(raw[k*8+c*2:], v)
		}
	}
	return &gfx.TextureData{Width: side, Height: side, Format: gfx.FormatRGBA16Float, Mips: [][]byte{raw}}
}

func TestNeuralEmissive(t *testing.T) {
	src := neonSign()
	data, e := neuraltexture.CompressEmissive(src)
	if e != nil {
		t.Fatal(e)
	}
	tex, e := neuraltexture.Decode(data)
	if e != nil || tex.Format != src.Format || len(data)*4 >= len(src.Mips[0]) {
		t.Fatal(len(data), e)
	}
	for i := 0; i < len(tex.Mips[0]); i += 2 {
		got, want := halfValue(tex.Mips[0][i:]), halfValue(src.Mips[0][i:])
		if float32(math.Abs(float64(got-want))) > max(.01, .04*want) {
			t.Fatal(i, got, want)
		}
	}
	for _, v := range []float32{-1, float32(math.Inf(1)), float32(math.NaN())} {
		ibl.PutF16(src.Mips[0], v)
		if _, e = neuraltexture.CompressEmissive(src); e == nil {
			t.Fatal("invalid emission", v)
		}
	}
}

func TestNeuralBloom(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(1, 1, .1, 100)
	mesh := neuralSquare(s)
	src := neonSign()
	data, e := neuraltexture.CompressEmissive(src)
	if e != nil {
		t.Fatal(e)
	}
	plain, e := r.UploadTexture(src)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.UploadNeuralBaseColor("invalid", data); e == nil {
		t.Fatal("HDR in colour slot")
	}
	maps, e := r.UploadNeuralMaterial("bright", NeuralMaterial{Emissive: data})
	if e != nil {
		t.Fatal(e)
	}
	expanded, e := r.UploadNeuralTextureGPU("gpu", data)
	if e != nil {
		t.Fatal(e)
	}
	var reference float64
	for i, tex := range []gfx.TextureID{plain, maps.Emissive, expanded} {
		d := defaultMaterialDesc()
		d.Textures.Emissive = tex
		d.Params.BaseColor = mgl32.Vec4{0, 0, 0, 1}
		d.Params.Emissive = mgl32.Vec3{1, 1, 1}
		mat, e := r.CreateMaterial(&d)
		if e != nil {
			t.Fatal(e)
		}
		if e = r.PrewarmMaterials(); e != nil {
			t.Fatal(e)
		}
		p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -2)}}
		p.Environment.NoBloom = true
		p.Frame++
		off := s.draw()
		p.Environment.NoBloom = false
		p.Environment.Bloom = .12
		p.Frame++
		on := s.draw()
		raw := make([]byte, 128*128*8)
		if e = r.dev.ReadTextureRegion(r.views[0].hdr, 128, 128, raw); e != nil {
			t.Fatal(e)
		}
		var energy float64
		var peak float32
		for k := range 128 * 128 {
			peak = max(peak, halfValue(raw[k*8:]))
			if halfValue(src.Mips[0][k*8:]) != 0 {
				continue
			}
			for c := range 3 {
				energy += float64(on.Pix[k*4+c]) - float64(off.Pix[k*4+c])
			}
		}
		if i == 0 {
			reference = energy
		}
		at := raw[(64*128+30)*8:]
		color := mgl32.Vec3{halfValue(at), halfValue(at[2:]), halfValue(at[4:])}
		t.Logf("variant %d peak %.3f, sign %v, halo sum %.0f", i, peak, color, energy)
		if peak < 31 || peak > 33 || color.Sub(mgl32.Vec3{32, 6, .375}).Len() > .25 || energy < 1000 || math.Abs(energy/reference-1) > .04 {
			t.Fatal("incorrect emission or bloom")
		}
		if i == 1 {
			f, e := r.TraceReference(t.Context(), p, ReferenceSettings{Scene: true, Centred: true, Samples: 1, Bounces: 1})
			if e != nil {
				t.Fatal(e)
			}
			ray := f.Pixels[64*128+30].Emission
			t.Log("ray emission", ray)
			if ray.Sub(color).Len() > .1 {
				t.Fatal("HDR ray colour")
			}
		}
	}
}

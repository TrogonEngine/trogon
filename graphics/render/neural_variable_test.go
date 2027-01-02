package render

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

func variableLettering(t *testing.T) []byte {
	t.Helper()
	src := neuralLetters(true)
	fixed, err := neuraltexture.Compress(src)
	if err != nil {
		t.Fatal(err)
	}
	data, err := neuraltexture.CompressVariable(src, len(fixed))
	if err != nil {
		t.Fatal(err)
	}
	var rms [2]float64
	for i, payload := range [][]byte{fixed, data} {
		tex, e := neuraltexture.Decode(payload)
		if e != nil {
			t.Fatal(e)
		}
		var count int
		pix := src.Mips[0]
		for k := range 128 * 128 {
			a := 4 * k
			if k%128 == 0 || k < 128 || pix[a] == pix[a-4] && pix[a] == pix[a-512] {
				continue
			}
			diff := float64(tex.Mips[0][a]) - float64(pix[a])
			rms[i] += diff * diff
			count++
		}
		rms[i] = math.Sqrt(rms[i] / float64(count))
	}
	t.Logf("letter edge RMS %.4f at %d bytes to %.4f at %d bytes", rms[0], len(fixed), rms[1], len(data))
	if len(data) > len(fixed) || !(rms[1] < rms[0]) {
		t.Fatal("lost edge quality or exceeded budget")
	}
	return data
}

func TestNeuralVariableBudget(t *testing.T) {
	data := variableLettering(t)
	if _, e := neuraltexture.CompressVariable(neuralLetters(true), 512); e == nil {
		t.Fatal("ignored budget")
	}
	for _, at := range []int{532, 535, len(data) - 1} {
		bad := bytes.Clone(data)
		if at == len(data)-1 {
			bad = bad[:at]
		} else {
			bad[at] ^= 255
		}
		if _, e := neuraltexture.Open(bad); e == nil {
			t.Fatal("accepted malformed directory", at)
		}
	}
	d, err := neuraltexture.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	for l := range d.Levels() {
		head, body, e := d.PackedTail(l)
		if e != nil {
			t.Fatal(e)
		}
		sub, e := neuraltexture.Open(append(head, body...))
		if e != nil {
			t.Fatal(e)
		}
		for j := range sub.Levels() {
			got, e := sub.DecodeLevel(j)
			want, err := d.DecodeLevel(l + j)
			if e != nil || err != nil || !bytes.Equal(got, want) {
				t.Fatal(l, j, e, err)
			}
		}
	}
}

func TestNeuralVariablePixels(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(1, 1, .1, 100)
	mesh := neuralSquare(s)
	for i := range 2 {
		data := variableLettering(t)
		if i > 0 {
			_, src := neuralSource(t, gfx.FormatRGBA8Unorm)
			src.Format = gfx.FormatRGBA8Unorm
			var e error
			data, e = neuraltexture.CompressVariable(src, 8000)
			if e != nil {
				t.Fatal(e)
			}
		}
		decoded, e := neuraltexture.Decode(data)
		if e != nil {
			t.Fatal(e)
		}
		standard, e := r.UploadNeuralTextureGPU("variable", data)
		if e != nil {
			t.Fatal(e)
		}
		reader := r.dev.(interface {
			ReadTextureMip(gfx.TextureID, uint32, []byte) error
		})
		for l, m := range decoded.Mips {
			got := make([]byte, len(m))
			if e = reader.ReadTextureMip(standard, uint32(l), got); e != nil || !bytes.Equal(got, m) {
				t.Fatal(l, e, "GPU decode mismatch")
			}
		}
		id, e := r.UploadNeuralBaseColor("resident", data)
		if e != nil {
			t.Fatal(e)
		}
		draw := func(tex gfx.TextureID) []byte {
			d := defaultMaterialDesc()
			d.Features = []string{"UNLIT"}
			d.Textures.BaseColor = tex
			mat, err := r.CreateMaterial(&d)
			if err != nil {
				t.Fatal(err)
			}
			if err = r.PrewarmMaterials(); err != nil {
				t.Fatal(err)
			}
			p.Frame++
			p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -2)}}
			return s.draw().Pix
		}
		ref := draw(standard)
		got := draw(id)
		if d := neuralRMS(got, ref); d > 1 {
			t.Fatal("raster mismatch", d)
		}
		if i == 0 {
			rays, err := r.TraceReference(t.Context(), p, ReferenceSettings{Centred: true, Scene: true, Samples: 1, Bounces: 1})
			if err != nil {
				t.Fatal(err)
			}
			var diff float32
			for k, px := range rays.Pixels {
				diff = max(diff, float32(math.Abs(float64(px.Albedo[0]-float32(decoded.Mips[0][k*4])/255))))
			}
			t.Logf("peak ray delta %.7f", diff)
			if diff > 1e-3 {
				t.Fatal("incorrect ray address")
			}
		}
	}
}

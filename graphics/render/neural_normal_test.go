package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

// The tool marks follow two sinusoidal grooves across a polished plate.
func engraving(t *testing.T) *gfx.TextureData {
	const side = 128
	data := make([]byte, 4*side*side)
	for i := range side * side {
		x, y := float64(i%side), float64(i/side)
		a := .51*x + .37*math.Sin(y*.31) + .04*y
		b := .22*y + .45*math.Sin(x*.2)
		n := mgl32.Vec3{float32(.47*math.Cos(a) + .1*math.Cos(b)*math.Cos(x*.2)), float32(.09*math.Cos(a)*math.Cos(y*.31) + .26*math.Cos(b)), 1}.Normalize()
		for c, v := range n {
			data[4*i+c] = byte(128 + 127.5*v)
		}
		data[i*4+3] = 255
	}
	src, err := surfaces.SquareTexture("engraved", side, data, false)
	if err != nil {
		t.Fatal(err)
	}
	return &src
}

func TestNeuralNormalLoss(t *testing.T) {
	src := engraving(t)
	fixed, e := neuraltexture.Compress(src)
	if e != nil {
		t.Fatal(e)
	}
	tuned, e := neuraltexture.CompressNormals(src)
	if e != nil || len(fixed) != len(tuned) {
		t.Fatal(len(fixed), len(tuned), e)
	}
	v := func(b []byte) mgl32.Vec3 {
		return mgl32.Vec3{float32(b[0]) - 127.5, float32(b[1]) - 127.5, float32(b[2]) - 127.5}.Normalize()
	}
	var angle, lobe [2]float64
	for k, data := range [][]byte{fixed, tuned} {
		tex, err := neuraltexture.Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(tex.Mips[0]); i += 4 {
			a, b := v(src.Mips[0][i:]), v(tex.Mips[0][i:])
			angle[k] += math.Acos(min(1, max(-1, float64(a.Dot(b))))) * 180 / math.Pi
			for step := range 21 {
				h := mgl32.Vec3{float32(step-10) * .05, .12, 1}.Normalize()
				d := math.Pow(max(0, float64(a.Dot(h))), 64) - math.Pow(max(0, float64(b.Dot(h))), 64)
				lobe[k] += d * d
			}
		}
		count := float64(len(tex.Mips[0]) / 4)
		angle[k] /= count
		lobe[k] = math.Sqrt(lobe[k] / (21 * count))
	}
	t.Logf("%d bytes: mean angular error %.4f° to %.4f°, swept lobe RMS %.5f to %.5f", len(tuned), angle[0], angle[1], lobe[0], lobe[1])
	if angle[1] >= angle[0] || lobe[1] >= lobe[0] {
		t.Fatal("no normal improvement")
	}
}

func TestNeuralEngraving(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(1, 1, .1, 100)
	mesh := neuralSquare(s)
	src := engraving(t)
	normal, e := r.UploadTexture(src)
	if e != nil {
		t.Fatal(e)
	}
	ids := []gfx.TextureID{normal}
	for _, encode := range []func(*gfx.TextureData) ([]byte, error){neuraltexture.Compress, neuraltexture.CompressNormals} {
		data, err := encode(src)
		if err != nil {
			t.Fatal(err)
		}
		maps, err := r.UploadNeuralMaterial("engraving", NeuralMaterial{Normal: data})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, maps.Normal)
	}
	var mats []gfx.MaterialID
	for _, id := range ids {
		d := defaultMaterialDesc()
		d.Textures.Normal = id
		d.Params.Metallic = 1
		d.Params.Roughness = .34
		m, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		mats = append(mats, m)
	}
	if e = r.PrewarmMaterials(); e != nil {
		t.Fatal(e)
	}
	var rms [3]float64
	for step := range 9 {
		p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{2, 2, 2}, Direction: mgl32.Vec3{float32(step-4) * .25, .22, -1}.Normalize()}
		var ref []byte
		for i, m := range mats {
			p.Frame++
			p.Instances = []gfx.Instance{{Mesh: mesh, Transform: mgl32.Translate3D(0, 0, -2), Material: m, Color: mgl32.Vec4{1, 1, 1, 1}}}
			img := s.draw().Pix
			if i == 0 {
				ref = img
				continue
			}
			x := neuralRMS(img, ref)
			rms[i] += x * x
		}
	}
	t.Logf("nine light positions RMS %.4f to %.4f", math.Sqrt(rms[1]/9), math.Sqrt(rms[2]/9))
	if rms[2] >= rms[1] {
		t.Fatal("lost moving highlight")
	}
}

package render

import (
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

// Repeated lettering and narrow crossbars on the floor. The downward
// gradient spans multiple glyph strokes near the end of the corridor.
func neuralLetters(flat bool) *gfx.TextureData {
	const n = 128
	src := gfx.TextureData{Width: n, Height: n, Format: gfx.FormatRGBA8Unorm}
	for w := n; w > 0; w /= 2 {
		pixels := make([]byte, w*w*4)
		for i := range w * w {
			x, y := i%w, i/w
			value := 24
			if w == n {
				u, v := x%32, y%64
				if (!flat || x >= 32 && x < 96 && y >= 32 && y < 96) && v >= 6 && v < 58 && (u >= 4 && u < 10 || u >= 10 && u < 27 && (v < 12 || v >= 29 && v < 35 || v >= 52)) {
					value = 234
				}
			} else {
				prev := src.Mips[len(src.Mips)-1]
				value = 2
				for j := range 4 {
					value += int(prev[((2*y+j/2)*w*2+2*x+j%2)*4])
				}
				value /= 4
			}
			for c := range 3 {
				pixels[4*i+c] = byte(value)
			}
			pixels[4*i+3] = 255
		}
		src.Mips = append(src.Mips, pixels)
	}
	return &src
}

func neuralLettering(t *testing.T) []byte {
	d, err := neuraltexture.Compress(neuralLetters(false))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNeuralAnisotropy(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const w, h = 240, 160
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, MaterialAnisotropy: 8, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	mesh := s.mesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
		-20, -1, -1, 0, 1, 0, -10, .5, 1, 0, 0, 1, 20, -1, -1, 0, 1, 0, 10, .5, 1, 0, 0, 1,
		20, -1, -30, 0, 1, 0, 10, 15, 1, 0, 0, 1, -20, -1, -30, 0, 1, 0, -10, 15, 1, 0, 0, 1,
	}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
	data := neuralLettering(t)
	id, err := r.UploadNeuralBaseColor("floor", data)
	if err != nil {
		t.Fatal(err)
	}
	standard, err := r.UploadNeuralTexture("decoded", data)
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	material := func(tex gfx.TextureID, taps uint16) gfx.MaterialID {
		r.cfg.MaterialAnisotropy = taps
		m, e := r.CreateMaterial(&gfx.MaterialDesc{Features: []string{"UNLIT"}, Textures: gfx.MaterialTextures{BaseColor: tex}, Params: gfx.MaterialParams{BaseColor: white, Roughness: 1}})
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	mats := [3]gfx.MaterialID{material(standard, 8), material(id, 1), material(id, 8)}
	if err := r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	var prev [3][]byte
	var elapsed [3][]time.Duration
	var error2, delta2, contrast [3]float64
	count := 0
	for frame := range 12 {
		p.Views[0].View = mgl32.Translate3D(-.011*float32(frame), 0, .041*float32(frame))
		var images [3][]byte
		for j, m := range mats {
			p.Instances = []gfx.Instance{{Mesh: mesh, Material: m, Color: white, Transform: mgl32.Ident4()}}
			p.Frame++
			images[j] = s.draw().Pix
			p.Frame++
			passes, e := r.ProfileFrame(p)
			if e != nil {
				t.Fatal(e)
			}
			for _, sample := range passes {
				if sample.Name == "opaque" && sample.GPUIntervals > 0 {
					elapsed[j] = append(elapsed[j], sample.GPU)
				}
			}
		}
		for y := h/2 + 11; y < h/2+43; y++ {
			for x := 12; x < w-12; x++ {
				count++
				at := 4 * (y*w + x)
				for j, img := range images {
					e := float64(img[at]) - float64(images[0][at])
					error2[j] += e * e
					c := float64(img[at]) - float64(img[at-4])
					contrast[j] += c * c
					if frame > 0 {
						de := e - (float64(prev[j][at]) - float64(prev[0][at]))
						delta2[j] += de * de
					}
				}
			}
		}
		prev = images
	}
	for j, label := range []string{"hardware 8x", "neural 1x", "neural 8x"} {
		var gpu time.Duration
		if a := elapsed[j]; len(a) > 0 {
			slices.Sort(a)
			gpu = a[len(a)/2]
		}
		t.Logf("%s RMS %.2f, temporal error %.2f, stroke contrast %.2f, median opaque GPU %v (%d samples)", label, math.Sqrt(error2[j]/float64(count)), math.Sqrt(delta2[j]*12/float64(11*count)), math.Sqrt(contrast[j]/float64(count)), gpu, len(elapsed[j]))
	}
	if contrast[0] < float64(count)*4 || error2[2] >= error2[1] || delta2[2] >= delta2[1] || contrast[2] <= contrast[1] {
		t.Fatal("lost distant lettering or unstable pan")
	}
}

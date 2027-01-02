package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

func neuralLeaves() *gfx.TextureData {
	const n = 128
	pixels := make([]byte, n*n*4)
	for i := range n * n {
		x, y := float64(i%n%32)-15.5, float64(i/n%32)-15.5
		if i/32%2 != i/n/32%2 {
			x = -x
		}
		u, v := (x+y*.47)/7, (y-x*.47)/15
		a := byte(0)
		if u*u+v*v < 1 || math.Abs(x+.47*y) < 1.25 && y > 0 {
			a = 255
		}
		copy(pixels[i*4:], []byte{46, 160, 72, a})
	}
	return &gfx.TextureData{Width: n, Height: n, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{pixels}}
}

func TestNeuralCutoutCoverage(t *testing.T) {
	src := neuralLeaves()
	for _, cutoff := range []float32{.3, .5, .68} {
		data, err := neuraltexture.CompressCutout(src, cutoff)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := neuraltexture.CutoutMips(src, cutoff)
		if err != nil {
			t.Fatal(err)
		}
		d, err := neuraltexture.Open(data)
		if err != nil {
			t.Fatal(err)
		}
		var base int
		for l, pix := range ref.Mips {
			plane, e := d.AlphaPlane(l)
			if e != nil {
				t.Fatal(e)
			}
			count := 0
			for j := 3; j < len(pix); j += 4 {
				v := byte(255)
				if plane != nil {
					v = plane[j/4]
				}
				if v != pix[j] {
					t.Fatal("alpha changed", l, j, v, pix[j])
				}
				if float32(v)/255 >= cutoff {
					count++
				}
			}
			if l == 0 {
				base = count
			}
			want := int(math.Round(float64(base) * float64(len(pix)) / float64(len(ref.Mips[0]))))
			if count != want {
				t.Fatal(l, cutoff, count, want)
			}
		}
		t.Logf("cutoff %.2f: %d bytes, %d levels, exact alpha", cutoff, len(data), d.Levels())
	}
}

func TestNeuralCutoutZoom(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 320, 160, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, MaterialAnisotropy: 1, ShadowSize: 2048})
	r, p := s.r, s.p
	p.Views[0].Proj = gfx.PerspectiveReverseZ(math.Pi/2, 2, .1)
	p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{2, 2, 2}, Direction: mgl32.Vec3{1.75, 0, -1}, Angle: -1, Shadows: true, ShadowDistance: 8}
	mesh := neuralSquare(s)
	white := mgl32.Vec4{1, 1, 1, 1}
	src := neuralLeaves()
	payload, e := neuraltexture.CompressCutout(src, .5)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := neuraltexture.CutoutMips(src, .5)
	if e != nil {
		t.Fatal(e)
	}
	resident, e := r.UploadNeuralBaseColor("leaves", payload)
	if e != nil {
		t.Fatal(e)
	}
	plain, e := r.UploadTexture(ref)
	if e != nil {
		t.Fatal(e)
	}
	var mats []gfx.MaterialID
	for _, id := range []gfx.TextureID{plain, resident} {
		d := defaultMaterialDesc()
		d.Textures.BaseColor = id
		d.Alpha = gfx.AlphaMask
		d.Params.AlphaCutoff = .5
		d.DoubleSided = true
		m, e := r.CreateMaterial(&d)
		if e != nil {
			t.Fatal(e)
		}
		mats = append(mats, m)
	}
	if e = r.PrewarmMaterials(); e != nil {
		t.Fatal(e)
	}
	for _, extent := range []int{128, 96, 64, 48, 32} {
		size := float32(extent) / 160
		var ids, shadows [2][]bool
		var picked, shadowed [2]int
		var darkest, brightest [2]int
		for k, m := range mats {
			p.Instances = []gfx.Instance{
				{Mesh: mesh, Material: m, Color: white, Transform: mgl32.Translate3D(-.95, 0, -1).Mul4(mgl32.Scale3D(size, size, 1))},
				{Mesh: mesh, Color: white, Transform: mgl32.Translate3D(0, 0, -2.25).Mul4(mgl32.Scale3D(4.6, 2.3, 1))},
			}
			p.Frame++
			img := s.draw()
			pick, e := r.ReadIDs(p)
			if e != nil {
				t.Fatal(e)
			}
			darkest[k] = 255
			for y := range 160 {
				for x := range 160 {
					hit := pick.Pixels[4*(y*320+x)] == 1
					value := int(img.NRGBAAt(x+160, y).R)
					darkest[k] = min(darkest[k], value)
					brightest[k] = max(brightest[k], value)
					dark := value < 180
					ids[k] = append(ids[k], hit)
					shadows[k] = append(shadows[k], dark)
					if hit {
						picked[k]++
					}
					if dark {
						shadowed[k]++
					}
				}
			}
		}
		delta, cast := 0, 0
		for i := range ids[0] {
			if ids[0][i] != ids[1][i] {
				delta++
			}
			if shadows[0][i] != shadows[1][i] {
				cast++
			}
		}
		t.Logf("%d px: foreground %v, shadow %v, mask disagreements %d/%d", extent, picked, shadowed, delta, cast)
		t.Logf("shadow range %v to %v", darkest, brightest)
		if picked[0] < extent*extent/10 || shadowed[0] < extent*extent/80 || shadowed[0] > extent*extent ||
			delta > max(15, picked[0]/15) || cast > max(20, shadowed[0]/12) {
			t.Fatal("lost zoom coverage")
		}
	}
}

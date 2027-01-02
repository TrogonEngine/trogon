//go:build !nullbackend

package render

import (
	"encoding/binary"
	"image"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestWorkingPrimaries(t *testing.T) {
	for _, s := range []RGBSpace{Rec709, DisplayP3, Rec2020} {
		for _, d := range []RGBSpace{Rec709, DisplayP3, Rec2020} {
			for _, v := range []mgl32.Vec3{{1, 1, 1}, {1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {12, .2, .5}} {
				x, err := ConvertLinearRGB(v, s, d)
				if err != nil {
					t.Fatal(err)
				}
				y, err := ConvertLinearRGB(x, d, s)
				if err != nil || y.Sub(v).Len() > .00002 || v == (mgl32.Vec3{1, 1, 1}) && x.Sub(v).Len() > .000002 {
					t.Fatal(s, d, x, y, err)
				}
			}
		}
	}
	red, _ := ConvertLinearRGB(mgl32.Vec3{1, 0, 0}, Rec709, Rec2020)
	if red.Sub(mgl32.Vec3{.627404, .069097, .016391}).Len() > .000001 {
		t.Fatal(red)
	}
	if _, err := ConvertLinearRGB(red, Rec709, 99); err == nil {
		t.Fatal("accepted unknown primaries")
	}
}

// Decode ST 2084 directly into the mastering primaries. Passing through
// an SDR preview would discard precisely the chromaticities under test.
func pqNits(p []byte) mgl32.Vec3 {
	w := binary.LittleEndian.Uint32(p)
	var rgb mgl32.Vec3
	for i := range 3 {
		v := math.Pow(float64(w&1023)/1023, 32./2523)
		rgb[i] = float32(10000 * math.Pow(max(0, v-3424./4096)/(2413./128-2392./128*v), 16384./2610))
		w >>= 10
	}
	return rgb
}
func TestWideGamut(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const n = 96
	s := newStage(t, n, n, Config{AntiAliasing: AAOff, WorkingSpace: Rec2020, Display: Display{200, 800, 120}, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "wide", Width: n, Height: n, Format: gfx.FormatRGB10A2Unorm, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Defer(tex.Resource())
	r.surf = hdrTestSurface{r.dev, tex, gfx.FormatRGB10A2Unorm}
	if err = r.PrewarmBuiltins(gfx.FormatRGB10A2Unorm); err != nil {
		t.Fatal(err)
	}
	ui := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for i := 0; i < len(ui.Pix); i += 4 {
		ui.Pix[i], ui.Pix[i+3] = 255, 255
	}
	if err = r.SetSurfaceHUD(ui, 1); err != nil {
		t.Fatal(err)
	}
	p.Environment.Intensity = .00001
	p.Views[0].Target = gfx.TargetSurface
	p.Views = append(p.Views, p.Views[0])
	p.Views[1].Target = gfx.TargetOffscreen
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -3)}}
	data, sdr := make([]byte, n*n*4), make([]byte, n*n*4)
	read := func() (mgl32.Vec3, []byte) {
		p.Frame++
		s.finish()
		if err := r.dev.ReadTextureRegion(tex, n, n, data); err != nil {
			t.Fatal(err)
		}
		if err := r.ReadView(1, sdr); err != nil {
			t.Fatal(err)
		}
		hud := pqNits(data[(56*n+48)*4:])
		if hud.Sub(mgl32.Vec3{75.29, 8.29, 1.97}).Len() > 1.5 {
			t.Fatal("HUD primaries", hud)
		}
		return pqNits(data[(44*n+48)*4:]), sdr[(44*n+48)*4:][:3]
	}
	for j := range 3 {
		c := mgl32.Vec4{0, 0, 0, 1}
		c[j] = 1
		p.Instances[0].Material = s.unlit(c)
		got, preview := read()
		t.Logf("primary %d nits %.3f SDR %v", j, got, preview)
		// ACES(1) followed by the Rec.2020 to Rec.709 matrix,
		// unit clamp and sRGB transfer gives distinct SDR levels.
		if got.Sub(c.Vec3().Mul(200)).Len() > 3 || !within(float32(preview[j]), [3]float32{255, 245, 243}[j], 2) {
			t.Fatal("wrong HDR primary or SDR fallback", got, preview)
		}
		for k, b := range preview {
			if j != k && b > 2 {
				t.Fatal("secondary channel", preview)
			}
		}
	}
	// A Display P3 red texture is outside Rec.709. Check the transformed
	// channels before grading and compare its PQ signal with a constant.
	source := &gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{{255, 0, 0, 255}}}
	id, err := r.UploadColorTexture(source, DisplayP3)
	if err != nil {
		t.Fatal(err)
	}
	d := defaultMaterialDesc()
	d.Textures.Emissive = id
	d.Params.BaseColor = mgl32.Vec4{0, 0, 0, 1}
	d.Params.Emissive = mgl32.Vec3{1, 1, 1}
	p.Instances[0].Material, err = r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := read()
	want := mgl32.Vec3{.753833, .045744, -.001210}
	raw := readGuide(t, r, r.views[0].hdr, n, n)[n*44+48].Vec3()
	if raw.Sub(want).Len() > .0005 {
		t.Fatal("P3 texture", raw, want)
	}
	p.Instances[0].Material = s.unlit(want.Vec4(1))
	control, _ := read()
	t.Logf("P3 texture %.4f PQ %.3f vs constant %.3f", raw, got, control)
	if got.Sub(control).Len() > 1.6 {
		t.Fatal("texture primaries changed")
	}
	// An actual directional light must retain the wide green primary.
	d = defaultMaterialDesc()
	d.Params.BaseColor = mgl32.Vec4{1, 1, 1, 1}
	p.Instances[0].Material, err = r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	p.Sun.Direction = mgl32.Vec3{0, 0, -1}
	p.Sun.Color = mgl32.Vec3{0, 2, 0}
	light, _ := read()
	if light[1] < 50 || light[0]+light[2] > 2 {
		t.Fatal("lighting gamut", light)
	}
}

func TestGamutShoulder(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const n = 128
	s := newStage(t, n, n, Config{AntiAliasing: AAOff, ColorFormat: gfx.FormatRGB10A2Unorm, WorkingSpace: Rec2020, Display: Display{200, 800, 120}, GamutCompression: .18, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Environment.Intensity = .00001
	red, blue := mgl32.Vec3{1, .16, .015}, mgl32.Vec3{.08, .14, 1}
	fire := guideFlame(t, s, mgl32.Vec3{-.6, 0, -2})
	fire.Emission = red.Mul(4)
	p.Volumes = []gfx.Volume{fire}
	mesh := s.mesh(shapes.CubeMesh())
	for i, c := range []mgl32.Vec3{{1, 1, 1}, blue} {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: s.unlit(c.Vec4(1)), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(float32(i)*.6, 0, -2).Mul4(mgl32.Scale3D(.21, .3, .1))})
	}
	hue := func(c mgl32.Vec3) float64 {
		return math.Atan2(math.Sqrt(3)*float64(c[1]-c[2]), float64(2*c[0]-c[1]-c[2]))
	}
	var maxError float64
	var peak, step float32
	var prior [3]float32
	data := make([]byte, n*n*4)
	for i := range 73 {
		p.Environment.Exposure = float32(math.Exp2(float64(i)/8 - 4))
		p.Frame++
		s.finish()
		if err := r.dev.ReadTextureRegion(r.views[0].out, n, n, data); err != nil {
			t.Fatal(err)
		}
		for k, c := range []mgl32.Vec3{red, {1, 1, 1}, blue} {
			v := pqNits(data[(n*n/2+n/2+35*(k-1))*4:])
			top := max(v[0], v[1], v[2])
			if k == 1 {
				if v[0] != v[1] || v[1] != v[2] {
					t.Fatal("grey tinted", v)
				}
			} else {
				e := math.Abs(math.Remainder(hue(c)-hue(v), 2*math.Pi)) * 180 / math.Pi
				maxError = max(maxError, e)
				peak = max(peak, top)
			}
			if top < prior[k]-1 || top < 1 {
				t.Fatal("discontinuity", i, k, v, prior)
			}
			step = max(step, top-prior[k])
			prior[k] = top
		}
	}
	t.Logf("73 exposures max hue drift %.3f degrees max saturated patch %.1f nits largest 1/8 stop step %.1f nits final %v", maxError, peak, step, prior)
	if maxError > 1.2 || peak < 650 || peak >= 798 || prior[1] < 790 || step > 50 {
		t.Fatal("gamut shoulder")
	}
}

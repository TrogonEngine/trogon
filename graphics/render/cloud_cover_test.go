package render

import (
	"errors"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// cloudStage has a white floor and thick clouds over everything east of
// the middle.
func cloudStage(t *testing.T) *stage {
	t.Helper()
	return cloudStageConfig(t, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
}
func cloudStageConfig(t *testing.T, cfg Config) *stage {
	t.Helper()
	if b := os.Getenv("GOD3_GFX_BACKEND"); b == "" || b == "software" {
		t.Skip("takes minutes on the software backend")
	}
	s := newStage(t, 64, 64, cfg)
	m := weather.NewCloudMap(32, 32)
	for y := range 32 {
		for x := 16; x < 32; x++ {
			copy(m.Texels[4*(y*32+x):], []byte{255, 170, 255, 0})
		}
	}
	s.p.Environment.CloudCover = weather.CloudCover{Map: m, Size: mgl32.Vec2{40000, 40000}}
	s.p.Environment.Sky = weather.Sky{Zenith: mgl32.Vec3{.05, .1, .3}, Horizon: mgl32.Vec3{.05, .1, .3}, Ground: mgl32.Vec3{.05, .05, .05}}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "floor", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: mat, Color: mgl32.Vec4{1, 1, 1, 1},
		Transform: placed(mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{50000, 1, 50000})}}
	return s
}

func (s *stage) middle() mgl32.Vec3 { return s.hdr()[32*64+32] }

func TestCloudCover(t *testing.T) {
	s := cloudStage(t)
	see := func(eye, at mgl32.Vec3) mgl32.Vec3 {
		s.look(eye, at)
		s.p.Views[0].Lens.Cut = true
		s.draw()
		return s.middle()
	}
	east, west := mgl32.Vec3{8000, 2, 0}, mgl32.Vec3{-8000, 2, 0}
	up, down := mgl32.Vec3{0, 1000, 0}, mgl32.Vec3{0, -2, .5}
	clear, cloudy := see(west, west.Add(up)), see(east, east.Add(up))
	if blue := clear[2] / clear[0]; blue < 3 {
		t.Errorf("the open sky is %v", clear)
	}
	if blue := cloudy[2] / cloudy[0]; blue > .7*clear[2]/clear[0] {
		t.Errorf("under the clouds the sky is %v", cloudy)
	}
	// Their shadow is where they are, and slides away with a low sun.
	sunny, shaded := see(west, west.Add(down)), see(east, east.Add(down))
	if shaded[0] > .45*sunny[0] {
		t.Errorf("the floor is %v in the open and %v under the clouds", sunny, shaded)
	}
	s.p.Sun.Direction = mgl32.Vec3{1, -1, 0} // from the west
	edge := mgl32.Vec3{900, 2, 0}
	if c := see(edge, edge.Add(down)); c[0] < 1.3*shaded[0] {
		t.Errorf("light that passes the clouds from the side leaves %v", c)
	}
	s.p.Environment.CloudCover.Shadow = -1
	s.p.Sun.Direction = mgl32.Vec3{0, -1, 0}
	if c := see(east, east.Add(down)); c[0] < 1.5*shaded[0] {
		t.Errorf("without shadow the floor is %v", c)
	}
	s.p.Environment.CloudCover.Shadow = 0
	// The wind takes them away, and a new version of the map is seen.
	s.p.Environment.CloudCover.Offset = mgl32.Vec2{16000, 0}
	if c := see(east, east.Add(up)); c.Sub(clear).Len() > .02 {
		t.Errorf("the wind left %v, want %v", c, clear)
	}
	s.p.Environment.CloudCover.Offset = mgl32.Vec2{}
	m := s.p.Environment.CloudCover.Map
	for i := range m.Texels {
		m.Texels[i] = 0
	}
	m.Version++
	if c := see(east, east.Add(up)); c.Sub(clear).Len() > .02 {
		t.Errorf("a cleared map shows %v, want %v", c, clear)
	}
	m.Texels = m.Texels[:4]
	if s.r.Render(s.p) == nil {
		t.Error("a short map is accepted")
	}
}

// Rays and reflections see the clouds: the capture of the sky has them.
func TestCloudReflection(t *testing.T) {
	s := cloudStage(t)
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "mirror", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Metallic: 1, Roughness: .05}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances[0].Material = mat
	s.p.Sun.Color = mgl32.Vec3{.4, .4, .4}
	s.p.Sun.Direction = mgl32.Vec3{0, -1, -1}
	see := func(x float32) mgl32.Vec3 {
		s.look(mgl32.Vec3{x, 2, 0}, mgl32.Vec3{x, 0, .5})
		s.p.Views[0].Lens.Cut = true
		s.draw()
		return s.middle()
	}
	open, under := see(-9000), see(9000)
	if a, b := open[2]/open[0], under[2]/under[0]; a < 3 || b > .8*a {
		t.Errorf("a mirror shows %v in the open and %v under the clouds", open, under)
	}
}

// A picture of the sky stays behind the scene when clouds come over it.
func TestCloudsOverIBL(t *testing.T) {
	s := cloudStage(t)
	m := bakedSky(s.r.cfg.ProbeSize, .25)
	for _, mip := range m.Specular {
		for _, face := range mip {
			for i := 0; i < len(face); i += 8 {
				for k, v := range []float32{.2, .4, .6, 1} {
					ibl.PutF16(face[i+2*k:], v)
				}
			}
		}
	}
	s.p.Environment.IBL = m
	s.p.Instances = nil
	s.look(mgl32.Vec3{-9000, 2, 0}, mgl32.Vec3{-9000, 5, -10}) // where the map is clear
	cover := s.p.Environment.CloudCover
	for _, sky := range []weather.Sky{{}, s.p.Environment.Sky} {
		s.p.Environment.Sky = sky
		s.p.Environment.CloudCover = weather.CloudCover{}
		s.draw()
		alone := s.middle()
		s.p.Environment.CloudCover = cover
		s.draw()
		if c := s.middle(); alone[2] < .5 || c.Sub(alone).Len() > .02 {
			t.Errorf("sky %v: the picture shows %v beside the clouds, %v without them", sky, c, alone)
		}
	}
}

// The moon's light has the clouds' shadow too, and rain hangs under them.
func TestCloudMoonAndRain(t *testing.T) {
	s := cloudStage(t)
	s.p.Moon, s.p.Sun = s.p.Sun, gfx.DirectionalLight{}
	s.p.Environment.Intensity = .01
	see := func(eye, at mgl32.Vec3) mgl32.Vec3 {
		s.look(eye, at)
		s.p.Views[0].Lens.Cut = true
		s.draw()
		return s.middle()
	}
	open, under := see(mgl32.Vec3{-8000, 2, 0}, mgl32.Vec3{-8000, 0, .5}), see(mgl32.Vec3{8000, 2, 0}, mgl32.Vec3{8000, 0, .5})
	if under[0] > .45*open[0] || open[0] < .1 {
		t.Errorf("the moon leaves %v in the open and %v under clouds", open, under)
	}
	s.p.Environment.Intensity = 1
	level := mgl32.Vec3{9000, 500, 0}
	dry := see(level, level.Add(mgl32.Vec3{0, 0, -100}))
	m := s.p.Environment.CloudCover.Map
	for i := 3; i < len(m.Texels); i += 4 {
		m.Texels[i] = 255
	}
	m.Version++
	if wet := see(level, level.Add(mgl32.Vec3{0, 0, -100})); wet.Sub(dry).Len() < .2*dry.Len() {
		t.Errorf("rain leaves %v at %v", dry, wet)
	}
	if s.p.Environment.CloudCover.At(9000, 0).Rain < .9 {
		t.Error("the game does not know that it rains")
	}
}

// While the clouds drift the picture changes slowly, without the noise of
// the march.
func TestCloudsSteady(t *testing.T) {
	s := cloudStage(t)
	m := s.p.Environment.CloudCover.Map
	for i := range m.Texels {
		m.Texels[i] = [4]byte{140, 85, 200, 0}[i%4]
	}
	s.look(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{0, 500, -1000})
	step := func() []mgl32.Vec3 {
		s.p.Environment.CloudCover.Offset[0] += .2
		s.draw()
		return s.hdr()
	}
	for range 40 {
		step()
	}
	var worst float32
	last := step()
	for range 8 {
		next := step()
		var sum float32
		for i := range next {
			sum += float32(math.Abs(float64(next[i][1] - last[i][1])))
		}
		worst = max(worst, sum/float32(len(next)))
		last = next
	}
	if worst > .004 {
		t.Errorf("the mean change of a frame is %v", worst)
	}
}

// Traced sunlight has the clouds' shadow.
func TestCloudShadowTraced(t *testing.T) {
	s := cloudStage(t)
	s.p.Environment.RayTracing = true
	s.p.Environment.LightTracing.Mode = gfx.TracedDirect
	s.p.Environment.Intensity = 1e-5
	see := func(x float32) mgl32.Vec3 {
		s.look(mgl32.Vec3{x, 2, 0}, mgl32.Vec3{x, 0, .5})
		s.p.Views[0].Lens.Cut = true
		s.traced(gfx.TracedDirect, 1)
		s.p.Views[0].Lens.Cut = false
		return meanColor(s.settle(20))
	}
	open, under := see(-8000), see(8000)
	if under[0] > .45*open[0] || open[0] < .3 {
		t.Errorf("traced sunlight is %v in the open and %v under clouds", open, under)
	}
}

func TestCloudShadowOcean(t *testing.T) {
	s := cloudStage(t)
	ocean, err := s.r.NewOcean(OceanConfig{Grid: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer ocean.Close()
	s.p.Sun.Direction = mgl32.Vec3{0, -1, -.2}
	s.p.Environment.Intensity = .01
	see := func(x float32) mgl32.Vec3 {
		s.p.Instances = s.p.Instances[:0]
		if err := ocean.Append(s.p, OceanFrame{Center: mgl32.Vec3{x, 0, 0}}); err != nil {
			t.Fatal(err)
		}
		s.look(mgl32.Vec3{x, 6, 3}, mgl32.Vec3{x, 0, 0})
		s.p.Views[0].Lens.Cut = true
		s.draw()
		return meanColor(s.hdr())
	}
	if open, under := see(-8000), see(8000); under[0] > .8*open[0] || open[0] <= 0 {
		t.Errorf("the sea is %v in the open and %v under clouds", open, under)
	}
}

func TestDecodeTexture(t *testing.T) {
	r := new(Renderer)
	// A BC4 block of one value.
	got, err := r.DecodeTexture(&gfx.TextureData{Width: 4, Height: 4, Format: gfx.FormatBC4RUnorm, Mips: [][]byte{{90, 90, 0, 0, 0, 0, 0, 0}}})
	if err != nil || len(got) != 64 || got[0] != 90 || got[60] != 90 {
		t.Errorf("%v, %v", got, err)
	}
	for _, d := range []gfx.TextureData{{Width: 4, Height: 4, Format: gfx.FormatBC4RUnorm}, {Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{1, 2, 3, 4}}},
		{Width: 8, Height: 4, Format: gfx.FormatBC4RUnorm, Mips: [][]byte{{1}}}} {
		if _, err := r.DecodeTexture(&d); err == nil {
			t.Errorf("%+v decodes", d)
		}
	}
}

// The table of the BRDF shares a picture with the shadow of the clouds. It
// must light a mirror the same, and follow a new environment.
func TestCloudShadeKeepsBRDF(t *testing.T) {
	s := cloudStage(t)
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "metal", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .5, Metallic: 1}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances[0].Material = mat
	s.p.Sun = gfx.DirectionalLight{}
	s.look(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{0, 0, 3})
	cover := s.p.Environment.CloudCover
	see := func(m *ibl.Map) mgl32.Vec3 {
		s.p.Environment.IBL = m
		s.p.Views[0].Lens.Cut = true
		s.draw()
		s.draw()
		return s.middle()
	}
	// An even sky, with a table of its own for the BRDF.
	even := func(reflects float32) *ibl.Map {
		m := bakedSky(16, 1)
		fill := func(b []byte, v float32) {
			for i := 0; i < len(b); i += 2 {
				ibl.PutF16(b[i:], v)
			}
		}
		fill(m.BRDF, reflects)
		for i := range m.Specular {
			for f := range m.Specular[i] {
				fill(m.Specular[i][f], 1)
			}
		}
		return m
	}
	maps := []*ibl.Map{nil, even(.4), even(.1)}
	s.p.Environment.CloudCover = weather.CloudCover{}
	var before []mgl32.Vec3
	for _, m := range maps {
		before = append(before, see(m))
	}
	if before[1].Len() < 1.1*before[2].Len() {
		t.Fatalf("the tables do not show: %v", before)
	}
	s.p.Environment.CloudCover = cover
	for end := time.Now().Add(20 * time.Second); !s.r.clouds.wanted; time.Sleep(time.Millisecond) {
		if s.draw(); time.Now().After(end) {
			t.Fatal("no shadow of clouds")
		}
	}
	s.p.Environment.CloudCover = weather.CloudCover{}
	for i, m := range maps {
		if c := see(m); before[i].Len() == 0 || c.Sub(before[i]).Len() > .01*before[i].Len() {
			t.Errorf("environment %d: the metal is %v, before the clouds %v", i, c, before[i])
		}
	}
}

func TestCloudOrtho(t *testing.T) {
	s := cloudStage(t)
	s.p.Environment.CloudCover.Repeat = true
	view := &s.p.Views[0]
	view.Lens.Cut = true
	view.View = mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{0, 3, 0}, mgl32.Vec3{0, 0, 1})
	read := func(far, wind float32) (mgl32.Vec3, mgl32.Vec3) {
		view.Proj = orthoReverseZ(15000, 15000, .1, far)
		s.p.Environment.CloudCover.Offset = mgl32.Vec2{wind, 0}
		img := s.settle(2)
		return around(img, 32*64+15, 64, 2), around(img, 32*64+49, 64, 2)
	}
	left, right := read(50000, 0)
	moved, cleared := read(50000, 20000)
	near, clipped := read(100, 0)
	t.Logf("red west %.3f east %.3f after wind %.3f %.3f clipped %.3f %.3f", left[0], right[0], moved[0], cleared[0], near[0], clipped[0])
	if right.Sub(clipped).Len() < .05 || moved.Sub(near).Len() < .05 || cleared.Sub(clipped).Len() > .02 || left.Sub(near).Len() > .02 {
		t.Fatal("orthographic cloud origins, drift or far clipping")
	}
}

type shadeDevice struct {
	*null.Device
	fail   bool
	shades int
}

func (d *shadeDevice) Submit(c *gfx.CommandList) (gfx.SubmissionIndex, error) {
	if d.fail {
		d.fail = false
		return 0, errors.New("injected")
	}
	for _, p := range c.Passes {
		if p.Label == "clouds.shadow" {
			d.shades++
		}
	}
	return d.Device.Submit(c)
}

// The shadow and the BRDF of a frame that never reached the device are drawn
// in the next one.
func TestCloudShadeAfterFailure(t *testing.T) {
	d := &shadeDevice{Device: null.New(null.Config{})}
	s := newStageOnDevice(t, d, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.p.Environment.CloudCover = weather.CloudCover{Map: weather.NewCloudMap(4, 4)}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}}
	s.finish()
	change := map[string]func(){
		"a new sun": func() { s.p.Sun.Direction = mgl32.Vec3{1, -1, 0} },
		"a new environment without clouds": func() {
			s.p.Environment.CloudCover = weather.CloudCover{}
			s.p.Environment.IBL = bakedSky(16, 1)
		},
	}
	for _, name := range []string{"a new sun", "a new environment without clouds"} {
		s.finish()
		change[name]()
		d.fail, d.shades = true, 0
		if s.r.Render(s.p) == nil {
			t.Fatalf("%s: the frame did not fail", name)
		}
		s.finish()
		if d.shades != 1 {
			t.Errorf("%s: drawn %d times after a frame that failed", name, d.shades)
		}
		s.finish()
		if d.shades > 1 {
			t.Errorf("%s: drawn again without need", name)
		}
	}
}

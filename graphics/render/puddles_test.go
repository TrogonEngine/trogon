package render

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPuddleControls(t *testing.T) {
	var f gpuFrame
	for _, tc := range []struct {
		c    weather.Climate
		want float32
	}{
		{weather.Climate{Puddles: .9, PuddleReflections: 2}, 1},
		{weather.Climate{Puddles: .9, PuddleReflections: .35}, .35},
		{weather.Climate{Puddles: 1, PuddleReflections: 1, Submerged: .1}, 0},
		{weather.Climate{Puddles: .2, PuddleReflections: -1}, 0},
		{weather.Climate{PuddleReflections: 1}, 0},
		{weather.Climate{}, 0},
	} {
		fillClimate(&f, tc.c)
		if f.WaterLight[2] != tc.want {
			t.Fatal("unexpected reflection gain", tc, f.WaterLight[2])
		}
	}
}

// The lower portion of this view contains only the top of the water.
// Moving clouds above it cannot change these pixels through the camera's
// atmospheric pass or a cloud shadow. They must move in the reflection.
func TestVulkanCloudReflection(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	const w, h = 192, 128
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	o, err := s.r.NewOcean(OceanConfig{Grid: 48, Radius: 80, Amplitude: .015})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.55, 0}, mgl32.Vec3{0, 1.25, -1}, mgl32.Vec3{0, 1, 0})
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{3, 3, 3}}
	p.Environment.Daylight = weather.Daylight{SunRadius: .012}
	p.Environment.Sky = weather.Sky{Zenith: mgl32.Vec3{.04, .16, .41}, Horizon: mgl32.Vec3{.45, .65, .9}}
	p.Environment.Intensity = 1
	if err := o.Append(p, OceanFrame{Calm: 1}); err != nil {
		t.Fatal(err)
	}
	draw := func(c weather.CloudLayer) []byte {
		p.Environment.Clouds = c
		p.Frame++
		return s.draw().Pix[w*h*2:]
	}
	clear := draw(weather.CloudLayer{})
	c := weather.CloudLayer{BaseHeight: 80, Thickness: 50, Scale: 115, Coverage: .42, Density: .01, Steps: 4}
	before := draw(c)
	c.Offset[0] = 120
	after := draw(c)
	changed := 0
	for i := 0; i < len(before); i += 4 {
		if d := int(before[i]) - int(after[i]); d > 3 || d < -3 {
			changed++
		}
	}
	t.Log("water pixels following clouds", changed)
	if changed < 100 || !bytes.Equal(clear, draw(weather.CloudLayer{})) {
		t.Fatal("missing or stale cloud reflection")
	}
}

// A red panel reflected into the lower half should follow the actual
// panel when it moves and disappear when the ground dries.
func TestPuddleReflectionPixels(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	for _, aa := range []AntiAliasing{AAOff, AAFXAA, AATemporal} {
		t.Run(string(aa), func(t *testing.T) { checkPuddleReflection(t, aa) })
	}
}

func checkPuddleReflection(t *testing.T, aa AntiAliasing) {
	const w, h = 192, 128
	s := newStage(t, w, h, Config{AntiAliasing: aa, DisableRayTracing: true, NoBackgroundPrewarm: true})
	mesh := s.mesh(shapes.CubeMesh())
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, .94, -1}, mgl32.Vec3{0, 1, 0})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Ambient: .04}
	ground, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.06, .06, .06, 1}, Roughness: .65}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{
		{Mesh: mesh, Color: white, Material: ground, Transform: mgl32.Translate3D(0, -.1, -8).Mul4(mgl32.Scale3D(10, .1, 8))},
		{Mesh: mesh, Color: white, Material: s.unlit(mgl32.Vec4{4, .02, .02, 1})},
	}
	draw := func(wet, gain float32) []byte {
		s.p.Environment.Climate = weather.Climate{Puddles: wet, PuddleReflections: gain}
		// Start each comparison at the same jitter phase, then resolve
		// with real history so a previous setting cannot bias the result.
		if aa == AATemporal {
			for i := range 2 {
				s.p.Views[0].Lens.Cut = i == 0
				s.p.Frame++
				s.draw()
			}
		}
		s.p.Frame++
		return bytes.Clone(s.draw().Pix)
	}
	for _, side := range []float32{-1, 1} {
		s.p.Instances[1].Transform = mgl32.Translate3D(1.45*side, 1.3, -6).Mul4(mgl32.Scale3D(.94, 1.12, .1))
		if !bytes.Equal(draw(0, 0), draw(0, 1)) {
			t.Fatal("reflected on dry ground")
		}
		plain, reflected := draw(1, 0), draw(1, 1)
		count := 0
		for y := range h {
			for x := range w {
				i := 4 * (y*w + x)
				if int(reflected[i])-int(plain[i]) < 12 {
					continue
				}
				if y < h/2 || (x < w/2) != (side < 0) {
					t.Fatal("reflection outside receiver", x, y)
				}
				count++
			}
		}
		if count < 100 {
			t.Fatal("missing reflected panel", side, count)
		}
		t.Log("reflected pixels", side, count)
	}
}

func TestCloseWithPuddleMirrors(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	mesh, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{mesh}, 1)
	p.Environment.Climate = weather.Climate{Puddles: 1, PuddleReflections: 1}
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.3, 0}, mgl32.Vec3{0, .85, -1}, mgl32.Vec3{0, 1, 0})
	p.Instances[0].Transform = mgl32.Translate3D(0, -.1, -3)
	p.Instances[0].ReflectInWater = true
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	if r.views[0].puddle == nil {
		t.Fatal("the frame has no puddle mirror")
	}
}

func TestSharpenThroughFog(t *testing.T) {
	s := newStage(t, 64, 48, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.p.Environment.Fog = weather.VolumetricFog{Color: mgl32.Vec3{.31, .17, .05}, Density: .7, Distance: 12}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{.01, .02, .35, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -5).Mul4(mgl32.Scale3D(12, 12, .2))}}
	plain := s.draw()
	if err := s.r.SetPostProcess(PostProcess{Sharpen: 1, Aberration: 4}); err != nil {
		t.Fatal(err)
	}
	filtered := s.draw()
	for i, b := range plain.Pix {
		if d := int(filtered.Pix[i]) - int(b); d < -1 || d > 1 {
			t.Fatal("uniform surface changed under fog", i, d)
		}
	}
}

func TestVulkanPuddleOffscreen(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 192, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	s.look(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, .55, -1})
	s.p.Environment.Climate = weather.Climate{Puddles: 1, PuddleReflections: 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Ambient: .02}
	s.put(shapes.CubeMesh(), matte(.07), mgl32.Vec3{0, -.1, -8}, mgl32.Vec3{14, .1, 14})
	s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{6, 0, 0, 1}), Transform: mgl32.Translate3D(0, 3, -7).Mul4(mgl32.Scale3D(3, 1, .1))})
	v := s.p.Views[0]
	c := v.Proj.Mul4(v.View).Mul4x1(mgl32.Vec4{0, 2, -7.1, 1})
	if c[1] <= c[3] {
		t.Fatal("sign is in view")
	}
	draw := func(mark bool) []byte {
		s.p.Instances[1].ReflectInWater = mark
		s.p.Frame++
		return bytes.Clone(s.draw().Pix)
	}
	before, on, after := draw(false), draw(true), draw(false)
	n := 0
	for i := 0; i < len(on); i += 4 {
		if int(on[i]) > int(before[i])+15 && on[i] > on[i+1]+10 {
			n++
		}
	}
	t.Logf("offscreen sign reached %d pixels", n)
	if n < 25 || !bytes.Equal(before, after) {
		t.Fatal("offscreen reflection missing or stale")
	}
}

func TestPuddleTerraces(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 288, 192, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	s.look(mgl32.Vec3{0, 1.3, 0}, mgl32.Vec3{0, .85, -1})
	p := s.p
	p.Environment.Climate = weather.Climate{Puddles: 1, PuddleReflections: 1}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Ambient: .02}
	var planes []gfx.PuddleRegion
	for j := range 3 {
		x, y := float32(j-1)*1.32, float32(j-1)*.38
		s.put(shapes.CubeMesh(), matte(.07), mgl32.Vec3{x, y - .1, -3.25}, mgl32.Vec3{.66, .1, 3})
		planes = append(planes, gfx.PuddleRegion{Center: mgl32.Vec3{x, y, -3.25}, HalfSize: mgl32.Vec2{.66, 3}})
	}
	// A large sign above the viewport spans all three reflected images.
	p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{7, .04, 0, 1}), Transform: mgl32.Translate3D(0, 4, -7).Mul4(mgl32.Scale3D(10, 1, .1))})
	v := p.Views[0]
	c := v.Proj.Mul4(v.View).Mul4x1(mgl32.Vec4{0, 3, -7.1, 1})
	if c[1] <= c[3] {
		t.Fatal("sign inside viewport")
	}
	draw := func(list []gfx.PuddleRegion, mark bool) []byte {
		p.PuddleRegions = list
		p.Instances[3].ReflectInWater = mark
		p.Frame++
		return bytes.Clone(s.draw().Pix)
	}
	base := draw(nil, false)
	all := draw(append(planes, gfx.PuddleRegion{Center: mgl32.Vec3{0, -1, -10}, HalfSize: mgl32.Vec2{.1, .1}}), true)
	var count [3]int
	for j := range planes {
		solo := draw(planes[j:j+1], true)
		for i := 0; i < len(all); i += 4 {
			if int(solo[i])-int(base[i]) > 12 {
				count[j]++
				if solo[i] != all[i] {
					t.Fatalf("plate %d has residue at %d: %d vs %d", j, i, solo[i], all[i])
				}
			}
		}
	}
	t.Logf("matching sign pixels at three levels %v", count)
	if min(count[0], count[1], count[2]) < 20 || !bytes.Equal(base, draw(nil, false)) {
		t.Fatal("missing or stale reflection")
	}
}

// The plane of a wet square that reaches behind the camera counts at every
// heading, and before those of small puddles.
func TestPuddlePlaneUnderfoot(t *testing.T) {
	var g groundField
	small := []gfx.PuddleRegion{
		{Center: mgl32.Vec3{0, .8, -12}, HalfSize: mgl32.Vec2{.5, .5}},
		{Center: mgl32.Vec3{3, .4, -12}, HalfSize: mgl32.Vec2{.5, .5}},
		{Center: mgl32.Vec3{-3, 0, -12}, HalfSize: mgl32.Vec2{.5, .5}},
	}
	for _, half := range []float32{5, 20} {
		square := gfx.PuddleRegion{Center: mgl32.Vec3{0, 2, 0}, HalfSize: mgl32.Vec2{half, half}}
		for _, off := range []float32{0, 1.7} {
			for degree := range 360 {
				sin, cos := math.Sincos(float64(degree) * math.Pi / 180)
				eye := mgl32.Vec3{off, 3.6, off}
				v := &gfx.View{View: mgl32.LookAtV(eye, eye.Add(mgl32.Vec3{float32(sin), -.2, -float32(cos)}), mgl32.Vec3{0, 1, 0}), Proj: mgl32.Perspective(1, 1.5, .1, 100)}
				if p := g.planes(append(small, square), v, 0); p[0] != 2 {
					t.Fatalf("a square of %v m, eye %v m off its middle, %d degrees: the planes are %v", 2*half, off, degree, p)
				}
			}
		}
	}
	// Behind the camera there is nothing to reflect in.
	v := &gfx.View{View: mgl32.LookAtV(mgl32.Vec3{0, 3, 0}, mgl32.Vec3{0, 3, -1}, mgl32.Vec3{0, 1, 0}), Proj: mgl32.Perspective(1, 1.5, .1, 100)}
	if p := g.planes([]gfx.PuddleRegion{{Center: mgl32.Vec3{0, 2, 9}, HalfSize: mgl32.Vec2{5, 5}}}, v, 7); p != (mgl32.Vec4{7, 0, 0, 1}) {
		t.Errorf("a puddle behind the camera gives %v", p)
	}
}

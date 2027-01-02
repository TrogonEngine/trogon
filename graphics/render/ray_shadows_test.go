package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// mirrorWall is a mirror ahead that shows a wall behind the camera. The board
// hides the wall from light from above and is not in the picture.
func mirrorWall(t *testing.T, cfg Config) (s *stage, read func(board bool) uint8) {
	t.Helper()
	cfg.AntiAliasing, cfg.NoBackgroundPrewarm = AAOff, true
	s = newIndirectStage(t, 135, 129, cfg)
	p := s.p
	p.Environment = gfx.Environment{RayTracing: true, Intensity: .001, Exposure: 1, NoBloom: true}
	white := mgl32.Vec4{1, 1, 1, 1}
	mirror := s.surface(gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04})
	cube := s.mesh(shapes.CubeMesh())
	p.Instances = []gfx.Instance{
		{Mesh: cube, Material: mirror, Transform: mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(1.2, 1.2, .1)), Color: white},
		{Mesh: cube, Transform: mgl32.Translate3D(0, 0, 7).Mul4(mgl32.Scale3D(3, 3, .1)), Color: white},
		{Mesh: cube, Transform: mgl32.Translate3D(0, 1.25, 5.5).Mul4(mgl32.Scale3D(.8, .8, .05)), Color: white},
	}
	all := p.Instances
	return s, func(board bool) uint8 {
		p.Instances = all[:2]
		if board {
			p.Instances = all
		}
		p.Frame++
		return s.draw().NRGBAAt(67, 71).R
	}
}

// No surface in the view needs a shadow page of this lamp. Its light in the
// mirror still has a shadow.
func TestReflectedShadowWithoutPages(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	for _, virtual := range []bool{false, true} {
		s, read := mirrorWall(t, Config{VirtualShadows: virtual})
		s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{0, 2.5, 4}, Range: 5, Intensity: 8, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
		open, blocked := read(false), read(true)
		s.p.Lights[0].Shadows = false
		if through := read(true); open < 40 || blocked > 5 || through != open {
			t.Errorf("virtual shadows %v: open %d, blocked %d, blocked without shadows %d", virtual, open, blocked, through)
		}
	}
}

func TestReflectedSunShadows(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s, read := mirrorWall(t, Config{})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 1}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	open, blocked := read(false), read(true)
	s.p.Sun.Shadows = false
	if through := read(true); open < 40 || blocked > 5 || through != open {
		t.Errorf("open %d, blocked %d, blocked without shadows %d", open, blocked, through)
	}
}

// Without shadows the sun lights a closed room, whatever traces its light.
func TestRaysSunWithoutShadows(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s := newIndirectStage(t, 60, 45, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	indirectRoom(s)
	p := s.p
	p.Lights = nil
	check := func(name string, least float32, read func() float32) {
		t.Helper()
		p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.3, -1, -.6}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
		closed := read()
		p.Sun.Shadows = false
		if through := read(); closed > .01 || through < least {
			t.Errorf("%s: light with shadows %.4f, without %.4f", name, closed, through)
		}
	}
	direct := func() float32 { return meanColor(s.settle(3))[1] }
	check("ray tracing", .1, direct)
	if err := s.r.SetPixelGI(true); err != nil {
		t.Fatal(err)
	}
	check("indirect light", .02, func() float32 {
		lit := meanColor(s.settle(40))[1]
		if !s.r.PixelGIActive(0) {
			t.Fatal("no indirect light")
		}
		if err := s.r.SetPixelGI(false); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.r.SetPixelGI(true) }()
		return lit - direct()
	})
	if err := s.r.SetPixelGI(false); err != nil {
		t.Fatal(err)
	}
	for _, scene := range []bool{false, true} {
		check("reference", .03, func() float32 {
			f, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 16, Bounces: 1, Scene: scene})
			if err != nil {
				t.Fatal(err)
			}
			var sum float32
			for _, px := range f.Pixels {
				sum += px.Direct[1]
			}
			return sum / float32(len(f.Pixels))
		})
	}
	for _, mode := range []gfx.TracedLight{gfx.TracedDirect, gfx.TracedFull} {
		p.Environment.LightTracing = gfx.LightTracing{Mode: mode}
		check("path tracing", .1, func() float32 { return meanColor(s.traced(mode, 32))[1] })
	}
	bounces := meanColor(s.settle(32))
	p.Environment.LightTracing.Mode = gfx.TracedDirect
	if once := meanColor(s.traced(gfx.TracedDirect, 32)); bounces[1] < once[1]+.02 {
		t.Errorf("traced bounces %.4f, straight light alone %.4f", bounces[1], once[1])
	}
}

// The mark must stay apart from lights without shadows, from fire lights and
// from the picture that shares its number.
func TestRayShadowSlot(t *testing.T) {
	for image := range 128 {
		l := gfx.Light{Image: uint8(image), Intensity: 1}
		var g gpuLight
		encodeLight(&g, &l, rayShadowSlot)
		slot := float64(g.ColorShadow[3])
		if picture := int((slot-math.Floor(slot))*128 + .5); slot <= -2 || slot >= -1 || picture != image {
			t.Fatalf("image %d: slot %v, picture %d", image, slot, picture)
		}
		if encodeLight(&g, &l, -1); g.ColorShadow[3] < -1 {
			t.Fatalf("image %d without shadows: slot %v", image, g.ColorShadow[3])
		}
	}
}

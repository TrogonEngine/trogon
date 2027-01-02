package render

import (
	"errors"
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestHybridReflectionPixels(t *testing.T) {
	sideBySide(t)
	hybridReflectionPixels(t, newStage(t, 128, 128, Config{AntiAliasing: AATemporal}), false)
}

func hybridReflectionPixels(t *testing.T, s *stage, native bool) {
	t.Helper()
	p := s.p
	p.Environment.RayTracing = true
	p.Environment.Exposure = 1
	p.Environment.Intensity = .001
	white := mgl32.Vec4{1, 1, 1, 1}
	mat := func(rough float32) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Roughness: rough, Metallic: 1}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mirror := mat(.04)
	// A panel whose full raster shading and reduced ray shading differ.
	id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Features: []string{"UNLIT"}, DoubleSided: true, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 1, 0, 1}, Emissive: mgl32.Vec3{0, .35, 0}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	cube := s.mesh(shapes.CubeMesh())
	plate := func(x, z, angle, r float32) mgl32.Mat4 {
		return mgl32.Translate3D(x, 0, z).Mul4(mgl32.HomogRotate3DY(angle)).Mul4(mgl32.Scale3D(r, r, .015))
	}
	p.Instances = []gfx.Instance{
		{Mesh: cube, Material: mirror, Color: white, Transform: plate(0, -3, 0, 1.8)},
		{Mesh: cube, Material: mirror, Color: white, Transform: plate(0, 4, -math.Pi/4, 2)},
		{Mesh: cube, Material: id, Color: white, Transform: plate(3, 4, math.Pi/2, 1.6)},
	}
	draw := func() color.NRGBA {
		p.Frame++
		c := s.draw().NRGBAAt(64, 64)
		if !s.r.views[0].rtOn || s.r.HardwareRayQueriesActive() != native {
			t.Fatalf("expected active rays, native=%v", native)
		}
		return c
	}
	two := draw()
	p.Instances[1].Transform = plate(0, 4, 0, 2)
	facing := draw()
	t.Logf("two specular hits %v facing mirrors %v", two, facing)
	if int(two.G)-int(facing.G) < 90 {
		t.Error("second mirror did not reveal off-camera emitter")
	}
	// Rotate the first mirror so the emitting target appears on screen.
	p.Instances[0].Transform = plate(0, -6, math.Pi/6, 2)
	p.Instances[1] = p.Instances[2]
	p.Instances = p.Instances[:2]
	p.Instances[1].Transform = plate(1.6, -5.08, 0, .7)
	p.Views[0].Lens.Cut = true
	cold := draw()
	p.Views[0].Lens.Cut = false
	warm := draw()
	for range 7 {
		warm = draw()
	}
	if s.r.frame.RayHistory != 1 {
		t.Error("temporal ray history did not activate")
	}
	// Move along the reflection ray until the target is outside the
	// viewport. Its contribution must survive the screen boundary.
	p.Instances[1].Transform = plate(4, -3.7, 0, 1)
	off := draw()
	for range 4 {
		off = draw()
	}
	t.Logf("cold %v on screen %v off screen %v", cold, warm, off)
	if int(warm.G)-int(cold.G) < 8 || off.G < 100 || int(warm.G)-int(off.G) < 8 {
		t.Error("screen detail or offscreen continuity missing")
	}
	p.Instances[0].Material = mat(.18)
	for range 9 {
		off = draw()
	}
	if off.G < 65 {
		t.Errorf("rough mirror lost the emitter: %v", off)
	}
	p.Views[0].Lens.Cut = true
	p.Instances = p.Instances[:1]
	if dark := draw(); dark.G > 20 || s.r.frame.RayHistory != 0 {
		t.Errorf("stale cut: %v", dark)
	}
}

// Move an emissive panel across the view in one frame. The hit at the
// centre of the mirror had empty space behind it at its new screen UV.
// Its old raster colour is recoverable only through object reprojection.
func TestMovingRayHistory(t *testing.T) {
	sideBySide(t)
	movingRayHistory(t, false)
}

func movingRayHistory(t *testing.T, native bool) {
	const n = 128
	s := newStage(t, n, n, Config{AntiAliasing: AATemporal, HardwareRayQueries: native})
	if native {
		dev := s.r.dev.(gfx.RayQueryDevice)
		lid, err := dev.CreateRayLayout()
		if errors.Is(err, gfx.ErrUnsupported) {
			t.Skip("native queries unavailable")
		}
		if err != nil {
			t.Fatal(err)
		}
		s.r.Defer(lid.Resource())
	}
	p := s.p
	p.Environment.RayTracing = true
	p.Environment.Intensity = .001
	white := mgl32.Vec4{1, 1, 1, 1}
	material := func(m gfx.MaterialDesc) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&m)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mirror := material(gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Roughness: .04, Metallic: 1}})
	lamp := material(gfx.MaterialDesc{Features: []string{"UNLIT"}, DoubleSided: true, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 1, 0, 1}, Emissive: mgl32.Vec3{0, .35, 0}, Roughness: 1}})
	cube := s.mesh(shapes.CubeMesh())
	m := shapes.CubeMesh()
	m.Skin = make([]gfx.Influence, len(m.Vertices)/m.Format.Floats())
	for i := range m.Skin {
		m.Skin[i].Weights[0] = 1
	}
	skin := s.mesh(m)
	pal, joints := p.AddPalette(1)
	p.Instances = []gfx.Instance{
		{Mesh: cube, Material: mirror, Color: white, Transform: mgl32.Translate3D(0, 0, -6).Mul4(mgl32.HomogRotate3DY(math.Pi / 6)).Mul4(mgl32.Scale3D(2, 2, .015))},
		{Mesh: cube, Material: lamp, Color: white},
	}
	raw := make([]byte, n*n*8)
	for _, skinned := range []bool{false, true} {
		panel := &p.Instances[1]
		if skinned {
			panel.Mesh = skin
			panel.Palette = pal
		}
		draw := func(y float32, tag uint64, cut bool) float32 {
			panel.MotionID = tag
			p.Views[0].Lens.Cut = cut
			joints[0] = mgl32.Ident4()
			if skinned {
				joints[0] = mgl32.Translate3D(0, y/.58, 0)
				y = 0
			}
			panel.Transform = mgl32.Translate3D(1.6, y, -5.08).Mul4(mgl32.Scale3D(.58, .58, .015))
			p.Frame++
			s.finish()
			if s.r.HardwareRayQueriesActive() != native {
				t.Fatal("wrong traversal backend")
			}
			if err := s.r.dev.ReadTextureRegion(s.r.views[0].hdr, n, n, raw); err != nil {
				t.Fatal(err)
			}
			return halfValue(raw[(n/2*n+n/2)*8+2:])
		}
		draw(-1.1, 9, true)
		draw(-1.1, 9, false)
		moving := draw(0, 9, false)
		draw(-1.1, 10, true)
		draw(-1.1, 10, false)
		fresh := draw(0, 11, false)
		cut := draw(0, 11, true)
		t.Logf("skinned %t moving %.4f new identity %.4f cut %.4f", skinned, moving, fresh, cut)
		if !(moving > fresh+.04 && math.Abs(float64(fresh-cut)) < .04) {
			t.Error("lost moving history or reused a disocclusion")
		}
	}
}

//go:build trogon_rayquery && !rust && !(js && wasm)

package render

import (
	"errors"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func requireRayDevice(t *testing.T, s *stage) {
	t.Helper()
	d, ok := s.r.dev.(gfx.RayQueryDevice)
	if !ok {
		t.Fatal("missing native ray-query extension")
	}
	layout, err := d.CreateRayLayout()
	if errors.Is(err, gfx.ErrUnsupported) {
		t.Skip("adapter has no hardware ray query support")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = s.r.dev.Release(layout.Resource()); err != nil {
		t.Fatal(err)
	}
}

func TestNativeRayShadowPixels(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("choose a native desktop backend for hardware ray queries")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, HardwareRayQueries: true})
	requireRayDevice(t, s)
	animatedShadow(t, s, true)
}

// The cube behind the camera is visible only in the traced mirror. Tint
// edits must refresh reflection shading without replacing the native scene.
func TestNativeRayReflection(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("requires desktop ray queries")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, HardwareRayQueries: true})
	requireRayDevice(t, s)
	s.p.Environment.RayTracing = true
	w := mgl32.Vec3{1, 1, 1}
	s.p.Environment.Sky = weather.Sky{Horizon: w, Zenith: w, Ground: w}
	mirror, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: w.Vec4(1), Metallic: 1, Roughness: .04}})
	if err != nil {
		t.Fatal(err)
	}
	box := s.mesh(shapes.CubeMesh())
	s.p.Instances = []gfx.Instance{
		{Mesh: box, Material: mirror, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(3, 3, .1)), Color: w.Vec4(1)},
		{Mesh: box, Transform: mgl32.Translate3D(0, 0, 2), Color: mgl32.Vec4{1, 0, 0, 1}},
	}
	red := s.draw().NRGBAAt(32, 32)
	group := s.r.rt.native.group
	s.p.Instances[1].Color = mgl32.Vec4{0, 0, 1, 1}
	blue := s.draw().NRGBAAt(32, 32)
	t.Logf("reflected red %v blue %v", red, blue)
	if !s.r.HardwareRayQueriesActive() || group == 0 || s.r.rt.native.group != group || int(red.R)-int(red.B) < 80 || int(blue.B)-int(blue.R) < 80 {
		t.Fatal("native mirror reflection or scene reuse failed")
	}
	s.p.Instances[1].Transform = mgl32.Translate3D(10, 0, 2)
	sky := s.draw().NRGBAAt(32, 32)
	if stats := s.r.RayBuildStats(); stats != (RayBuildStats{Reused: 1}) {
		t.Fatalf("transform-only update should reuse the shared cube: %+v", stats)
	}
	if s.r.rt.native.group == group || sky.R < 180 || sky.G < 180 || sky.B < 180 {
		t.Fatalf("stale geometry after transform: %v", sky)
	}
	// Move one instance of the shared BLAS back into the mirror. The
	// retained scene should upload a single placement and restore the pixel.
	scene := NewScene(s.p)
	if drew, err := s.r.RenderScene(scene); err != nil || !drew {
		t.Fatal(drew, err)
	}
	in := scene.Instance(1)
	in.Transform = mgl32.Translate3D(0, 0, 2)
	scene.SetInstance(1, in)
	if drew, err := s.r.RenderScene(scene); err != nil || !drew {
		t.Fatal(drew, err)
	}
	patch := &s.r.rt.delta.placements
	if !s.r.HardwareRayQueriesActive() || s.r.RayInstancesVisited() != 1 || len(patch.dirty) != 1 || len(patch.values) != 1 {
		t.Fatalf("expected one native placement update, visited=%d slots=%v", s.r.RayInstancesVisited(), patch.dirty)
	}
	if got := s.read().NRGBAAt(32, 32); got != blue {
		t.Fatalf("mirror after placement patch: got %v, want %v", got, blue)
	}
	s.p.Environment.RayTracing = false
	s.draw()
	if s.r.rt.native.group != 0 || len(s.r.rt.native.previous) != 0 || s.r.HardwareRayQueriesActive() {
		t.Fatal("native scene retained with tracing disabled")
	}
	s.p.Environment.RayTracing = true
	s.draw()
	if !s.r.HardwareRayQueriesActive() {
		t.Fatal("native scene did not return")
	}
	if err := s.r.DestroyMesh(box); err != nil {
		t.Fatal(err)
	}
	if s.r.rt.native.group != 0 {
		t.Fatal("native scene retained after mesh destruction")
	}
}

func TestNativeRayBuildTimings(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("select a desktop backend")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, HardwareRayQueries: true})
	requireRayDevice(t, s)
	if !s.r.dev.Caps().Features.Has(gfx.FeatureTimestampQuery) {
		t.Skip("timestamp queries")
	}
	p := s.p
	p.Environment.RayTracing = true
	p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{1, 1, 1}, Direction: mgl32.Vec3{1, 0, -1}, Shadows: true}
	m := shapes.SphereMesh(24, 48)
	m.Skin = make([]gfx.Influence, len(m.Vertices)/m.Format.Floats())
	for i := range m.Skin {
		m.Skin[i].Weights[0] = 1
	}
	pal, joints := p.AddPalette(1)
	p.Instances = []gfx.Instance{{Mesh: s.mesh(m), Transform: mgl32.Translate3D(0, 0, -3), Palette: pal, Color: mgl32.Vec4{1, 1, 1, 1}}}
	// Settle uploads and the ray-enabled surface pipelines, then measure
	// a fresh scene through the same capture path as the following refit.
	joints[0] = mgl32.Ident4()
	s.draw()
	s.r.rt.native.releaseScene(s.r)
	for i, want := range []string{"BLAS build", "BLAS refit", ""} {
		p.Frame++
		joints[0] = mgl32.Translate3D(float32(min(1, i))*.2, 0, 0)
		samples, err := s.r.ProfileFrame(p)
		if err != nil {
			t.Fatal(err)
		}
		if !s.r.HardwareRayQueriesActive() {
			t.Fatal("native build inactive", s.r.RayBuildStats())
		}
		var bottom, top, normal int
		for _, v := range samples {
			if v.GPUIntervals == 0 {
				continue
			}
			switch v.Name {
			case "BLAS build", "BLAS refit", "BLAS build and refit", "TLAS build":
				t.Logf("frame %d %s %s", i, v.Name, v.GPU)
				if v.GPU <= 0 || v.GPUIntervals != 1 {
					t.Fatal(v)
				}
				if v.Name == "TLAS build" {
					top++
				} else {
					if v.Name != want {
						t.Fatal(v.Name, want)
					}
					bottom++
				}
			default:
				normal++
			}
		}
		if normal == 0 || want != "" && (bottom != 1 || top != 1) || want == "" && top+bottom != 0 {
			t.Fatal(i, bottom, top, normal, s.r.RayBuildStats())
		}
	}
}

func TestNativeMovingRayHistory(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("select a desktop backend")
	}
	movingRayHistory(t, true)
}

//go:build trogon_rayquery && !rust && !(js && wasm)

package render

import (
	"errors"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"os"
	"testing"
)

func TestNativeRayBatch(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("select a native desktop backend")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, HardwareRayQueries: true})
	requireRayDevice(t, s)
	d, ok := s.r.dev.(gfx.RayPipelineDevice)
	if !ok || !d.SupportsRayPipeline() {
		t.Skip("no dedicated pipeline")
	}
	if _, err := s.r.TraceRays(nil); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("missing scene", err)
	}
	box := s.mesh(shapes.CubeMesh())
	s.p.Environment.RayTracing = true
	s.p.Instances = []gfx.Instance{
		{Mesh: box, Transform: mgl32.Translate3D(0, 0, -8), Color: mgl32.Vec4{1, 1, 1, 1}},
		{Mesh: box, Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}},
	}
	rays := []gfx.TraceRay{{Origin: mgl32.Vec3{.25, 0, 0}, Direction: mgl32.Vec3{0, 0, -1}, Max: 20}, {Direction: mgl32.Vec3{0, 0, 1}, Max: 20}}
	check := func(instance int32, distance float64) {
		t.Helper()
		s.draw()
		hits, err := s.r.TraceRays(rays)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 2 || !hits[0].Hit || hits[0].Instance != instance || math.Abs(float64(hits[0].T)-distance) > 1e-4 || hits[1].Hit || hits[1].Instance != -1 {
			t.Fatalf("unexpected hits %+v", hits)
		}
	}
	check(1, 3)
	s.p.Instances[1].Transform = mgl32.Translate3D(10, 0, -4)
	check(0, 7)
	if _, err := s.r.TraceRays([]gfx.TraceRay{{Max: 1}}); err == nil {
		t.Error("accepted zero direction")
	}
	s.p.Environment.RayTracing = false
	s.draw()
	if s.r.RayPipelineActive() {
		t.Fatal("tracing disabled but scene still active")
	}
	if _, err := s.r.TraceRays(rays); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("stale scene", err)
	}
}

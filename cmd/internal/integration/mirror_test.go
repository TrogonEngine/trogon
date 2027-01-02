package integration

import (
	"errors"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// TestMirroredCubeOnTheGPU draws a turned cube, then the same cube mirrored
// in its own X axis. A cube is symmetric, so the two pictures must match:
// drawn with back faces culled, the mirrored cube would show its inside.
func TestMirroredCubeOnTheGPU(t *testing.T) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if errors.Is(err, gfx.ErrNoAdapter) {
		t.Skipf("no %s adapter: %v", backend, err)
	}
	if err != nil {
		t.Fatal(err)
	}
	r, err := render.New(dev, render.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Close()
		dev.Close()
	})
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	const w, h = 64, 64
	turned := mgl32.Translate3D(0, 0, -6).Mul4(mgl32.HomogRotate3DY(0.6)).Mul4(mgl32.HomogRotate3DX(0.4))
	draw := func(model mgl32.Mat4) []byte {
		p := &gfx.FramePacket{
			Views: []gfx.View{{Width: w, Height: h, View: mgl32.Ident4(),
				Proj: gfx.PerspectiveReverseZ(1, 1, 0.1), Clear: gfx.Color{A: 1}}},
			Sun:       gfx.DirectionalLight{Direction: mgl32.Vec3{-0.3, -1, -0.5}, Color: mgl32.Vec3{1, 1, 1}, Ambient: 0.2},
			Instances: []gfx.Instance{{Mesh: mesh, Transform: model, Color: mgl32.Vec4{0.8, 0.6, 0.4, 1}}},
		}
		// The mirrored pipelines are built in the background: draw until
		// nothing is left out.
		for range 200 {
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if r.Settled(0).Settled {
				break
			}
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		px := make([]byte, w*h*4)
		if err := r.ReadView(0, px); err != nil {
			t.Fatal(err)
		}
		return px
	}
	plain := draw(turned)
	mirrored := draw(turned.Mul4(mgl32.Scale3D(-1, 1, 1)))
	covered, differ := 0, 0
	for i := 0; i < len(plain); i += 4 {
		if plain[i]+plain[i+1]+plain[i+2] > 0 {
			covered++
		}
		for c := range 3 {
			if d := int(plain[i+c]) - int(mirrored[i+c]); d > 8 || d < -8 {
				differ++
				break
			}
		}
	}
	if covered < w*h/10 {
		t.Fatalf("the cube covers %d of %d pixels; the test shows nothing", covered, w*h)
	}
	if differ > covered/50 {
		t.Errorf("%d of %d covered pixels differ between the cube and its mirror image", differ, covered)
	}
}

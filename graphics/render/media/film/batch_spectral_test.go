package film

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The same paths bring the same light, however many shutter samples share
// them, and none of it is negative.
func checkFilmSpectral(t *testing.T, s Sequence, r *render.Renderer, base *gfx.FramePacket) {
	t.Helper()
	p := *base
	p.GPUEmitters, p.Lights, p.Palettes, p.Joints = nil, nil, nil, nil
	p.Sun = gfx.DirectionalLight{}
	quad, err := r.CreateMesh(shapes.QuadMesh())
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	glow, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Emissive: mgl32.Vec3{20, 20, 20}}})
	if err != nil {
		t.Fatal(err)
	}
	wall := mgl32.Translate3D(0, 0, -4).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(4, 1, 4))
	p.Instances = []gfx.Instance{
		{Mesh: quad, MotionID: 1, Color: white, Transform: wall},
		{Mesh: base.Instances[0].Mesh, MotionID: 2, Color: white, Material: glow, Transform: mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(.2, .2, .2))},
	}
	s.Tracks = nil
	light := func(samples, subframes int) (sum float64) {
		f, _, err := s.capture(t.Context(), r, &p, Job{Spectral: true, Samples: samples, Subframes: subframes, Bounces: 2}, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range f.Pixels {
			for _, v := range q.Indirect {
				if v < 0 {
					t.Fatal("negative light", q.Indirect)
				}
				sum += float64(v)
			}
		}
		return sum
	}
	want, got := light(512, 1), light(16, 32)
	t.Log("one shutter sample", want, "32 of them", got)
	if want == 0 || math.Abs(got/want-1) > .06 {
		t.Errorf("32 shutter samples bring %v, one with as many paths %v", got, want)
	}
}

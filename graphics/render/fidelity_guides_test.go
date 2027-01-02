//go:build !nullbackend

package render

import (
	"encoding/binary"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/gpu/fsr3"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Run production raster and conversion passes up to the native dispatch.
// The test presents the current input. No vendor library is needed.
type guideProbe struct{}

func (guideProbe) Reconstruct(*fsr3.Frame, [3]uint64, [16]float32, [16]float32) error {
	panic("unexpected vendor dispatch")
}
func (guideProbe) Call(*fsr3.Frame) error { panic("unexpected vendor dispatch") }
func (guideProbe) Close() error           { return nil }

func guideStage(t *testing.T, w, h int) *stage {
	t.Helper()
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if testing.Short() || !backend.DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, w, h, Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true})
	s.p.Environment.RayTracing = true
	r := s.r
	probe := guideProbe{}
	p := &fidelityProvider{r: r, backend: backend, views: make(map[int]*fidelityView), linear: true, lib: probe, reconstruction: probe}
	if err := p.install(TemporalAdapter{Name: "RR guide test", Backend: backend}); err != nil {
		t.Fatal(err)
	}
	r.adapter.Upscale = func(c *gfx.CommandList, d TemporalDispatch) error {
		if err := p.prepareImages(c, d); err != nil {
			return err
		}
		return p.draw(c, d, 0, d.Output, d.InputGroup)
	}
	return s
}

func readGuide(t *testing.T, r *Renderer, id gfx.TextureID, w, h uint32) []mgl32.Vec4 {
	t.Helper()
	data := make([]byte, w*h*8)
	if err := r.dev.ReadTextureRegion(id, w, h, data); err != nil {
		t.Fatal(err)
	}
	pixels := make([]mgl32.Vec4, w*h)
	for i := range pixels {
		for j := range 4 {
			pixels[i][j] = halfFloat(binary.LittleEndian.Uint16(data[i*8+j*2:]))
		}
	}
	return pixels
}

// The camera walks a metre a frame and its floating origin jumps now and then.
func TestSteadyOrigin(t *testing.T) {
	var s steadyOrigin
	turn := mgl32.HomogRotate3DY(.3)
	at := func(x, origin float64) *gfx.View {
		return &gfx.View{View: turn.Mul4(mgl32.Translate3D(float32(origin-x), 0, 0)), Lens: gfx.Lens{Origin: [3]float64{origin, 0, 0}}}
	}
	const start = 1e7
	last, _ := s.view(at(start, start), true)
	steps := 0
	for i := 1; i <= 2500; i++ {
		x := start + float64(i)
		origin := x // it follows the camera, then rests for a while
		if i%100 > 50 {
			origin = start + float64(i/100*100+50)
		}
		m, moved := s.view(at(x, origin), false)
		if d := m.Mul4(last.Inv()).Sub(turn.Mul4(mgl32.Translate3D(-1, 0, 0)).Mul4(turn.Inv())); moved {
			steps++
		} else if !d.ApproxFuncEqual(mgl32.Mat4{}, func(a, b float32) bool { return mgl32.Abs(a-b) < .001 }) {
			t.Fatalf("frame %d: the camera did not move by one metre: %v", i, d)
		}
		last = m
	}
	if steps != 2 {
		t.Fatalf("%d new origins in 2500 m, want 2", steps)
	}
	if m, _ := s.view(at(3, 0), true); m != at(3, 0).View {
		t.Fatal("a cut kept the old origin")
	}
}

func TestReconstructionOrigin(t *testing.T) {
	s := guideStage(t, 64, 64)
	v := &s.p.Views[0]
	for i := range 4 {
		v.Lens.Origin[0] = float64(i) * 4
		v.View = mgl32.Translate3D(float32(i)*4, 0, 0)
		s.p.Frame++
		s.draw()
		if s.r.frame.TemporalWeight == 0 != (i == 0) {
			t.Fatal("the history has not followed the origin")
		}
		if m := s.r.fidelity.views[0].view; m != mgl32.Ident4() {
			t.Fatalf("frame %d: a still camera is sent as %v", i, mgl32.Mat4(m))
		}
	}
}

func TestStackedGuides(t *testing.T) {
	const w, h = 96, 64
	s := guideStage(t, w, h)
	p := s.p
	quad := s.mesh(shapes.QuadMesh())
	white := mgl32.Vec4{1, 1, 1, 1}
	plane := func(id uint64, color mgl32.Vec4, z, rough float32) gfx.Instance {
		desc := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: color, Roughness: rough}}
		if color[3] < 1 {
			desc.Alpha = gfx.AlphaBlend
		} else {
			desc.Params.Emissive = mgl32.Vec3{8, 8, 8}
		}
		mat, err := s.r.CreateMaterial(&desc)
		if err != nil {
			t.Fatal(err)
		}
		return gfx.Instance{MotionID: id, Mesh: quad, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.HomogRotate3DX(1.57079633))}
	}
	p.Instances = []gfx.Instance{
		plane(1, mgl32.Vec4{1, 0, 0, 1}, -4, .2),
		plane(2, mgl32.Vec4{0, 1, 0, .5}, -3, .6),
		plane(3, mgl32.Vec4{0, 0, 1, .5}, -2, .9),
	}
	p.Instances[0].Transform = p.Instances[0].Transform.Mul4(mgl32.Scale3D(5, 5, 5))
	for range 3 {
		p.Frame++
		s.draw()
	}
	var worst float32
	for step := range 10 {
		p.Frame++
		p.Instances[1].Transform[12] = float32(step-4) * .35
		p.Instances[2].Transform[12] = float32(5-step) * .37
		if step == 6 {
			p.Instances[2].Transform[14] = -3.5
		}
		if step == 7 {
			p.Instances[2].Transform[14] = -6
		}
		s.draw()
		v := s.r.fidelity.views[0]
		pixel := int(v.f.Width*(v.f.Height/2) + v.f.Width/2)
		sample := func(k int) mgl32.Vec4 { return readGuide(t, s.r, v.images[4+k], v.f.Width, v.f.Height)[pixel] }
		diffuse, spec, normal := sample(0), sample(1), sample(2)
		want := mgl32.Vec4{1, 0, 0, .2}
		order := [2]int{1, 2}
		if step >= 6 {
			order = [2]int{2, 1}
		}
		for _, j := range order {
			in := p.Instances[j]
			if mgl32.Abs(in.Transform[12]) >= 1 || in.Transform[14] < -4 {
				continue
			}
			layer := mgl32.Vec4{0, 1, 0, .6}
			if j == 2 {
				layer = mgl32.Vec4{0, 0, 1, .9}
			}
			want = want.Add(layer.Sub(want).Mul(32. / 63))
		}
		actual := mgl32.Vec4{diffuse[0], diffuse[1], diffuse[2], normal[3]}
		err := actual.Sub(want).Len()
		worst = max(worst, err)
		t.Logf("step %d guide %.3f expected %.3f", step, actual, want)
		if !(err < .035 && normal[2] > .99 && mgl32.Abs(spec[1]-.04) < .005) {
			t.Fatal("stacked guides", step, diffuse, spec, normal)
		}
	}
	t.Logf("maximum guide residual %.6f", worst)
}

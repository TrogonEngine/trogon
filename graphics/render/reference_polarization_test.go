package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestWaterPolarizer(t *testing.T) {
	s := lensStage(t, 5, 5)
	p := s.p
	p.Sun.Color = mgl32.Vec3{}
	white := mgl32.Vec4{1, 1, 1, 1}
	const ior = 1.333
	quad := s.mesh(shapes.QuadMesh())
	water := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: ior, Optics: gfx.MaterialOptics{SolidGlass: true}})
	lamp := p.Instances[0]
	lamp.Material = s.surface(gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3()})
	p.Instances = []gfx.Instance{{Mesh: quad, Color: white, Material: water}, lamp}
	job := ReferenceSettings{Centred: true, Samples: 128, Bounces: 2, Seed: 5}
	trace := func() float64 {
		p.Frame++
		f, err := s.r.TraceReference(t.Context(), p, job)
		if err != nil {
			t.Fatal(err)
		}
		return float64(f.Pixels[12].Indirect[0])
	}
	position := mgl32.Vec3{0, 0, -2}
	for _, angle := range []float64{math.Pi / 6, math.Atan(ior), math.Pi * 4 / 9} {
		ci, si := math.Cos(angle), math.Sin(angle)
		ct := math.Sqrt(1 - si*si/(ior*ior))
		rs := math.Pow((ci-ior*ct)/(ci+ior*ct), 2)
		rp := math.Pow((ior*ci-ct)/(ior*ci+ct), 2)
		// The centre sample lies on the two triangles' common edge.
		p.Instances[0].Transform = mgl32.Translate3D(0, 0, -2).Mul4(mgl32.HomogRotate3DX(float32(math.Pi/2 - angle)))
		for _, through := range []bool{false, true} {
			a, b := rs, rp
			direction := mgl32.Vec3{0, float32(2 * ci * si), float32(2*ci*ci - 1)}
			if through {
				a, b = (1-rs)/(ior*ior), (1-rp)/(ior*ior)
				direction = mgl32.Vec3{0, float32(si * (ci/ior - ct)), float32(ci*(ci/ior-ct) - 1/ior)}
			}
			light := position.Add(direction.Mul(1.4))
			p.Instances[1].Transform = mgl32.Translate3D(light[0], light[1], light[2]).Mul4(mgl32.Scale3D(.08, .08, .08))
			job.Polarizer = nil
			job.Polarized = true
			bare := trace()
			if math.Abs(bare-(a+b)*.5) > .00015 {
				job.Polarized = false
				t.Fatal("unfiltered", angle, through, bare, (a+b)*.5, "scalar", trace(), "emitter", light)
			}
			var measured [4]float64
			for j, theta := range []float64{0, math.Pi / 6, math.Pi / 4, math.Pi / 2} {
				phi := float32(theta)
				job.Polarizer = &phi
				measured[j] = trace()
				want := .5 * (a*math.Pow(math.Cos(theta), 2) + b*math.Pow(math.Sin(theta), 2))
				if math.Abs(measured[j]-want) > .00015 {
					t.Fatal("filter", angle, through, theta, measured[j], want)
				}
			}
			if math.Abs(measured[0]+measured[3]-bare) > .0002 {
				t.Fatal("orthogonal filters")
			}
			t.Logf("incidence %.2f° transmitted %t unfiltered %.6f filters %.6f", angle*180/math.Pi, through, bare, measured)
		}
	}
}

func TestPolarizedSlab(t *testing.T) {
	// Two parallel interfaces. The first polarizes natural light, so
	// averaging the separate s and p products differs from squaring
	// their scalar average.
	s := lensStage(t, 5, 5)
	p := s.p
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Sun.Color = mgl32.Vec3{}
	slab := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true}})
	cube := p.Instances[0].Mesh
	p.Instances = []gfx.Instance{
		{Mesh: cube, Material: slab, Color: white, Transform: mgl32.Translate3D(0, 0, -2).Mul4(mgl32.HomogRotate3DX(math.Pi / 3)).Mul4(mgl32.Scale3D(2, 2, .025))},
		{Mesh: cube, Material: s.surface(gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3()}), Color: white, Transform: mgl32.Translate3D(0, 0, -5).Mul4(mgl32.Scale3D(5, 5, .005))},
	}
	job := ReferenceSettings{Centred: true, Polarized: true, Spectral: true, Samples: 512, Bounces: 3, Seed: 114}
	ct := math.Sqrt(1 - .75/2.25)
	ts := 1 - math.Pow((.5-1.5*ct)/(.5+1.5*ct), 2)
	tp := 1 - math.Pow((.75-ct)/(.75+ct), 2)
	f, err := s.r.TraceReference(t.Context(), p, job)
	if err != nil {
		t.Fatal(err)
	}
	got := float64(f.Pixels[12].Indirect[0])
	want := .5 * (ts*ts + tp*tp)
	t.Logf("slab %.6f polarized %.6f scalar %.6f", got, want, .25*(ts+tp)*(ts+tp))
	if math.Abs(got-want) > .001 {
		t.Fatal("lost polarization")
	}
}

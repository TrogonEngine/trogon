package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPortalOptics(t *testing.T) {
	const n = 80
	s := causticStage(t, n, n, Config{})
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	p.Views[0].Proj = gfx.PerspectiveReverseZ(.8, 1, .05)
	look := func(angle float64) {
		eye := mgl32.Vec3{2 * float32(math.Sin(angle)), 0, 2 * float32(math.Cos(angle))}
		p.Views[0].View = mgl32.LookAtV(eye, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
	}
	lamp := matte(0)
	lamp.Emissive = mgl32.Vec3{1, 0, 0}
	s.put(shapes.CubeMesh(), lamp, mgl32.Vec3{0, 0, 3}, mgl32.Vec3{24, 16, .01})
	q := gfx.Portal{Transform: mgl32.Ident4(), Size: mgl32.Vec2{12, 12}, Depth: 2, Fresnel: .2, Fallback: mgl32.Vec3{0, 0, .5}}
	read := func(traced bool) []mgl32.Vec3 {
		t.Helper()
		if !traced {
			return s.settle(3)
		}
		f := captureCaustics(t, s, ReferenceSettings{Samples: 16, Bounces: 1, Scene: true, ResetHistory: true})
		px := make([]mgl32.Vec3, len(f.Pixels))
		for i := range px {
			px[i] = f.Pixels[i].Beauty()
		}
		return px
	}
	p.Portals = []gfx.Portal{q}
	for _, angle := range []float64{0, 1.15} {
		look(angle)
		share := float32(.2 + .8*math.Pow(1-math.Cos(angle), 5))
		want := mgl32.Vec3{share, 0, .5 * (1 - share)}
		for _, trace := range []bool{false, true} {
			c := around(read(trace), n*n/2+n/2, n, 1)
			t.Logf("traced %v tilt %.2f want %v got %v", trace, angle, want, c)
			if !(c.Sub(want).Len() < .022) {
				t.Error("incorrect Fresnel blend")
			}
		}
	}
	look(0)
	normal, err := s.r.UploadTexture(&gfx.TextureData{Label: "tilt", Format: gfx.FormatRGBA8Unorm, Width: 1, Height: 1, Mips: [][]byte{{255, 128, 255, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	q.Fresnel = 0
	q.Fallback = mgl32.Vec3{}
	q.Normal = normal
	// A second mirror turns the reflected ray by 90 degrees towards
	// a narrow vertical stripe. Measure its centroid and RMS width.
	turn := gfx.Portal{Transform: mgl32.Translate3D(0, 0, 3).Mul4(mgl32.HomogRotate3DY(3 * math.Pi / 4)), Size: mgl32.Vec2{7.5, 6}, Depth: 2}
	p.Portals = []gfx.Portal{q, turn}
	p.Instances[0].Transform = mgl32.Translate3D(7, 0, 3).Mul4(mgl32.Scale3D(.01, 8, .24))
	profile := func(trace bool) (float64, float64) {
		t.Helper()
		var m, x, x2 float64
		for i, c := range read(trace) {
			if i/n < n/4 || i/n >= 3*n/4 {
				continue
			}
			a := float64(i%n) + .5 - n/2
			w := float64(c[0])
			m += w
			x += w * a
			x2 += w * a * a
		}
		if !(m > 10) {
			t.Fatal("missing reflected stripe", trace, m)
		}
		return x / m, math.Sqrt(max(0, x2/m-x*x/(m*m)))
	}
	var shift, width [2]float64
	for i, trace := range []bool{false, true} {
		p.Portals[0] = q
		center, sharp := profile(trace)
		p.Portals[0].Distortion = .2
		tilted, _ := profile(trace)
		p.Portals[0].Roughness = .36
		soft, spread := profile(trace)
		shift[i], width[i] = tilted-center, spread
		t.Logf("traced %v centre %.3f tilt %.3f blurred %.3f width %.3f -> %.3f", trace, center, tilted, soft, sharp, spread)
		if !(math.Abs(center) < 1 && math.Abs(tilted-center) > 5 && math.Abs(soft-tilted) < 2 && spread > sharp+1) {
			t.Error("mirror distortion or blur")
		}
	}
	if math.Abs(shift[0]-shift[1]) > 1.5 || math.Abs(width[0]-width[1]) > 2 {
		t.Error("raster and traced optics diverge", shift, width)
	}
}

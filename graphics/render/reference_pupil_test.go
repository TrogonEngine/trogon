package render

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestAsphericIntercept(t *testing.T) {
	for _, radius := range []float32{0, 60, -60} {
		s := LensSurface{ClearRadius: 18, Radius: radius, Index: 1.5}
		for _, k := range []float32{0, -1.25, .4} {
			s.Conic = k
			if k != 0 {
				s.Aspheric = [3]float32{2e-5, -1.2e-8, 5e-12}
			}
			for i := -12; i <= 12; i++ {
				p := mgl64.Vec3{float64(i), 1, 0}
				d := mgl64.Vec3{.12, -.07, 1}.Normalize()
				h, n, ok := s.intersect(10, p, d)
				if !ok {
					t.Fatal(radius, k, i)
				}
				// Independent bisection using the implicit conic equation.
				errAt := func(q mgl64.Vec3) float64 {
					rr := q[0]*q[0] + q[1]*q[1]
					y := q[2] - 10 - rr*rr*(float64(s.Aspheric[0])+rr*(float64(s.Aspheric[1])+rr*float64(s.Aspheric[2])))
					if radius == 0 {
						return y
					}
					return y - (rr+(1+float64(k))*y*y)/(2*float64(radius))
				}
				a, b := 0., 20.
				for range 60 {
					m := (a + b) / 2
					if errAt(p.Add(d.Mul(m))) > 0 {
						b = m
					} else {
						a = m
					}
				}
				if h.Sub(p.Add(d.Mul(a))).Len() > 2e-8 {
					t.Fatal(h, a)
				}
				for j := range 2 {
					var delta mgl64.Vec3
					delta[j] = .00001
					slope := -(errAt(h.Add(delta)) - errAt(h.Sub(delta))) / .00002
					dz := mgl64.Vec3{0, 0, .00001}
					slope /= (errAt(h.Add(dz)) - errAt(h.Sub(dz))) / .00002
					if math.Abs(slope+n[j]/n[2]) > 1e-7 {
						t.Fatal(slope, n)
					}
				}
			}
		}
	}
	c := ReferenceSettings{Lens: Doublet()}
	v := gfx.View{Lens: gfx.Lens{FStop: 2, FocusDistance: 1}}
	c.Lens[1].Conic = 100
	if _, err := c.lensTable(v); err == nil {
		t.Fatal("nonreal sag")
	}
	c.Lens[1].Conic = 0
	c.Lens[1].Aspheric[1] = -1e-5
	if _, err := c.lensTable(v); err == nil {
		t.Fatal("crossing asphere")
	}
}

func pupilNumber(b []byte, i int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:])))
}

func TestPupilDensity(t *testing.T) {
	c := ReferenceSettings{SamplePupil: true, Lens: Doublet()}
	v := gfx.View{Width: 96, Height: 64}
	cam := StandardCamera()
	cam.Aperture = 1.25
	cam.Iris = gfx.Iris{Blades: 7, Rotation: .6, Squeeze: 1.1, CatEye: .15}
	rng := rand.New(rand.NewPCG(17, 31))
	for _, focus := range []float32{.21, 3} {
		cam.Focus = focus
		if err := cam.Apply(&v, 24, nil); err != nil {
			t.Fatal(err)
		}
		b, err := c.lensTable(v)
		if err != nil {
			t.Fatal(err)
		}
		gap, gate, radius := pupilNumber(b, 1), pupilNumber(b, 2), pupilNumber(b, 3)
		start := int(binary.LittleEndian.Uint32(b[20:]))
		field := mgl64.Vec2{1./pupilCols - 1, 1./pupilRows - 1}
		film := mgl64.Vec2{field[0] / float64(v.Proj[0]), -field[1] / float64(v.Proj[5])}.Mul(gate)
		var flat, weighted float64
		for i := range pupilBins {
			a := 0.
			if i > 0 {
				a = pupilNumber(b, start+i-1)
			}
			mass := pupilNumber(b, start+i) - a
			if mass < .124/pupilBins {
				t.Fatal("support", i, mass)
			}
			for range 64 {
				stop := pupilPoint(cam.Iris, field, (float64(i%16)+rng.Float64())/16, (float64(i/16)+rng.Float64())/16, radius)
				if c.pupilGain(film, stop, gap, 0, lensStop{}) > 0 {
					flat += 1. / (64 * pupilBins)
					weighted += mass / 64
				}
			}
		}
		t.Logf("focus %.2f m, corner acceptance %.4f -> %.4f", focus, flat, weighted)
		if weighted < flat+.10 || pupilNumber(b, start+255) != 1 {
			t.Fatal("ineffective pupil table")
		}
	}
}

func lensStage(t *testing.T, w, h int) *stage {
	t.Helper()
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, w, h, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, 0, -2).Mul4(mgl32.Scale3D(12, 12, .01)), Color: mgl32.Vec4{1, 1, 1, 1}}}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{1, 1, 1}}
	return s
}

func TestPupilExposure(t *testing.T) {
	const w, h = 72, 48
	s := lensStage(t, w, h)
	camera := StandardCamera()
	camera.Aperture = 1.25
	if err := camera.Apply(&s.p.Views[0], 24, nil); err != nil {
		t.Fatal(err)
	}
	c := ReferenceSettings{Lens: Doublet(), Bounces: 1, Seed: 19, Mattes: true}
	trace := func(n int, pilot bool, seed uint32) *ReferenceFrame {
		c.Samples, c.SamplePupil, c.Seed = n, pilot, seed
		frame, err := s.r.TraceReference(t.Context(), s.p, c)
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	for _, asphere := range []bool{false, true} {
		if asphere {
			c.Lens[1].Conic = -1.3
			c.Lens[1].Aspheric = [3]float32{1.6e-5, -1e-8, 2e-12}
		}
		ref := trace(256, false, 333)
		var rms [2]float64
		for j := range 2 {
			var want, got, mattes, hits [2]float64
			for seed := range 3 {
				frame := trace(16, j == 1, uint32(seed+5))
				for i, p := range frame.Pixels {
					dx, dy := max(i%w-w/2, w/2-i%w), max(i/w-h/2, h/2-i/w)
					k := 0
					if dx > w/4 && dy > h/4 {
						k = 1
					} else if dx > w/8 || dy > h/8 {
						continue
					}
					x, y := float64(p.Direct[0]), float64(ref.Pixels[i].Direct[0])
					got[k] += x
					want[k] += y
					if k == 1 {
						rms[j] += (x - y) * (x - y)
					}
					if list := frame.Coverage[i]; len(list) > 0 {
						hits[k] += float64(list[0].Weight)
					}
					if list := ref.Coverage[i]; len(list) > 0 {
						mattes[k] += float64(list[0].Weight)
					}
				}
			}
			t.Logf("asphere %t, pupil %t centre %.5f edge %.5f matte %.5f", asphere, j == 1, got[0]/want[0], got[1]/want[1], hits[1]/mattes[1])
			for k := range 2 {
				if !(want[k] > 0 && math.Abs(got[k]/want[k]-1) < .025 && math.Abs(hits[k]/mattes[k]-1) < .025) {
					t.Fatal("pupil exposure")
				}
			}
		}
		t.Logf("corner RMS ratio %.5f", math.Sqrt(rms[1]/rms[0]))
		if rms[1] >= .85*rms[0] {
			t.Fatal("pupil variance")
		}
	}
}

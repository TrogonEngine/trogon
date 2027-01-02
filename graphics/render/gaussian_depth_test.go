package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func splatOrtho() mgl32.Mat4 {
	return mgl32.Mat4{0: 1, 5: 1, 10: 1 / 9.9, 14: 10 / 9.9, 15: 1}
}

func TestGaussianWall(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 160
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p := s.p
	p.Views[0].Proj = splatOrtho()
	p.Instances = []gfx.Instance{{Mesh: s.mesh(plate()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{0, 0, 0, 1})}}
	const angle = -.38
	const tilt = .31
	g := Gaussian{Position: mgl32.Vec3{0, 0, -3}, Scale: mgl32.Vec3{.6, .19, .14}, Color: mgl32.Vec4{1, 0, 0, .86}, Rotation: mgl32.QuatRotate(angle, mgl32.Vec3{0, 1, 0})}
	wall := func(z float32) []mgl32.Vec3 {
		p.Frame++
		p.Instances[0].Transform = mgl32.Translate3D(0, 0, -z).Mul4(mgl32.HomogRotate3DY(tilt)).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(6, 1, 6))
		s.finish()
		return s.hdr()
	}
	for _, packed := range []bool{false, true} {
		p.Billboards = nil
		if packed {
			data, err := EncodeCompressedPLY([]Gaussian{g})
			if err != nil {
				t.Fatal(err)
			}
			id, err := s.r.AppendCompressedPLY(p, data)
			if err != nil {
				t.Fatal(err)
			}
			defer s.r.DestroyTexture(id)
		} else if err := AppendGaussians(p, []Gaussian{g}); err != nil {
			t.Fatal(err)
		}
		baseline := wall(6)
		b := p.Billboards[0]
		// Independent conditional distribution from the x/z covariance.
		u, v := b.Right.Mul(b.HalfSize[0]), b.Right.Cross(b.Up).Mul(b.GaussianDepth)
		xx := float64(u[0]*u[0] + v[0]*v[0])
		xd := -float64(u[0]*u[2] + v[0]*v[2])
		dd := float64(u[2]*u[2] + v[2]*v[2])
		sigma := math.Sqrt(dd - xd*xd/xx)
		var worst, prior, jump float64
		for j := range 21 {
			distance := 2.5 + float64(j)*.05
			image := wall(float32(distance))
			var total float64
			for i := range side {
				x := 2*(float64(i)+.5)/side - 1
				ref := baseline[(side/2)*side+i][0]
				if ref < .1 {
					t.Fatal("incomplete reference", i, ref)
				}
				ratio := float64(image[(side/2)*side+i][0] / ref)
				want := .5 * math.Erfc((3+xd*x/xx-distance-x*math.Tan(tilt))/(sigma*math.Sqrt2))
				worst = max(worst, math.Abs(ratio-want))
				total += ratio / side
			}
			if j > 0 {
				jump = max(jump, math.Abs(total-prior))
			}
			prior = total
		}
		t.Logf("packed %t, max coverage error %.5f, largest mean step %.5f", packed, worst, jump)
		if !(worst < .015 && jump < .06) {
			t.Fatal("splat wall clipping")
		}
	}
}

func TestGaussianFlyThrough(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 97
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p := s.p
	g := Gaussian{Scale: mgl32.Vec3{.67, .4, .42}, Color: mgl32.Vec4{1, 0, 0, .9}}
	if err := AppendGaussians(p, []Gaussian{g}); err != nil {
		t.Fatal(err)
	}
	var worst, step, last float64
	for i := -30; i <= 30; i++ {
		z := float64(i) * .05
		p.Views[0].View = mgl32.Translate3D(0, 0, float32(z))
		p.Frame++
		s.finish()
		image := s.hdr()
		for j, c := range image {
			if !finite(c[:]...) || c[0] > .901 {
				t.Fatal("invalid coverage", z, j, c)
			}
		}
		got := float64(image[len(image)/2][0])
		want := .9 * .5 * math.Erfc((z+.1)/(.42*math.Sqrt2))
		worst = max(worst, math.Abs(got-want))
		if i > -30 {
			step = max(step, math.Abs(got-last))
		}
		last = got
		if i%10 == 0 {
			t.Logf("z %.2f got %.4f want %.4f", z, got, want)
		}
	}
	if worst > .002 || step > .05 {
		t.Fatal("near crossing", worst, step)
	}
}

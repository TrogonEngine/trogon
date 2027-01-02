package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestGaussianMirror(t *testing.T) {
	const side = 160
	s := causticStage(t, side, side, Config{HardwareRayQueries: true})
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	p.Views[0].View = mgl32.Ident4()
	p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	white := mgl32.Vec4{1, 1, 1, 1}
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}, mgl32.Vec3{-1.2, 0, -4}, mgl32.Vec3{1.2, 3, .1})
	// Keep the direct control over a non-reflecting backdrop.
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{1.2, 0, -4}, mgl32.Vec3{1.2, 3, .1})
	splat := func(z, d, sign float32, c mgl32.Vec3) Gaussian {
		x := d / p.Views[0].Proj[0]
		return Gaussian{Position: mgl32.Vec3{.5 * sign * x, 0, z}, Scale: mgl32.Vec3{.22 * x, .22 * x, .02 * d}, Color: c.Vec4(.5)}
	}
	red, blue := mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 0, 1}
	for _, packed := range []bool{false, true} {
		p.Billboards, p.GaussianSH = nil, nil
		cloud := []Gaussian{splat(2.5, 10.3, -1, blue), splat(1, 8.8, -1, red), splat(-2, 2, 1, red), splat(-3, 3, 1, blue)}
		for j := range 18 {
			g := cloud[0]
			g.Position[0] = float32(20 + j)
			cloud = append(cloud, g)
		}
		if packed {
			data, err := EncodeCompressedPLY(cloud)
			if err != nil {
				t.Fatal(err)
			}
			id, err := s.r.AppendCompressedPLY(p, data)
			if err != nil {
				t.Fatal(err)
			}
			defer s.r.DestroyTexture(id)
		} else if err := AppendGaussians(p, cloud); err != nil {
			t.Fatal(err)
		}
		read := func() mgl32.Vec3 {
			image := s.settle(2)
			direct, mirror := around(image, 80*side+120, side, 1), around(image, 80*side+40, side, 1)
			t.Logf("packed %t native %t, direct %.4f reflected %.4f", packed, s.r.rt.native.active, direct, mirror)
			if !s.r.views[0].rtOn || s.r.frame.RaySplats == 0 {
				t.Fatal("no splat tree")
			}
			if direct.Sub(mgl32.Vec3{.5, 0, .25}).Len() > .04 {
				t.Fatal("direct control", direct)
			}
			return mirror
		}
		if got := read(); !(got.Sub(mgl32.Vec3{.5, 0, .25}).Len() < .04) {
			t.Fatal("reflection layers", got)
		}
		p.Billboards = append(p.Billboards[:1], p.Billboards[2:]...)
		if got := read(); !(got.Sub(mgl32.Vec3{0, 0, .5}).Len() < .04) {
			t.Fatal("stale reflection", got)
		}
	}
	// Directional colour has opposite signs on a bounce and a direct ray.
	p.Billboards = nil
	g := splat(1, 8.8, -1, mgl32.Vec3{1, 1, 1})
	g.Color[3] = 1
	g.SH = []mgl32.Vec3{{}, {}, {1, 0, -1}, {}}
	data, err := EncodeCompressedPLY([]Gaussian{g})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.r.AppendCompressedPLY(p, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyTexture(id)
	reflected := around(s.settle(2), 80*side+40, side, 1)
	t.Logf("reflected SH %.4f", reflected)
	if !(reflected[0] > .78 && reflected[2] < .02 && reflected[1] > .17 && reflected[1] < .25) {
		t.Fatal("reflected lobe")
	}
	p.Billboards = nil
	if got := around(s.settle(2), 80*side+40, side, 1); got.Len() > .005 || s.r.frame.RaySplats != 0 {
		t.Fatal("stale cloud", got)
	}
}

func TestGaussianShadow(t *testing.T) {
	const side = 192
	s := causticStage(t, side, side, Config{HardwareRayQueries: true})
	p := s.p
	s.looksDown(4)
	s.put(shapes.QuadMesh(), matte(.9), mgl32.Vec3{}, mgl32.Vec3{4, 1, 4})
	p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{1, 1, 1}, Direction: mgl32.Vec3{1, -1, 0}, Shadows: true, Angle: -1}
	clear := s.settle(3)
	const sigma = .28
	for _, packed := range []bool{false, true} {
		for _, z := range []float32{-.42, 0, .42} {
			p.Billboards = nil
			cloud := []Gaussian{{Position: mgl32.Vec3{-1.4, 1.4, z}, Scale: mgl32.Vec3{sigma, sigma, sigma}, Color: mgl32.Vec4{1, 1, 1, .72}}}
			if packed {
				data, err := EncodeCompressedPLY(cloud)
				if err != nil {
					t.Fatal(err)
				}
				id, err := s.r.AppendCompressedPLY(p, data)
				if err != nil {
					t.Fatal(err)
				}
				defer s.r.DestroyTexture(id)
			} else if err := AppendGaussians(p, cloud); err != nil {
				t.Fatal(err)
			}
			image := s.settle(2)
			step := float64(8/p.Views[0].Proj[5]) / side
			var errSum, peak, width, refWidth float64
			for row := range side {
				offset := (float64(row)+.5-side/2)*step - float64(z)
				at := row*side + side/2
				if clear[at][0] < .05 {
					t.Fatal("missing receiver", row)
				}
				got := 1 - float64(image[at][0]/clear[at][0])
				// Integrate along the sun ray with 1024 steps over 10 sigma.
				want := 0.0
				for j := range 1024 {
					d := (float64(j)+.5)*10/1024 - 5
					want += math.Exp(-.5 * (d*d + offset*offset/(sigma*sigma)))
				}
				want *= .72 * 10 / 1024 / math.Sqrt(2*math.Pi)
				peak = max(peak, got)
				errSum += math.Abs(got - want)
				if got > .36 {
					width += step
				}
				if want > .36 {
					refWidth += step
				}
			}
			t.Logf("packed %t z %.2f peak %.4f half-maximum width %.4f/%.4f m MAE %.5f", packed, z, peak, width, refWidth, errSum/side)
			if !(math.Abs(peak-.72) < .06 && math.Abs(width-refWidth) < .065 && errSum/side < .025) {
				t.Fatal("splat occlusion")
			}
		}
	}
}

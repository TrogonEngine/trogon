package marine

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestWavePlane(t *testing.T) {
	p := Waterplane{HalfLength: 1.35, HalfBeam: .48}
	sample := func(x, z float32) (float32, bool) { return .18 + .071*x - .104*z, true }
	center := vec{2, -.41, -3}
	y, _ := sample(center[0], center[2])
	for i := range 24 {
		m, ok := p.Pose(center, float32(i)*math.Pi/12, 0, sample)
		if !ok || m.Col(3).Vec3().Sub(vec{center[0], y, center[2]}).Len() > 1e-5 || m.Col(1).Vec3().Sub(vec{-.071, 1, .104}.Normalize()).Len() > 1e-5 || mgl32.Abs(m.Mat3().Det()-1) > 1e-5 {
			t.Fatal(i, m)
		}
	}
	for _, invalid := range []func(float32, float32) (float32, bool){nil, func(x, z float32) (float32, bool) { return 4, x < 2 }, func(x, z float32) (float32, bool) { return float32(math.NaN()), true }} {
		m, ok := p.Pose(center, .75, 0, invalid)
		if ok || m.Col(3).Vec3() != center || m.Col(1).Vec3() != (vec{0, 1, 0}) {
			t.Fatal("unstable fallback", m)
		}
	}
}

func TestMooringCatenary(t *testing.T) {
	var path, reverse [97]vec
	a := vec{1, .8, -2}
	for _, b := range []vec{{4, .4, -4}, {2, 3, 1}, {1, .8, -2}, {1, 2.8, -2}, {2, 2.4, -2.03}} {
		for _, slack := range []float32{-.3, 0, .08, .86} {
			chord := b.Sub(a).Len()
			length := chord + slack
			Catenary(path[:], a, b, length)
			Catenary(reverse[:], b, a, length)
			if path[0] != a || path[96] != b {
				t.Fatal("unattached ends")
			}
			var measured float32
			for i, v := range path {
				if !(v.Sub(reverse[96-i]).Len() < 1e-5) {
					t.Fatal("asymmetric", i, v, b, slack)
				}
				if i == 0 {
					continue
				}
				step := v.Sub(path[i-1]).Len()
				measured += step
				if !(step <= max(chord, length)/96+.00001) {
					t.Fatal("line stretched", step)
				}
				if slack <= 0 && v.Sub(a.Add(b.Sub(a).Mul(float32(i)/96))).Len() > 1e-5 {
					t.Fatal("taut line sagged")
				}
			}
			if (a[0] != b[0] || a[2] != b[2]) && mgl32.Abs(measured-max(chord, length)) > .0006 {
				t.Fatal("length drift", measured, chord, length)
			}
		}
	}
}

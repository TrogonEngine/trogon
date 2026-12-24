package gfx

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func ballVolume(t *testing.T, bricks uint32) *VolumeData {
	t.Helper()
	n := bricks * VolumeBrick
	at := func(x, y, z uint32) VolumePoint {
		c := float32(n) / 2
		d := 1 - mgl32.Vec3{float32(x) - c, float32(y) - c, float32(z) - c}.Len()/(c/2)
		if d <= 0 {
			return VolumePoint{}
		}
		return VolumePoint{3 * d, 1200 * d, d * d}
	}
	d, err := NewVolumeData("ball", [3]uint32{bricks, bricks, bricks}, mgl32.Vec3{-1, -1, -1}, mgl32.Vec3{1, 1, 1},
		func(b [3]uint32, p *[VolumeBrickPoints]VolumePoint) bool {
			i := 0
			for z := range uint32(9) {
				for y := range uint32(9) {
					for x := range uint32(9) {
						p[i] = at(b[0]*8+x, b[1]*8+y, b[2]*8+z)
						i++
					}
				}
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range [][3]uint32{{n / 2, n / 2, n / 2}, {n/2 + 3, n / 2, n/2 - 1}, {0, 0, 0}, {n, n, n}, {n / 2, n/2 + n/8, n / 2}} {
		want, got := at(p[0], p[1], p[2]), d.At(p[0], p[1], p[2])
		if math.Abs(float64(want.Density-got.Density)) > 1e-4 || math.Abs(float64(want.Temperature-got.Temperature)) > 2.5 || math.Abs(float64(want.Emission-got.Emission)) > .002 {
			t.Error(p, got, want)
		}
	}
	return d
}

func TestVolumeData(t *testing.T) {
	d := ballVolume(t, 6)
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	empty := 0
	for _, b := range d.Index {
		if b == 0 {
			empty++
		}
	}
	if empty < len(d.Index)/2 || len(d.Points) != (len(d.Index)-empty)*VolumeBrickPoints {
		t.Error("empty bricks are stored", empty, len(d.Index))
	}
	for name, bad := range map[string]func(*VolumeData){
		"brick":  func(d *VolumeData) { d.Index[3] = 1 << 20 },
		"length": func(d *VolumeData) { d.Index = d.Index[1:] },
		"box":    func(d *VolumeData) { d.Max[1] = d.Min[1] },
		"range":  func(d *VolumeData) { d.Density = float32(math.NaN()) },
		"size":   func(d *VolumeData) { d.Bricks[0] = 4000 },
	} {
		c := ballVolume(t, 2)
		bad(c)
		if c.Validate() == nil {
			t.Error("accepted a bad", name)
		}
	}
}

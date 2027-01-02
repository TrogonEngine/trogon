package weather

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestAerosolColumn(t *testing.T) {
	a := Aerosol{Center: mgl32.Vec3{3, 400, -10}, Radius: mgl32.Vec3{3000, 400, 1000}, Density: 2}
	for j := range 3 {
		var dir mgl32.Vec3
		dir[j] = 1
		want := 2 * a.Radius[j] * 16 / 15
		for _, sign := range []float32{1, -1} {
			d := dir.Mul(sign)
			start := a.Center.Sub(d.Mul(5000))
			whole := a.Column(start, d, 10000)
			left := a.Column(start, d, 5000)
			right := a.Column(a.Center, d, 5000)
			if mgl32.Abs(whole-want) > .001 || mgl32.Abs(left+right-whole) > .001 {
				t.Fatal(j, whole, left, right, want)
			}
		}
	}
	for _, offset := range []float32{400, 401, 2500} {
		if a.Column(a.Center.Add(mgl32.Vec3{0, offset, 0}), mgl32.Vec3{1, 0, 0}, 1e6) != 0 {
			t.Fatal("edge didn't vanish")
		}
	}
	a.Radius[1] = float32(math.NaN())
	if a.Valid() {
		t.Fatal("NaN radius")
	}
}

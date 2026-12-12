package inspector

import (
	"github.com/go-gl/mathgl/mgl32"
	"testing"
)

func TestEulerRoundTrip(t *testing.T) {
	for x := -180; x <= 180; x += 15 {
		for y := -180; y <= 180; y += 5 {
			for z := -180; z <= 180; z += 30 {
				v := mgl32.Vec3{float32(x), float32(y), float32(z)}
				q := Rotation(v)
				angles := Degrees(q)
				got := Rotation(angles)
				if got.Dot(q) < 0 {
					got = got.Scale(-1)
				}
				if got.Sub(q).Len() > 1e-6 {
					t.Fatalf("%v -> %v -> %v vs %v", v, angles, got, q)
				}
				if x > -180 && x < 180 && y > -90 && y < 90 && z > -180 && z < 180 && angles.Sub(v).Len() > .001 {
					t.Fatalf("%v -> %v", v, angles)
				}
			}
		}
	}
}

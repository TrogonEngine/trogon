package weather

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestAurora(t *testing.T) {
	if a := (Aurora{Strength: 1}).Resolved(); a.Pole != (mgl32.Vec2{0, -1}) || a.Color[1] == 0 || !a.Valid() {
		t.Errorf("defaults %+v", a)
	}
	red := mgl32.Vec3{1, 0, 0}
	if a := (Aurora{Strength: 1, Pole: mgl32.Vec2{3, 4}, Color: red}).Resolved(); a.Color != red || a.Crown != (mgl32.Vec3{}) || math.Abs(float64(a.Pole.Len()-1)) > 1e-6 {
		t.Errorf("settings %+v", a)
	}
	for _, a := range []Aurora{{Strength: -1}, {Color: mgl32.Vec3{0, -1, 0}}, {Time: float32(math.Inf(1))}, {Distance: float32(math.NaN())}} {
		if a.Valid() {
			t.Errorf("%+v passes", a)
		}
	}
}

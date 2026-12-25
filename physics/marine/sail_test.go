package marine

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestSailPolarAndCoast(t *testing.T) {
	r := Rig{Mass: 700, Area: 14, LinearDrag: 58, QuadraticDrag: 64}
	var d Drive
	ahead := mgl32.Vec2{1, 0}
	for range 120 {
		r.Step(&d, 1.0/60, ahead, mgl32.Vec2{-7, 0}, 1)
	}
	if d.Speed != 0 {
		t.Fatal("sailed into the wind")
	}
	for range 300 {
		r.Step(&d, 1.0/60, ahead, mgl32.Vec2{0, 7}, 1)
	}
	before := d.Speed
	if before < 1 || d.SideLoad <= 0 {
		t.Fatal("no beam reach", d)
	}
	r.Step(&d, 1.0/60, ahead, mgl32.Vec2{0, -7}, 1)
	if d.SideLoad >= 0 {
		t.Fatal("tack did not reverse load")
	}
	for range 480 {
		r.Step(&d, 1.0/60, ahead, mgl32.Vec2{10, 0}, 0)
	}
	if d.Speed >= before*.6 || d.Speed <= 0 || d.Thrust != 0 {
		t.Fatal("coast", d)
	}
}

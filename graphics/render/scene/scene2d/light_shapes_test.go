package scene2d

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Lamps shine along their cones and from their whole area, and only those
// with Shadows are blocked.
func TestLightConesAreaAndShadowSwitch(t *testing.T) {
	const w, h = 64, 32
	s := newStage(t, w, h)
	scene := Scene{Width: w, Height: h, Camera: Camera{Scale: 1}, Sprites: []Sprite{
		{Rect: Rect{0, 0, w, h}, Layer: -1, Color: color.NRGBA{200, 200, 200, 255}, Light: 1},
		{Rect: Rect{20, 8, 4, 16}, Color: color.NRGBA{200, 100, 100, 255}, Light: 1, Height: 6, Bevel: 2},
	}}
	spot := gfx.Light{Type: gfx.LightSpot, Direction: mgl32.Vec3{.96, 0, -.28}, Inner: .1, Outer: .3, Position: mgl32.Vec3{34, 16, 5},
		Color: mgl32.Vec3{1, 1, 1}, Intensity: 1.2, Range: 20, Shadows: true}
	draw := func(name string, change func(l *gfx.Light)) *image.NRGBA {
		l := spot
		change(&l)
		return s.draw(name, &scene, &Lighting{Unit: 8, Lights: []gfx.Light{l}})
	}
	red := func(img *image.NRGBA, x int) int { return int(img.NRGBAAt(x, 16).R) }

	right := draw("spot-right", func(l *gfx.Light) {})
	left := draw("spot-left", func(l *gfx.Light) { l.Direction[0] *= -1 })
	if red(right, 48) < red(left, 48)+20 || red(left, 25) < red(right, 25)+20 {
		t.Errorf("the cone points elsewhere: right %d and %d, left %d and %d", red(right, 48), red(right, 25), red(left, 48), red(left, 25))
	}
	point := draw("point", func(l *gfx.Light) { l.Type = gfx.LightPoint })
	open := draw("point-open", func(l *gfx.Light) { l.Type, l.Shadows = gfx.LightPoint, false })
	if red(point, 36) < 20 || red(point, 15) != 0 || red(open, 15) < 20 {
		t.Errorf("near %d, behind the post %d, without shadows %d", red(point, 36), red(point, 15), red(open, 15))
	}
	// A large lamp reaches around the post in part, and lights no more in all.
	wide := draw("rect", func(l *gfx.Light) {
		l.Type, l.Direction, l.Width, l.Height = gfx.LightRect, mgl32.Vec3{0, 0, -1}, 1, 5
	})
	if red(wide, 34) < 20 || red(wide, 34) >= red(point, 34) {
		t.Errorf("under the rectangle %d, under the point %d", red(wide, 34), red(point, 34))
	}
	// Its front faces right: only a second side lights the left.
	side := func(name string, both bool) *image.NRGBA {
		return draw(name, func(l *gfx.Light) {
			l.Type, l.Direction, l.Width, l.TwoSided, l.Shadows = gfx.LightDisc, mgl32.Vec3{1, 0, 0}, .5, both, false
		})
	}
	one, two := side("disc", false), side("disc-both", true)
	if red(one, 44) < 20 || red(one, 26) != 0 || red(two, 26) < 20 {
		t.Errorf("disc front %d, back %d, both sides %d", red(one, 44), red(one, 26), red(two, 26))
	}
	// A tube along X lights a longer stretch of the floor than along Y.
	tube := func(name string, up mgl32.Vec3) *image.NRGBA {
		return draw(name, func(l *gfx.Light) {
			l.Type, l.Direction, l.Up, l.Width, l.Height, l.Shadows = gfx.LightTube, mgl32.Vec3{0, 0, -1}, up, 4, .1, false
		})
	}
	along, across := tube("tube-x", mgl32.Vec3{0, 1, 0}), tube("tube-y", mgl32.Vec3{1, 0, 0})
	if red(along, 46) < red(across, 46)+5 {
		t.Errorf("beside the tube along X %d, along Y %d", red(along, 46), red(across, 46))
	}
}

// Lights share the bounds and the defaults of the 3D ones.
func TestLampShape(t *testing.T) {
	spot := lampShape(&gfx.Light{Type: gfx.LightSpot}, 2)
	if spot.code != lampSpot || spot.axis != (mgl32.Vec3{0, 0, -1}) || mgl32.Abs(spot.data[0]-float32(math.Sqrt(.5))) > 1e-4 {
		t.Errorf("a spot without a direction and a cone is %+v", spot)
	}
	rect := lampShape(&gfx.Light{Type: gfx.LightRect, Width: 4, Height: 2, TwoSided: true}, 2)
	if rect.code != lampRect+lampTwoSided || rect.data != (mgl32.Vec4{-4, 0, 0, 2}) || rect.reach != 6 {
		t.Errorf("a rectangle is %+v", rect)
	}
	if none := lampShape(&gfx.Light{Type: gfx.LightDisc, Up: mgl32.Vec3{0, 0, 1}}, 2); none.data.Vec3().Len() == 0 || !finiteVec(none.data) {
		t.Errorf("a disc without a size is %+v", none)
	}
}

func finiteVec(v mgl32.Vec4) bool {
	for _, x := range v {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return false
		}
	}
	return true
}

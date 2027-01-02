package studio

import (
	"image"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Small illustrations of the starter scenes, not snapshots of the user's
// files. Draw in a common coordinate system at the window's pixel density.
func templatePicture(p painter, id string, size image.Point) *image.RGBA {
	p.size, p.out = image.Pt(180, 90), size
	l := p.axisLayer(image.Rectangle{Max: p.size})
	rect := func(x, y, w, h float32, ink uint32, alpha uint8) {
		l.polygon(ink, alpha, axisPoint{x, y}, axisPoint{x + w, y}, axisPoint{x + w, y + h}, axisPoint{x, y + h})
	}
	// x,y is the centre of the top face. Shade both sides of the same
	// material so steps and the moving deck show their height.
	block := func(x, y, w, d, h float32, ink uint32) {
		a, b := axisPoint{x - w, y}, axisPoint{x, y + d}
		c, down := axisPoint{x + w, y}, axisPoint{0, h}
		l.polygon(ink, 255, a, b, c, axisPoint{x, y - d})
		for i, side := range []axisPoint{a, c} {
			l.polygon(ink, 255, side, b, b.Add(down), side.Add(down))
			l.polygon(theme.Edge, []uint8{65, 145}[i], side, b, b.Add(down), side.Add(down))
		}
	}
	rect(0, 0, 180, 90, theme.Coal, 255)
	tone := map[string]uint32{"empty": theme.AxisZ, "first-person": theme.Good, "lift": theme.Warn, "platformer": theme.Jade, "menu": theme.Violet}[id]
	rect(0, 0, 180, 90, tone, 36)
	switch id {
	case "empty", "lift", "first-person":
		for i := -6; i <= 6; i++ {
			y := 16 * float32(i)
			l.stroke(axisPoint{0, y}, axisPoint{180, y + 90}, .75, tone, 55)
			l.stroke(axisPoint{180, y}, axisPoint{0, y + 90}, .75, tone, 55)
		}
	}
	switch id {
	case "empty":
		l.polygon(theme.Edge, 110, axisPoint{90, 69}, axisPoint{148, 40}, axisPoint{125, 28}, axisPoint{67, 57})
		block(90, 30, 24, 12, 28, theme.AxisZ)
		l.stroke(axisPoint{66, 30}, axisPoint{90, 42}, 1, theme.Bright, 170)
	case "first-person":
		for i := range 3 {
			j := float32(i)
			block(51+39*j, 56-18*j, 23, 11.5, 8+8*j, theme.Good)
		}
		for _, v := range []axisPoint{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
			a, b := axisPoint{90, 43}.Add(v.Mul(4)), axisPoint{90, 43}.Add(v.Mul(13))
			l.stroke(a, b, 4, theme.Edge, 130)
			l.stroke(a, b, 2, theme.Bright, 255)
		}
	case "lift":
		for _, x := range []float32{59, 121} {
			rect(x-3, 9, 6, 64, theme.Quiet, 255)
			rect(x, 9, 3, 64, theme.Steel, 255)
		}
		block(90, 60, 42, 20, 5, theme.Raised)
		block(90, 45, 42, 20, 7, theme.Warn)
		for i := range 4 {
			x := 55 + float32(i)*9
			y := 45 + (x-48)/2
			l.stroke(axisPoint{x, y + 1}, axisPoint{x - 3, y + 5}, 4, theme.Edge, 220)
		}
		block(90, 27, 15, 7.5, 18, theme.Soft)
		l.stroke(axisPoint{82, 31}, axisPoint{82, 49}, 3, theme.Steel, 190)
		l.stroke(axisPoint{82, 31}, axisPoint{97, 23.5}, 3, theme.Steel, 190)
	case "platformer":
		for i := 0; i < 180; i += 15 {
			rect(float32(i), 0, .5, 90, theme.Soft, 32)
			rect(0, float32(i), 180, .5, theme.Soft, 32)
		}
		for _, box := range [][3]float32{{-2, 61, 64}, {76, 61, 29}, {91, 51, 14}, {117, 61, 65}} {
			x, y, w := box[0], box[1], box[2]
			rect(x, y, w, 13, theme.Quiet, 190)
			rect(x, y, w, 2, theme.Bright, 190)
		}
		rect(27, 37, 12, 24, theme.Orange, 255)
		rect(150, 34, 12, 27, theme.Good, 255)
		for i := range 8 {
			t := float32(i) / 8
			rect(44+52*t, 37-64*t*(1-t), 3, 2, theme.Soft, 215)
		}
	case "menu":
		rect(39, 8, 102, 74, theme.Violet, 60)
		rect(41, 10, 98, 70, theme.Coal, 250)
		rect(63, 20, 54, 6, theme.Bright, 255)
		for i := range 3 {
			y := float32(33 + 13*i)
			rect(55, y, 70, 10, theme.Violet, []uint8{255, 80, 80}[i])
			rect(80, y+4, 20, 2, theme.Coal, 220)
		}
	}
	return l.img
}

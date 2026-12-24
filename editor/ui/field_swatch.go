package ui

import (
	"image"
	"image/color"
	"image/draw"
)

// The solid half keeps the hue visible even at zero alpha. The other
// half previews the straight display colour over a checkerboard.
func fieldSwatch(dst *image.RGBA, at image.Point, c [4]byte) {
	solid := image.Rect(0, 0, 24, 16).Add(at)
	draw.Draw(dst, solid, image.NewUniform(color.RGBA{R: c[0], G: c[1], B: c[2], A: 255}), image.Point{}, draw.Src)
	check := solid.Add(image.Pt(24, 0))
	for y := range 16 {
		for x := range 24 {
			shade := uint8(96)
			if (x/4+y/4)%2 == 1 {
				shade = 192
			}
			dst.SetRGBA(check.Min.X+x, check.Min.Y+y, color.RGBA{R: shade, G: shade, B: shade, A: 255})
		}
	}
	draw.Draw(dst, check, image.NewUniform(color.NRGBA{R: c[0], G: c[1], B: c[2], A: c[3]}), image.Point{}, draw.Over)
}

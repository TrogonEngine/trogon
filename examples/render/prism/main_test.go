package main

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/graphics/render"
)

func TestDrawView(t *testing.T) {
	frame := render.ReferenceFrame{
		Width: 2, Height: 2,
		Pixels: []render.ReferencePixel{
			{Direct: vec{1, 0, 0}}, {Indirect: vec{0, 1, 0}},
			{Emission: vec{0, 0, 1}}, {Direct: vec{1, 1, 1}},
		},
		Denoised: []vec{{.1, .2, .3}, {.3, .4, .5}, {.5, .6, .7}, {.7, .8, .9}},
	}
	for _, filter := range []bool{false, true} {
		single := image.NewNRGBA(image.Rect(0, 0, 2, 2))
		pair := image.NewNRGBA(image.Rect(0, 0, 4, 2))
		drawView(single, 0, &frame, filter)
		drawView(pair, 1, &frame, filter)
		for i, p := range frame.Pixels {
			x, y := i%2, i/2
			c := single.NRGBAAt(x, y)
			want := p.Beauty()
			if filter {
				want = frame.Denoised[i]
			}
			if c.R != display(want[0]) || c.G != display(want[1]) || c.B != display(want[2]) || c.A != 255 ||
				c != pair.NRGBAAt(x+2, y) || pair.NRGBAAt(x, y).A != 0 {
				t.Fatal("incorrect output pixel", filter, i, c)
			}
		}
	}
}

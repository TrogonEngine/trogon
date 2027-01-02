package main

import (
	"image"
	"image/color"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The pictures, in the order of the sheet.
const (
	artFloor = iota
	artWall
	artKeeper
	artShade
	artEyes
	artFly
	artFlask
	artGate
	artCount
)

const artSize = 64

type colour struct{ r, g, b, a float64 }

// sheet paints the pictures, one beside the other, so that the example needs
// no files. Each is painted by a function of the place, from -1 to 1.
func sheet() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, artCount*artSize, artSize))
	for n, paint := range [artCount]func(x, y float64) colour{floor, wall, keeper, shade, eyes, fly, flaskArt, gate} {
		for y := range artSize {
			for x := range artSize {
				// Four samples a pixel smooth the edges.
				var sum colour
				for s := range 4 {
					c := paint((float64(x)+.25+.5*float64(s&1))/(artSize/2)-1, (float64(y)+.25+.5*float64(s>>1))/(artSize/2)-1)
					sum.r, sum.g, sum.b, sum.a = sum.r+c.r*c.a, sum.g+c.g*c.a, sum.b+c.b*c.a, sum.a+c.a
				}
				if sum.a > 0 {
					img.SetNRGBA(n*artSize+x, y, color.NRGBA{byte255(sum.r / sum.a), byte255(sum.g / sum.a), byte255(sum.b / sum.a), byte255(sum.a / 4)})
				}
			}
		}
	}
	return img
}

func byte255(v float64) uint8 { return uint8(min(max(v, 0), 1)*255 + .5) }

func grey(v float64) colour { return colour{v, v, v, 1} }

// speckle is a pattern without a plan, between 0 and 1.
func speckle(x, y float64) float64 {
	v := math.Sin(math.Floor(x*16)*12.9898+math.Floor(y*16)*78.233) * 43758.5453
	return v - math.Floor(v)
}

func floor(x, y float64) colour {
	v := .52 + .08*speckle(x, y)
	if math.Abs(x) > .95 || math.Abs(y) > .95 || math.Abs(y) < .03 || math.Abs(x) < .03 && y < 0 {
		v = .36 // the joints
	}
	return colour{v, v * .95, v * .86, 1}
}

func wall(x, y float64) colour {
	v := .4 + .07*speckle(x+3, y)
	row := math.Floor((y + 1) * 2)
	across := x + .5*math.Mod(row, 2)
	if math.Abs((y+1)*2-math.Round((y+1)*2)) < .07 || math.Abs(across-math.Round(across)) < .04 {
		v = .22
	}
	return colour{v * .85, v * .92, v * 1.1, 1}
}

func inside(x, y, cx, cy, rx, ry float64) bool {
	x, y = (x-cx)/rx, (y-cy)/ry
	return x*x+y*y < 1
}

func keeper(x, y float64) colour {
	switch {
	case inside(x, y, 0, -.32, .27, .25):
		return colour{.95, .78, .62, 1} // the face
	case inside(x, y, 0, -.38, .43, .43):
		return colour{.75, .28, .2, 1} // the hood
	case y > -.2 && y < .85 && math.Abs(x) < .3+.35*(y+.2):
		if math.Abs(x) < .05 {
			return colour{.5, .16, .12, 1}
		}
		return colour{.66, .23, .17, 1} // the cloak
	}
	return colour{}
}

func shade(x, y float64) colour {
	hem := .72 + .14*math.Sin(x*11)
	if inside(x, y, 0, -.2, .62, .68) || y > -.2 && y < hem && math.Abs(x) < .62 {
		return colour{.2, .16, .32, .95}
	}
	return colour{}
}

func eyes(x, y float64) colour {
	if inside(math.Abs(x), y, .24, -.25, .13, .1+.05*math.Abs(x)) {
		return colour{1, 1, 1, 1}
	}
	return colour{}
}

func fly(x, y float64) colour {
	d := math.Hypot(x, y)
	if d < .16 {
		return colour{1, 1, .85, 1}
	}
	glow := max(0, 1-d)
	return colour{.8, 1, .35, .75 * glow * glow}
}

func flaskArt(x, y float64) colour {
	switch {
	case inside(x, y, 0, .25, .45, .45):
		if y > .05 {
			return colour{.95, .65, .15, 1}
		}
		return colour{.75, .85, .85, .8}
	case math.Abs(x) < .14 && y > -.55 && y < 0:
		return colour{.75, .85, .85, .8}
	case math.Abs(x) < .2 && y > -.72 && y <= -.5:
		return colour{.5, .32, .18, 1}
	}
	return colour{}
}

func gate(x, y float64) colour {
	if math.Abs(y) > .86 || math.Abs(math.Mod(y+1, .4)-.2) < .07 || math.Abs(x) < .09 {
		return colour{.75, .6, .3, 1}
	}
	return colour{}
}

func upload(r gfx.Renderer, img *image.NRGBA) (gfx.TextureID, error) {
	b := img.Bounds()
	return r.UploadTexture(&gfx.TextureData{Label: "lantern.sheet", Width: uint32(b.Dx()), Height: uint32(b.Dy()),
		Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{img.Pix}})
}

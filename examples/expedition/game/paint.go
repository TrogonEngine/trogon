package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/trogonengine/trogon/content/plugin/trail"
	"github.com/trogonengine/trogon/simulation/navigation"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

type layout struct{ x, y, size int }

func fit(r image.Rectangle) layout {
	s := max(1, min((r.Dx()-12)/cols, (r.Dy()-62)/rows))
	return layout{r.Min.X + (r.Dx()-cols*s)/2, r.Min.Y + (r.Dy()-rows*s)/2 - 6, s}
}
func (l layout) cell(x, y int) (nav.Cell, bool) {
	if l.size == 0 || x < l.x || y < l.y {
		return nav.Cell{}, false
	}
	c := nav.Cell{X: (x - l.x) / l.size, Z: (y - l.y) / l.size}
	return c, c.X < cols && c.Z < rows
}

const (
	night = 0x132731
	cream = 0xfff6cf
	gold  = 0xffcd51
)

func ink(rgb uint32) color.RGBA {
	return color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}
}

func (g *game) paint(dst *image.RGBA) {
	l := g.view
	s := l.size
	box := func(x, y, w, h int, c uint32) {
		draw.Draw(dst, image.Rect(x, y, x+w, y+h), image.NewUniform(ink(c)), image.Point{}, draw.Src)
	}
	label := func(x, y int, text string, c uint32) {
		pen := font.Drawer{Dst: dst, Src: image.NewUniform(ink(c)), Face: basicfont.Face7x13, Dot: fixed.P(x, y)}
		pen.DrawString(text)
	}
	box(dst.Rect.Min.X, dst.Rect.Min.Y, dst.Rect.Dx(), dst.Rect.Dy(), night)
	label(l.x, l.y-8, "PINE CROSSING", gold)
	state := "En route"
	if len(g.remaining) == 0 {
		state = "Delivered"
	}
	if g.paused {
		state = "Paused"
	}
	if g.board.Tiles == nil {
		state = "Waiting"
	}
	right := fmt.Sprintf("Seed %d   %s", g.board.Seed, state)
	label(l.x+cols*s-7*len(right), l.y-8, right, cream)
	bottom := l.y + rows*s
	label(l.x, bottom+16, "Click to route   Space pause   N new map   R retry", cream)
	if g.notice != "" {
		label(l.x, bottom+31, g.notice, gold)
	} else {
		label(l.x, bottom+31, "Pines block trails. Blue marsh is passable.", 0x87c9bd)
	}
	if g.board.Tiles == nil {
		return
	}
	box(l.x-2, l.y-2, cols*s+4, rows*s+4, 0x345456)
	for i, t := range g.board.Tiles {
		x, y := l.x+(i%cols)*s, l.y+(i/cols)*s
		// Paint each tile on a twelve-pixel grid, including at fractional scales.
		stamp := func(a, b, w, h int, c uint32) {
			box(x+a*s/12, y+b*s/12, max(1, (a+w)*s/12-a*s/12), max(1, (b+h)*s/12-b*s/12), c)
		}
		noise := (uint64(i)*0x9e3779b9 + g.board.Seed*31) >> 5
		grass := [4]uint32{0x82b766, 0x8dbf6e, 0x87ba68, 0x8abb65}
		box(x, y, s, s, grass[noise%4])
		switch t {
		case trail.Pine:
			stamp(1, 8, 11, 3, 0x598c55)
			stamp(5, 8, 2, 4, 0x62442c)
			for j := range 5 {
				stamp(5-j, j*2, 2+j*2, 2, 0x19493f)
				stamp(5-j, j*2, 1+j, 1, 0x327556)
			}
			stamp(5, 1, 1, 2, 0x70a958)
		case trail.Marsh:
			box(x, y, s, s, 0x358b97)
			stamp(1, 2, 6, 1, 0x54b8ae)
			stamp(5, 8, 5, 1, 0x266e82)
			if noise%3 == 0 {
				stamp(8, 4, 3, 2, 0x93c566)
			}
		case trail.Bridge:
			box(x, y, s, s, 0x774733)
			for j := range 3 {
				stamp(4*j, 1, 3, 10, 0xde995a)
				stamp(4*j, 1, 3, 1, 0xffca79)
			}
		default:
			a := int(noise%7) + 2
			stamp(a, 7, 1, 2, 0x669d56)
			stamp(a+2, 6, 1, 2, 0x669d56)
			if noise%11 == 0 {
				stamp(2, 2, 2, 2, 0xffedac)
			}
		}
	}
	centre := func(x, z float64) (int, int) {
		return l.x + int((x+.5)*float64(s)), l.y + int((z+.5)*float64(s))
	}
	u := max(1, s/12)
	px, py := centre(g.x, g.z)
	x, y := px, py
	for _, c := range g.remaining {
		tx, ty := centre(float64(c.X), float64(c.Z))
		count := max(1, int(math.Hypot(float64(tx-x), float64(ty-y)))/max(4, s/3))
		for i := range count {
			a, b := x+(tx-x)*i/count, y+(ty-y)*i/count
			box(a-2*u, b-2*u, 4*u, 4*u, 0x4f5a38)
			box(a-u, b-u, 2*u, 2*u, cream)
		}
		x, y = tx, ty
	}
	flag := g.board.Goal
	x, y = centre(float64(flag.X), float64(flag.Z))
	box(x-u, y-6*u, 2*u, 10*u, night)
	box(x, y-6*u, 6*u, 4*u, 0xef5727)
	box(x, y-6*u, 6*u, u, gold)
	box(px-5*u, py+3*u, 10*u, 2*u, 0x416343)
	box(px-4*u, py-4*u, 8*u, 9*u, night)
	box(px-3*u, py, 6*u, 4*u, 0xe74738)
	box(px-3*u, py-3*u, 6*u, 3*u, cream)
	box(px+u, py-3*u, u, 2*u, night)
	box(px-4*u, py-6*u, 7*u, 3*u, 0xc53533)
	box(px-4*u, py-4*u, 9*u, u, 0xff7940)
	box(px-5*u, py, 3*u, 3*u, gold)
}

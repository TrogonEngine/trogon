package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/presentation/text/fonts"
)

// panel paints the menus and what is left of the oil. It paints again only
// when something on it changed.
type panel struct {
	regular, bold *opentype.Font
	faces         map[size]font.Face
	key           string
	pages         [2]*image.RGBA // the window takes a new picture only from another one
	page          int
	unit          float64 // pixels for each of 720 lines
}

type size struct {
	bold bool
	px   int
}

func (p *panel) open() error {
	var err error
	if p.regular, err = opentype.Parse(fonts.InterRegular); err != nil {
		return err
	}
	p.bold, err = opentype.Parse(fonts.InterBold)
	p.faces = map[size]font.Face{}
	return err
}

func (p *panel) close() {
	for _, f := range p.faces {
		_ = f.Close()
	}
	p.faces = nil
}

var (
	ink   = color.NRGBA{250, 240, 220, 255}
	faint = color.NRGBA{170, 165, 175, 255}
	amber = color.NRGBA{255, 190, 90, 255}
)

func (p *panel) image(g *game, w, h int) *image.RGBA {
	oil, flies, name, time := 0, 0, "", ""
	if g.play != nil {
		oil, flies = (g.play.Oil*200+rules.FullOil-1)/rules.FullOil, len(g.play.Flies)
		name, time = g.play.Level.Name, clock(g.play.Ticks)
	}
	key := fmt.Sprint(w, h, g.screen, g.chosen, g.quiet, g.done.Open, oil, flies, name, time, g.record, g.notice, g.play != nil && g.play.Down > 0)
	if key == p.key {
		return p.pages[p.page]
	}
	p.key, p.page, p.unit = key, 1-p.page, float64(h)/720
	dst := p.pages[p.page]
	if dst == nil || dst.Rect.Dx() != w || dst.Rect.Dy() != h {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		p.pages[p.page] = dst
	}
	clear(dst.Pix)
	if g.play != nil {
		p.status(dst, g, oil, time)
	}
	if g.screen != playing {
		p.menu(dst, g)
	}
	if g.notice != "" {
		p.text(dst, false, 18, .5, 700, amber, g.notice)
	}
	return dst
}

// text writes a line. at is its place across the window: 0 begins at the left
// edge, .5 is in the middle and 1 ends at the right.
func (p *panel) text(dst *image.RGBA, bold bool, px, at, y float64, c color.NRGBA, s string) {
	k := size{bold, max(int(px*p.unit), 6)}
	face := p.faces[k]
	if face == nil {
		f := p.regular
		if bold {
			f = p.bold
		}
		var err error
		if face, err = opentype.NewFace(f, &opentype.FaceOptions{Size: float64(k.px), DPI: 72, Hinting: font.HintingFull}); err != nil {
			return
		}
		p.faces[k] = face
	}
	margin := 28 * p.unit
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: face}
	left := margin + at*(float64(dst.Rect.Dx())-2*margin-float64(d.MeasureString(s))/64)
	d.Dot = fixed.P(int(max(left, 4)), int(y*p.unit))
	d.DrawString(s)
}

func (p *panel) fill(dst *image.RGBA, x0, y0, x1, y1 float64, c color.NRGBA) {
	r := image.Rect(int(x0*p.unit), int(y0*p.unit), int(x1*p.unit), int(y1*p.unit))
	draw.Draw(dst, r, image.NewUniform(c), image.Point{}, draw.Over)
}

func (p *panel) status(dst *image.RGBA, g *game, oil int, time string) {
	p.text(dst, true, 20, 0, 40, ink, g.play.Level.Name)
	c := amber
	if g.play.Oil < 10*rules.TickRate {
		c = color.NRGBA{255, 90, 60, 255}
	}
	p.fill(dst, 26, 52, 232, 68, color.NRGBA{0, 0, 0, 170})
	p.fill(dst, 29, 55, 29+float64(oil), 65, c)
	p.text(dst, false, 16, 0, 90, faint, "Oil")
	caught := fmt.Sprintf("%d of %d fireflies", g.play.Total-len(g.play.Flies), g.play.Total)
	if len(g.play.Flies) == 0 {
		caught = "The gate is open"
	}
	p.text(dst, true, 20, 1, 40, ink, caught)
	p.text(dst, false, 18, 1, 66, faint, time)
	if g.play.Down > 0 {
		p.text(dst, true, 44, .5, 330, color.NRGBA{255, 110, 90, 255}, "A shade caught you")
	}
}

func (p *panel) menu(dst *image.RGBA, g *game) {
	p.fill(dst, 0, 0, float64(dst.Rect.Dx())/p.unit+1, 721, color.NRGBA{6, 7, 16, 205})
	heading, lines := "", []string(nil)
	switch g.screen {
	case title:
		heading, lines = "Lantern", []string{"Catch the fireflies. Do not wake the shades."}
	case levels:
		heading = "Levels"
	case howTo:
		heading, lines = "How to play", []string{
			"Walk with W A S D, the arrow keys or the left stick.",
			"Catch every firefly to open the gate, and go through it.",
			"Shades see your light from afar. Hold Space, Shift or A to cover it:",
			"you walk slowly and see little, but so do they.",
			"The lantern burns oil only while it shines. Flasks fill it up.",
			"Escape or Start pauses the game.",
		}
	case paused:
		heading = "Paused"
	case cleared:
		heading, lines = "You got through", result(g)
	case finished:
		heading, lines = "Morning", append([]string{"The last firefly is safe, and the sun is up."}, result(g)...)
	}
	p.text(dst, true, 60, .5, 170, amber, heading)
	y := 220.
	for _, l := range lines {
		p.text(dst, false, 21, .5, y, faint, l)
		y += 31
	}
	y += 40
	for i, m := range g.menu {
		c := ink
		if m.run == nil {
			c = color.NRGBA{100, 100, 115, 255}
		}
		label := m.label
		if i == g.chosen {
			c, label = amber, "›  "+label+"  ‹"
			if m.run == nil {
				c = faint
			}
		}
		p.text(dst, i == g.chosen, 26, .5, y, c, label)
		y += 42
	}
	if g.screen == title {
		p.text(dst, false, 16, .5, 690, faint, "Enter, Space or A chooses")
	}
}

func result(g *game) []string {
	s := fmt.Sprintf("%s in %s", g.play.Level.Name, clock(g.play.Ticks))
	switch g.play.Falls {
	case 0:
		s += ", and no shade caught you"
	case 1:
		s += ", caught once"
	default:
		s += fmt.Sprintf(", caught %d times", g.play.Falls)
	}
	if g.record {
		return []string{s, "Your best time so far"}
	}
	return []string{s, "Your best is " + clock(g.done.Best[g.level])}
}

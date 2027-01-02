// Package glyphs draws letters for the tests of the text effects.
package glyphs

import (
	"image"
	"image/draw"
	"math"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Bold returns the bold font of the module.
var Bold = sync.OnceValue(func() *opentype.Font {
	f, err := opentype.Parse(fonts.InterBold)
	if err != nil {
		panic(err)
	}
	return f
})

// Glyph is a letter as textfx.Letter has it.
type Glyph struct {
	Mask     *image.Alpha
	Baseline geometry.Point
	Line     int
}

// fine is how much larger than needed the letters are drawn, because the curves
// of the font package are a little rough.
const fine = 4

// Of returns the letters of s, which may have lines, at a font size in pixels,
// and how wide and high the text is.
func Of(f *opentype.Font, s string, size float64) ([]Glyph, geometry.Size, error) {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size * fine, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, geometry.Size{}, err
	}
	m := face.Metrics()
	high := m.Ascent + m.Descent
	var all []Glyph
	var wide, down fixed.Int26_6
	for n, line := range strings.Split(s, "\n") {
		dot := fixed.Point26_6{Y: m.Ascent + high*fixed.Int26_6(n)}
		last := rune(-1)
		for _, c := range line {
			if last >= 0 {
				dot.X += face.Kern(last, c)
			}
			last = c
			r, mask, at, advance, _ := face.Glyph(dot, c)
			large := image.NewAlpha(r)
			if mask != nil {
				draw.Draw(large, r, mask, at, draw.Src)
			}
			all = append(all, Glyph{shrink(large), geometry.Pt(pixels(dot.X+advance/2), pixels(dot.Y)), n})
			dot.X += advance
		}
		wide, down = max(wide, dot.X), dot.Y+m.Descent
	}
	return all, geometry.Sz(pixels(wide), pixels(down)), nil
}

func pixels(v fixed.Int26_6) float32 { return float32(v) / 64 / fine }

// shrink returns m at a size that is fine times smaller.
func shrink(m *image.Alpha) *image.Alpha {
	down := func(v int) int { return int(math.Floor(float64(v) / fine)) }
	up := func(v int) int { return int(math.Ceil(float64(v) / fine)) }
	out := image.NewAlpha(image.Rect(down(m.Rect.Min.X), down(m.Rect.Min.Y), up(m.Rect.Max.X), up(m.Rect.Max.Y)))
	for y := out.Rect.Min.Y; y < out.Rect.Max.Y; y++ {
		for x := out.Rect.Min.X; x < out.Rect.Max.X; x++ {
			sum := 0
			for i := range fine * fine {
				sum += int(m.AlphaAt(x*fine+i%fine, y*fine+i/fine).A)
			}
			out.Pix[out.PixOffset(x, y)] = uint8((sum + fine*fine/2) / (fine * fine))
		}
	}
	return out
}

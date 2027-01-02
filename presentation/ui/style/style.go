// Package style resolves control states and paints boxes without a window,
// widget tree or global theme. Style values are data. The host owns fonts,
// texture lifetimes and executable shaders.
package style

import (
	"image"
	"image/color"
	"math"
)

// State flags may overlap. Disabled controls ignore other interaction flags.
type State uint8

const (
	Hovered State = 1 << iota
	Focused
	Pressed
	Disabled
)

// RGB expands a packed 0xRRGGBB color to opaque sRGB.
func RGB(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 255}
}

// Brush interpolates vertically from Top to Bottom. Material names a host
// resource. White endpoints leave a texture's colors unchanged.
type Brush struct {
	Top, Bottom color.NRGBA
	Material    string
}

// Solid returns a uniform fill.
func Solid(c color.NRGBA) Brush { return Brush{Top: c, Bottom: c} }

// Stroke sits inside the control's bounds, over the fill. A Low colour other
// than zero makes it a vertical gradient from Color, so that a rim can catch
// light at its top edge.
type Stroke struct {
	Color, Low color.NRGBA
	Width      float64
}

// Shadow is the box's silhouette, grown by Spread, moved by Offset and
// blurred by a Gaussian whose standard deviation is half of Blur, as in CSS.
type Shadow struct {
	Color        color.NRGBA
	Offset       image.Point
	Blur, Spread float64
}

// Align places text across its box.
type Align uint8

const (
	Start Align = iota
	Center
	End
)

// Text describes a face and a paragraph for the host's text shaper.
type Text struct {
	Color color.NRGBA
	Size  float64
	Bold  bool
	Align Align
	Line  float64 // line height as a multiple of Size, 0 for the font's own

	// Family is a font family the host registered, such as a game's own
	// font; "" is the host's default.
	Family string
	// Weight is the CSS weight, 1 to 1000. It wins over Bold; 0 leaves the
	// weight to Bold.
	Weight int
	Italic bool
	// Wrap breaks lines wider than the box at its width. Without it lines
	// break only at newlines.
	Wrap bool
	// MaxLines keeps the first lines, 0 all. Ellipsis ends the last one in
	// "…" when text was dropped or does not fit.
	MaxLines int
	Ellipsis bool
}

// FontWeight returns the CSS weight to shape the text with: Weight, or else
// 700 for Bold and 400.
func (t Text) FontWeight() int {
	switch {
	case t.Weight > 0:
		return min(t.Weight, 1000)
	case t.Bold:
		return 700
	}
	return 400
}

// Style is a resolved control appearance in logical units until scaled.
//
// Shadow is the soft shadow a raised box casts and Ambient the tighter one
// where it meets the surface below. Neither shows through a translucent
// fill. Inset falls inside the box, for wells and tracks.
type Style struct {
	Fill                   Brush
	Border                 Stroke
	Radius                 float64
	Shadow, Ambient, Inset Shadow
	Text                   Text
	Padding                image.Point
}

// Scale returns a copy in physical pixels. Scale lengths exactly once, at the
// viewport boundary. Invalid scales return the zero style.
func (s Style) Scale(factor float64) Style {
	if factor <= 0 || math.IsInf(factor, 0) || math.IsNaN(factor) {
		return Style{}
	}
	if factor == 1 {
		return s
	}
	num := func(v float64) float64 { return max(-1e7, min(1e7, v*factor)) }
	px := func(v int) int { return int(math.Round(num(float64(v)))) }
	pair := func(v image.Point) image.Point { return image.Pt(px(v.X), px(v.Y)) }
	s.Radius = num(s.Radius)
	if w := s.Border.Width; w > 0 {
		s.Border.Width = max(1, num(w)) // a hairline survives a small viewport
	}
	for _, d := range []*Shadow{&s.Shadow, &s.Ambient, &s.Inset} {
		d.Blur, d.Spread, d.Offset = num(d.Blur), num(d.Spread), pair(d.Offset)
	}
	s.Padding = pair(s.Padding)
	s.Text.Size = num(s.Text.Size)
	return s
}

// Rule overrides only the supplied properties. An explicit zero value clears
// a property, e.g. a pointer to an empty Shadow removes elevation on press.
type Rule struct {
	When                   State
	Fill                   *Brush
	Border                 *Stroke
	Radius                 *float64
	Shadow, Ambient, Inset *Shadow
	Text                   *Text
	Padding                *image.Point
}

// Resolve applies matching rules in declaration order. A compound rule
// requires every flag in When. No input or shared palette is mutated.
func (s Style) Resolve(state State, rules ...Rule) Style {
	if state&Disabled != 0 {
		state = Disabled
	}
	for _, r := range rules {
		if state&r.When != r.When {
			continue
		}
		if r.Fill != nil {
			s.Fill = *r.Fill
		}
		if r.Border != nil {
			s.Border = *r.Border
		}
		if r.Radius != nil {
			s.Radius = *r.Radius
		}
		if r.Shadow != nil {
			s.Shadow = *r.Shadow
		}
		if r.Ambient != nil {
			s.Ambient = *r.Ambient
		}
		if r.Inset != nil {
			s.Inset = *r.Inset
		}
		if r.Text != nil {
			s.Text = *r.Text
		}
		if r.Padding != nil {
			s.Padding = *r.Padding
		}
	}
	return s
}

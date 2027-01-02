package looks

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// shade is a color as the eye sees it, in Oklab: how light it is, and how much
// of two pairs of opposite colors it has.
type shade struct{ l, a, b float64 }

func shadeOf(c widget.Color) shade {
	linear := func(v float32) float64 {
		if v <= 0.04045 {
			return float64(v) / 12.92
		}
		return math.Pow((float64(v)+0.055)/1.055, 2.4)
	}
	r, g, b := linear(c.R), linear(c.G), linear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return shade{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

// color returns the nearest color that a display has, with less of its hue if
// it must be.
func (s shade) color(alpha float32) widget.Color {
	s.l = min(max(s.l, 0), 1)
	for range 24 {
		l := s.l + 0.3963377774*s.a + 0.2158037573*s.b
		m := s.l - 0.1055613458*s.a - 0.0638541728*s.b
		n := s.l - 0.0894841775*s.a - 1.2914855480*s.b
		l, m, n = l*l*l, m*m*m, n*n*n
		r := 4.0767416621*l - 3.3077115913*m + 0.2309699292*n
		g := -1.2684380046*l + 2.6097574011*m - 0.3413193965*n
		b := -0.0041960863*l - 0.7034186147*m + 1.7076147010*n
		if min(r, g, b) > -0.002 && max(r, g, b) < 1.002 {
			return widget.RGBA(encode(r), encode(g), encode(b), alpha)
		}
		s.a, s.b = s.a*0.88, s.b*0.88
	}
	v := encode(s.l * s.l * s.l)
	return widget.RGBA(v, v, v, alpha)
}

func encode(v float64) float32 {
	if v <= 0.0031308 {
		return float32(max(v, 0) * 12.92)
	}
	return float32(min(1.055*math.Pow(v, 1/2.4)-0.055, 1))
}

// dye turns the colors that belong to one main color into those of another one:
// with another hue, as strong as that, and as light. Black and white stay.
type dye struct {
	from, to widget.Color
}

func (d dye) color(c widget.Color) widget.Color {
	if d.from == d.to {
		return c
	}
	const gray = 0.03
	s, from, to := shadeOf(c), shadeOf(d.from), shadeOf(d.to)
	strong, wanted := math.Hypot(from.a, from.b), math.Hypot(to.a, to.b)
	if strong > gray {
		// Turn it by as much, and make it as much stronger.
		by := wanted / strong
		turn := math.Atan2(to.b, to.a) - math.Atan2(from.b, from.a)
		sin, cos := math.Sincos(turn)
		s.a, s.b = (s.a*cos-s.b*sin)*by, (s.a*sin+s.b*cos)*by
	} else {
		// Gray has no hue to turn. It takes on most where it is neither black
		// nor white.
		k := 4 * s.l * (1 - s.l)
		s.a, s.b = s.a+(to.a-from.a)*k, s.b+(to.b-from.b)*k
	}
	low, high := min(max(from.l, 0.05), 0.95), min(max(to.l, 0.05), 0.95)
	if s.l < low {
		s.l *= high / low
	} else {
		s.l = 1 - (1-s.l)*(1-high)/(1-low)
	}
	return s.color(c.A * d.to.A)
}

func (d dye) paint(p textfx.Paint) textfx.Paint {
	p.Colors = slices.Clone(p.Colors)
	for i, c := range p.Colors {
		p.Colors[i] = d.color(c)
	}
	return p
}

func rgb(hex uint32) widget.Color { return widget.Hex(hex) }

func rgba(hex uint32, alpha float32) widget.Color { return widget.Hex(hex).WithAlpha(alpha) }

func solid(hex uint32, alpha float32) textfx.Paint { return textfx.Solid(rgba(hex, alpha)) }

// faint returns a color with a part of its alpha.
func faint(c widget.Color, alpha float32) widget.Color { return c.WithAlpha(c.A * alpha) }

// mix returns a color between two, as the eye sees them.
func mix(a, b widget.Color, part float32) widget.Color {
	x, y, k := shadeOf(a), shadeOf(b), float64(part)
	return shade{x.l + (y.l-x.l)*k, x.a + (y.a-x.a)*k, x.b + (y.b-x.b)*k}.color(a.A + (b.A-a.A)*part)
}

// paint returns a paint of colors that are evenly spaced.
func paint(kind textfx.Kind, angle float32, hex ...uint32) textfx.Paint {
	p := textfx.Paint{Kind: kind, Angle: angle}
	for _, h := range hex {
		p.Colors = append(p.Colors, rgb(h))
	}
	return p
}

// down returns a paint from top to bottom.
func down(hex ...uint32) textfx.Paint { return paint(textfx.Linear, 90, hex...) }

// deep returns a paint that follows the shape of the letters.
func deep(hex ...uint32) textfx.Paint { return paint(textfx.Contour, 0, hex...) }

// stop is a color and where it is, in percent.
type stop struct {
	at  float32
	hex uint32
}

func stops(all ...stop) textfx.Paint {
	p := textfx.Paint{Angle: 90}
	for _, s := range all {
		p.Colors = append(p.Colors, rgb(s.hex))
		p.Stops = append(p.Stops, s.at/100)
	}
	return p
}

func fade(p textfx.Paint, alpha float32) textfx.Paint {
	p.Colors = slices.Clone(p.Colors)
	for i, c := range p.Colors {
		p.Colors[i] = faint(c, alpha)
	}
	return p
}

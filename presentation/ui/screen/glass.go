package screen

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

//nolint:goconst // a table
var glassProps = []Prop{
	{Name: presetName, Kind: KindChoice, Choices: glass.Names(), Doc: "The glass that the other properties change. The default is that of the style, or else regular."},
	{Name: "blur", Kind: KindNumber, Doc: "How far what is behind runs together, in points. 0 is clear."},
	{Name: "depth", Kind: KindNumber, Doc: "Width of the curved edge, which bends the light."},
	{Name: "thickness", Kind: KindNumber, Doc: "Thicker glass bends the light further."},
	{Name: "refraction", Kind: KindNumber, Doc: "How strongly it bends light, from 0 to 2. 1 is window glass."},
	{Name: "dispersion", Kind: KindNumber, Doc: "How far the bent light splits into colors, from 0 to 1."},
	{Name: "saturation", Kind: KindNumber, Doc: "How colorful what is behind shows. 1 is as it is."},
	{Name: "tint", Kind: KindColor, Doc: "Color of the glass, as strong as its alpha."},
	{Name: "darkest", Kind: KindNumber, Doc: "The least luminance of the glass, from 0 to 1, for dark texts on it."},
	{Name: "lightest", Kind: KindNumber, Doc: "The most luminance of the glass, from 0 to 1, for light texts on it."},
	{Name: "shine", Kind: KindNumber, Doc: "Strength of the light on the rim, from 0 to 1."},
	{Name: "light", Kind: KindNumber, Doc: "Where that comes from, in degrees clockwise from the top."},
	{Name: "glassShadow", Kind: KindNumber, Doc: "How dark the shadow below is, from 0 to 1."},
}

func newGlass(a *Args) widget.Widget {
	m := glass.Regular()
	s := a.Look().Box[a.String("style")]
	if s.Glass != nil {
		m = *s.Glass
	}
	if a.Has(presetName) {
		m = glass.Presets()[glass.Names()[a.Choice(presetName, 0)]]
	}
	for _, p := range []struct {
		name string
		to   *float32
	}{
		{"blur", &m.Blur}, {"depth", &m.Depth}, {"thickness", &m.Thickness}, {"refraction", &m.Refraction}, {"dispersion", &m.Dispersion},
		{"saturation", &m.Saturation}, {"darkest", &m.Darkest}, {"lightest", &m.Lightest}, {"shine", &m.Shine}, {"light", &m.Light}, {"glassShadow", &m.Shadow},
	} {
		if a.Has(p.name) {
			*p.to = a.Number(p.name, 0)
		}
	}
	// One that is set alone takes the other along.
	if !a.Has("lightest") {
		m.Lightest = max(m.Lightest, m.Darkest)
	} else if !a.Has("darkest") {
		m.Darkest = min(m.Darkest, m.Lightest)
	}
	if c, ok := a.Color("tint"); ok {
		m.Tint = glass.RGBA(c.R, c.G, c.B, c.A)
	}
	if err := m.Validate(); err != nil {
		a.Failf("", "%v", err)
		m = glass.Regular()
	}
	b := box(a, primitives.Stack(a.Children...)).Glass(&m)
	if !a.Has("background") && s.Background.IsTransparent() {
		b.Background(a.Look().Colors["surface"].WithAlpha(.78))
	}
	return b
}

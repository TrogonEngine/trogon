// Package glass draws panes of glass over a picture, such as the frame of a
// game: they blur what is behind them, bend it at their curved edges as a lens
// does, split its light into colors, and have a bright rim.
//
//	glass.Draw(frame, glass.Pane{Bounds: bounds, Radius: 28, Scale: 2, Opacity: 1, Material: glass.Regular()})
//
// [Draw] works on the processor. A program that has its frame on the graphics
// card uses the same glass as a shader: [Shader] with the [Pane.Uniforms].
package glass

import (
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// Color is a color that files have as "#rrggbb" or "#rrggbbaa".
type Color color.NRGBA

// Hex returns an opaque color, such as Hex(0xFF8800).
func Hex(rgb uint32) Color { return Color{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255} } //nolint:gosec // one byte each

// RGBA returns a color with parts from 0 to 1.
func RGBA(r, g, b, a float32) Color {
	part := func(v float32) uint8 { return uint8(255*min(max(v, 0), 1) + .5) }
	return Color{part(r), part(g), part(b), part(a)}
}

// Alpha returns the color with another alpha, from 0 to 1.
func (c Color) Alpha(a float32) Color {
	c.A = uint8(255*min(max(a, 0), 1) + .5)
	return c
}

// MarshalText returns "#rrggbb", or "#rrggbbaa" if the color is not opaque.
func (c Color) MarshalText() ([]byte, error) {
	if c.A == 255 {
		return fmt.Appendf(nil, "#%02x%02x%02x", c.R, c.G, c.B), nil
	}
	return fmt.Appendf(nil, "#%02x%02x%02x%02x", c.R, c.G, c.B, c.A), nil
}

// UnmarshalText reads what [Color.MarshalText] returns.
func (c *Color) UnmarshalText(text []byte) error {
	s, ok := strings.CutPrefix(string(text), "#")
	v, err := hex.DecodeString(s)
	if !ok || err != nil || len(v) != 3 && len(v) != 4 {
		return fmt.Errorf("the color %q is not like #ff8800", text)
	}
	*c = Color{v[0], v[1], v[2], 255}
	if len(v) == 4 {
		c.A = v[3]
	}
	return nil
}

// Material is a kind of glass. Lengths are in points. Begin with one of the
// [Presets], and change it.
type Material struct {
	// Blur is how far what is behind runs together: 0 is clear.
	Blur float32 `json:"blur"`
	// Depth is the width of the curved edge, and Thickness is how thick the
	// glass is: it bends the light further the thicker it is.
	Depth     float32 `json:"depth"`
	Thickness float32 `json:"thickness"`
	// Refraction is how strongly the glass bends light, from 0, for none, to
	// 2. 1 is window glass.
	Refraction float32 `json:"refraction"`
	// Dispersion is how far the colors of the bent light are apart, from 0
	// to 1.
	Dispersion float32 `json:"dispersion"`
	// Saturation is how colorful what is behind shows. 1 is as it is.
	Saturation float32 `json:"saturation"`
	// Tint colors the glass, as strongly as its alpha says.
	Tint Color `json:"tint"`
	// Darkest and Lightest are the luminance that the glass keeps between,
	// from 0 to 1, whatever is behind it, so that a text on it can be read.
	// For a white text, a Lightest of 0.18 is a contrast of 4.5 to 1.
	Darkest  float32 `json:"darkest"`
	Lightest float32 `json:"lightest"`
	// Shine is the strength of the light on the rim, from 0 to 1, and Light
	// is where it comes from, in degrees clockwise from the top.
	Shine float32 `json:"shine"`
	Light float32 `json:"light"`
	// Shadow is how dark the shadow below the glass is, from 0 to 1.
	Shadow float32 `json:"shadow"`
}

// Regular is for panels and controls with light texts, over anything.
func Regular() Material {
	return Material{
		Blur: 5, Depth: 18, Thickness: 28, Refraction: 1, Dispersion: .4, Saturation: 1.5,
		Tint: Hex(0x10141C).Alpha(.28), Lightest: .16, Shine: .85, Light: 320, Shadow: .3,
	}
}

// Clear hides almost nothing.
func Clear() Material {
	m := Regular()
	m.Blur, m.Thickness, m.Dispersion, m.Saturation = .8, 34, .35, 1.2
	m.Tint, m.Lightest, m.Shine = Hex(0x10141C).Alpha(.1), .2, 1
	return m
}

// Frosted shows only colors of what is behind.
func Frosted() Material {
	m := Regular()
	m.Blur, m.Depth, m.Thickness, m.Dispersion, m.Saturation = 24, 10, 12, 0, 1.8
	m.Tint, m.Lightest, m.Shine = Hex(0x14181F).Alpha(.45), .14, .5
	return m
}

// Light is for dark texts.
func Light() Material {
	m := Regular()
	m.Blur, m.Tint, m.Darkest, m.Lightest, m.Shadow = 9, Hex(0xFFFFFF).Alpha(.45), .5, 1, .22
	return m
}

// Prism splits the light into colors.
func Prism() Material {
	m := Clear()
	m.Blur, m.Depth, m.Thickness, m.Refraction, m.Dispersion = .4, 26, 44, 1.2, 1
	return m
}

// Presets returns the materials of this package by name.
func Presets() map[string]Material {
	return map[string]Material{"regular": Regular(), "clear": Clear(), "frosted": Frosted(), "light": Light(), "prism": Prism()}
}

// Validate returns what is wrong with the material, such as in a file.
func (m Material) Validate() error {
	var errs []error
	for _, v := range []struct {
		name       string
		value, max float32
	}{
		{"blur", m.Blur, 100}, {"depth", m.Depth, 200}, {"thickness", m.Thickness, 200}, {"refraction", m.Refraction, 2},
		{"dispersion", m.Dispersion, 1}, {"saturation", m.Saturation, 4}, {"darkest", m.Darkest, 1}, {"lightest", m.Lightest, 1},
		{"shine", m.Shine, 1}, {"shadow", m.Shadow, 1},
	} {
		if !(v.value >= 0 && v.value <= v.max) {
			errs = append(errs, fmt.Errorf("the %s of glass is from 0 to %v, not %v", v.name, v.max, v.value))
		}
	}
	if !(m.Light >= -360 && m.Light <= 360) {
		errs = append(errs, fmt.Errorf("the light of glass is from -360 to 360, not %v", m.Light))
	}
	if m.Darkest > m.Lightest {
		errs = append(errs, errors.New("the darkest of glass is lighter than its lightest"))
	}
	return errors.Join(errs...)
}

// Adjust is what a user changes about all glass, such as in an options menu.
// The numbers multiply those of the material, from 0 to 2. Begin with
// [AsDesigned].
type Adjust struct {
	Blur       float32 `json:"blur"`
	Refraction float32 `json:"refraction"`
	Dispersion float32 `json:"dispersion"`
	Tint       float32 `json:"tint"`
	// Solid replaces all glass by plain plates, for those who read better
	// without anything behind a text.
	Solid bool `json:"solid"`
}

// AsDesigned changes nothing.
func AsDesigned() Adjust { return Adjust{Blur: 1, Refraction: 1, Dispersion: 1, Tint: 1} }

// Validate returns what is wrong, such as in a save.
func (a Adjust) Validate() error {
	for _, v := range []float32{a.Blur, a.Refraction, a.Dispersion, a.Tint} {
		if !(v >= 0 && v <= 2) {
			return fmt.Errorf("glass is adjusted by 0 to 2, not %v", v)
		}
	}
	return nil
}

// Apply returns the material as the user wants it.
func (a Adjust) Apply(m Material) Material {
	m.Blur *= a.Blur
	m.Refraction = min(m.Refraction*a.Refraction, 2)
	m.Dispersion = min(m.Dispersion*a.Dispersion, 1)
	m.Tint = m.Tint.Alpha(float32(m.Tint.A) / 255 * a.Tint)
	return m
}

// Pane is a piece of glass with round corners.
type Pane struct {
	Material Material
	Bounds   geometry.Rect // in pixels
	Radius   float32       // of the corners, in pixels
	Clip     geometry.Rect // where it can be seen, in pixels; empty is everywhere
	Scale    float32       // pixels of a point
	Opacity  float32       // from 0 to 1
	Plate    Color         // for [DrawPlain]
}

// The shadow is below the glass by some points, and runs out over more.
const (
	shadowDown = 6
	shadowFar  = 22
	rimWidth   = 1.4
)

// steps is the number of places between the edge and the flat middle that the
// way of the light is known for.
const steps = 256

// bend returns how far the light of one color is moved inwards at each
// distance from the edge, from 0 to the depth, for a thickness of 1. high is
// the thickness for a depth of 1. The surface is a rounded step: steep at the
// edge, and flat at the end.
func bend(high, index float64) (out [steps + 1]float32) {
	for i := range out {
		u := 1 - (float64(i)+.5)/(steps+1)
		slope := high * u * u * u * math.Pow(1-u*u*u*u, -.75)
		in := math.Atan(slope)
		out[i] = float32(math.Tan(in - math.Asin(math.Sin(in)/index)))
	}
	return out
}

// indices returns the refractive index for red, green and blue.
func (m *Material) indices() [3]float64 {
	n, apart := .5*float64(m.Refraction), .35*float64(m.Dispersion)
	return [3]float64{1 + n*(1-apart), 1 + n, 1 + n*(1+apart)}
}

// shape knows how far a pixel is from the edge of a pane, in pixels.
type shape struct {
	cx, cy, w, h float32 // center and half of the size
	r            float32
}

func newShape(b geometry.Rect, radius float32) shape {
	c := b.Center()
	w, h := b.Width()/2, b.Height()/2
	return shape{c.X, c.Y, w, h, min(max(radius, 0), w, h)}
}

// distance is negative inside. nx and ny point outwards.
func (s *shape) distance(x, y float32) (d, nx, ny float32) {
	x, y = x-s.cx, y-s.cy
	sx, sy := float32(1), float32(1)
	if x < 0 {
		x, sx = -x, -1
	}
	if y < 0 {
		y, sy = -y, -1
	}
	x, y = x-s.w+s.r, y-s.h+s.r
	switch {
	case x > 0 && y > 0:
		l := float32(math.Sqrt(float64(x*x + y*y)))
		return l - s.r, sx * x / l, sy * y / l
	case x > y:
		return x - s.r, sx, 0
	default:
		return y - s.r, 0, sy
	}
}

// area returns the pixels that a pane changes.
func (p *Pane) area(size image.Rectangle) image.Rectangle {
	b := p.Bounds
	if p.Material.Shadow > 0 {
		far := shadowFar * p.Scale
		b = geometry.Rect{Min: b.Min.Sub(geometry.Pt(far, far)), Max: b.Max.Add(geometry.Pt(far, far+shadowDown*p.Scale))}
	}
	r := outer(b)
	if !p.Clip.IsEmpty() {
		r = r.Intersect(outer(p.Clip))
	}
	return r.Intersect(size)
}

func outer(b geometry.Rect) image.Rectangle {
	down := func(v float32) int { return int(math.Floor(float64(min(max(v, -1e6), 1e6)))) }
	up := func(v float32) int { return int(math.Ceil(float64(min(max(v, -1e6), 1e6)))) }
	return image.Rect(down(b.Min.X), down(b.Min.Y), up(b.Max.X), up(b.Max.Y))
}

func (p *Pane) visible() bool {
	return p.Opacity > 0 && p.Scale > 0 && !p.Bounds.IsEmpty()
}

// shade has what is the same for all pixels of a pane.
type shade struct {
	*Pane
	edge, lens shape
	depth      float32 // in pixels
	lx, ly     float32 // where the light comes from
	rim        float32
}

func newShade(p *Pane) *shade {
	// A corner that is sharper than the curve is wide would have a crease in
	// it, so the curve goes around a wider corner.
	depth := min(p.Material.Depth*p.Scale, p.Bounds.Width()/2, p.Bounds.Height()/2)
	sin, cos := math.Sincos(float64(p.Material.Light) * math.Pi / 180)
	return &shade{
		Pane: p, edge: newShape(p.Bounds, p.Radius), lens: newShape(p.Bounds, max(p.Radius, depth)), depth: depth,
		lx: float32(sin), ly: float32(-cos), rim: max(1, rimWidth*p.Scale),
	}
}

// shine returns the light on the rim at a place d inside of it.
func (s *shade) shine(d, deep, nx, ny float32) float32 {
	toward := nx*s.lx + ny*s.ly
	far := toward
	if toward < 0 {
		far = -.7 * toward // through the glass, on the other side
	}
	line := min(max(s.rim-d, 0), 1)
	u := 1 - deep
	return min(s.Material.Shine*(line*(.14+.86*far*far)+.22*u*u*far*far), 1)
}

// shadow returns how dark the shadow is at a place.
func (s *shade) shadow(x, y float32) float32 {
	if s.Material.Shadow <= 0 {
		return 0
	}
	d, _, _ := s.edge.distance(x, y-shadowDown*s.Scale)
	far := shadowFar * s.Scale
	v := min(max(.5-d/(2*far), 0), 1)
	return s.Material.Shadow * v * v * (3 - 2*v)
}

// press brings what is from 0 to 1 below top. What is dark stays nearly as it
// is, and nothing becomes flat.
func press(v, top float32) float32 { return v * top / (top + v*(1-top)) }

func luminance(c [3]float32) float32 { return .2126*c[0] + .7152*c[1] + .0722*c[2] }

// keep holds a linear color between the darkest and the lightest.
func (m *Material) keep(c [3]float32) [3]float32 {
	if y := luminance(c); m.Lightest < 1 && y > 0 {
		y = min(y, 1)
		to := press(y, m.Lightest)
		// A bright color that becomes dark looks like mud, so it turns gray
		// on the way.
		gray := .7 * (1 - to/y)
		for i := range c {
			c[i] = to * (c[i]/y*(1-gray) + gray)
		}
	}
	if y := luminance(c); m.Darkest > 0 && y < 1 {
		k := 1 - press(1-y, 1-m.Darkest)/(1-y)
		for i := range c {
			c[i] += (1 - c[i]) * k
		}
	}
	return c
}

// Draw draws panes over a picture, the first one first, so that each shows
// those before it. The picture must be opaque.
func Draw(dst *image.RGBA, panes ...Pane) {
	for i := range panes {
		if p := &panes[i]; p.visible() {
			drawOver(dst, p)
		}
	}
}

// lens knows what a pane shows at each place.
type lens struct {
	*shade
	back   *backdrop
	thick  float32 // in pixels
	bends  [3][steps + 1]float32
	tint   [3]float32
	strong float32 // the tint
}

func drawOver(dst *image.RGBA, p *Pane) {
	area := p.area(dst.Rect)
	if area.Empty() {
		return
	}
	m, s := &p.Material, newShade(p)
	l := &lens{
		shade: s, thick: m.Thickness * p.Scale, strong: float32(m.Tint.A) / 255,
		tint: [3]float32{float32(m.Tint.R) / 255, float32(m.Tint.G) / 255, float32(m.Tint.B) / 255},
	}
	far := float32(0)
	for i, n := range m.indices() {
		if s.depth > 0 {
			l.bends[i] = bend(float64(l.thick/s.depth), n)
		}
		far = max(far, l.bends[i][0]*l.thick)
	}
	l.back = newBackdrop(dst, area.Intersect(outer(p.Bounds)), m.Blur*p.Scale, int(far)+2)
	defer l.back.free()
	parallel(area.Min.Y, area.Max.Y, func(y int) {
		row := dst.Pix[dst.PixOffset(area.Min.X, y):dst.PixOffset(area.Max.X, y)]
		fy := float32(y) + .5
		for i := 0; i < len(row); i += 4 {
			fx := float32(area.Min.X+i/4) + .5
			d, _, _ := s.edge.distance(fx, fy)
			cover := min(max(.5-d, 0), 1) * p.Opacity
			rest := 1 - cover
			if cover < 1 {
				rest *= 1 - s.shadow(fx, fy)*p.Opacity
			}
			var c [3]float32
			if cover > 0 {
				c = l.color(fx, fy, d)
			}
			for k, v := range c {
				row[i+k] = uint8(float32(row[i+k])*rest + 255*v*cover + .5)
			}
		}
	})
}

// color returns what the glass shows at a place, d outside of its edge, with
// the light on it.
func (l *lens) color(x, y, d float32) [3]float32 {
	m := &l.Material
	ld, nx, ny := l.lens.distance(x, y)
	deep := float32(1)
	if l.depth > 0 {
		deep = min(max(-ld/l.depth, 0), 1)
	}
	var c [3]float32
	if at := int(deep * steps); deep < 1 && m.Refraction > 0 {
		part := deep*steps - float32(at)
		for k := range c {
			move := l.thick * (l.bends[k][at]*(1-part) + l.bends[k][min(at+1, steps)]*part)
			c[k] = l.back.channel(x-nx*move, y-ny*move, k)
		}
	} else {
		c = l.back.color(x, y)
	}
	gray := luminance(c)
	for k := range c {
		c[k] = max(gray+(c[k]-gray)*m.Saturation, 0)
		if l.strong > 0 {
			g := encode(c[k])
			c[k] = decode(g + (l.tint[k]-g)*l.strong)
		}
	}
	c = m.keep(c)
	light := l.shine(-d, deep, nx, ny)
	for k := range c {
		g := encode(c[k])
		c[k] = g + (1-g)*light
	}
	return c
}

// DrawPlain draws a pane where there is nothing to look through to, such as
// for a program that has only a transparent picture of its widgets: a plate
// with the rim and the shadow of the glass, in the color [Pane.Plate].
func DrawPlain(dst *image.RGBA, p Pane) {
	area, plate := p.area(dst.Rect), p.Plate
	if !p.visible() || area.Empty() {
		return
	}
	s := newShade(&p)
	base := [3]float32{float32(plate.R), float32(plate.G), float32(plate.B)}
	parallel(area.Min.Y, area.Max.Y, func(y int) {
		row := dst.Pix[dst.PixOffset(area.Min.X, y):dst.PixOffset(area.Max.X, y)]
		for i := 0; i < len(row); i += 4 {
			fx, fy := float32(area.Min.X+i/4)+.5, float32(y)+.5
			d, nx, ny := s.edge.distance(fx, fy)
			cover := min(max(.5-d, 0), 1)
			light := s.shine(-d, 1, nx, ny)
			alpha := float32(plate.A)/255 + (1-float32(plate.A)/255)*light
			dark := s.shadow(fx, fy) * (1 - cover)
			alpha *= cover
			over(row[i:i+4:i+4], dark*p.Opacity, alpha*p.Opacity, base, light)
		}
	})
}

func over(pix []uint8, dark, alpha float32, base [3]float32, light float32) {
	rest := (1 - dark) * (1 - alpha)
	for c := range 3 {
		pix[c] = uint8(float32(pix[c])*rest + (base[c]+(255-base[c])*light)*alpha + .5)
	}
	pix[3] = uint8(min(float32(pix[3])*rest+255*(1-rest)+.5, 255))
}

// Names returns the names of the [Presets] in order.
func Names() []string {
	p := Presets()
	names := make([]string, 0, len(p))
	for name := range p {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

package studio

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/presentation/ui/style"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A stored colour is linear, may be brighter than white, and may have an
// alpha. The picker works on the colour as the screen shows it: hue,
// saturation and brightness from 0 to 1. It leaves the strength above white
// and the alpha of each object alone, except when the alpha is dragged.
type hsv struct{ h, s, v float64 }

func toHSV(r, g, b float64) hsv {
	hi, lo := max(r, g, b), min(r, g, b)
	c := hsv{v: hi}
	d := hi - lo
	if hi == 0 || d == 0 {
		return c
	}
	c.s = d / hi
	switch hi {
	case r:
		c.h = math.Mod((g-b)/d+6, 6) / 6
	case g:
		c.h = ((b-r)/d + 2) / 6
	default:
		c.h = ((r-g)/d + 4) / 6
	}
	return c
}

func (c hsv) rgb() (r, g, b float64) {
	part := func(n float64) float64 {
		k := math.Mod(n+c.h*6, 6)
		return c.v * (1 - c.s*max(0, min(1, k, 4-k)))
	}
	return part(5), part(3), part(1)
}

func toLinear(x float64) float32 {
	if x <= .04045 {
		return float32(x / 12.92)
	}
	return float32(math.Pow((x+.055)/1.055, 2.4))
}

func toDisplay(linear float32) float64 {
	x := float64(max(0, min(1, linear)))
	if x <= .0031308 {
		return x * 12.92
	}
	return 1.055*math.Pow(x, 1/2.4) - .055
}

// strength is how much brighter than white a colour is, or 1.
func strength(r, g, b float32) float32 { return max(1, r, g, b) }

func hexOf(r, g, b float32) string {
	s := strength(r, g, b)
	return fmt.Sprintf("#%02X%02X%02X", material.SRGB(r/s), material.SRGB(g/s), material.SRGB(b/s))
}

func shownRGB(r, g, b float32) uint32 {
	s := strength(r, g, b)
	return uint32(material.SRGB(r/s))<<16 | uint32(material.SRGB(g/s))<<8 | uint32(material.SRGB(b/s))
}

func colourOf(v core.Value) (c [4]float32) {
	if v.Kind() == core.KindVec4 {
		return v.Vec4()
	}
	rgb := v.Vec3()
	return [4]float32{rgb[0], rgb[1], rgb[2], 1}
}

func colourValue(k core.ValueKind, c [4]float32) core.Value {
	if k == core.KindVec4 {
		return core.Vec4Value(c)
	}
	return core.Vec3Value([3]float32{c[0], c[1], c[2]})
}

// withRGB replaces the colour of a value but not its strength or alpha.
func withRGB(f *core.FieldSchema, old core.Value, rgb [3]float32) core.Value {
	c := colourOf(old)
	s := strength(c[0], c[1], c[2])
	for i := range 3 {
		c[i] = rgb[i] * s
		if f.HasMax {
			c[i] = min(c[i], float32(f.Max))
		}
	}
	return colourValue(old.Kind(), c)
}

// colourBox is the colour picker, the body of a popup.
type colourBox struct {
	of    partKey
	f     core.FieldSchema
	at    hsv
	alpha float64
	last  core.Value // what at was made from; another value replaces it
	focus int        // of the keyboard: the area, brightness, alpha
	hex   lineEdit
	typed bool   // the hex field is being typed in
	first string // the colour at the start, and the one kept last
	kept  string
	img   *image.RGBA
	parts [3]image.Rectangle
}

// paintSwatch draws a colour as a field that opens the picker.
func (e *studio) paintSwatch(p painter, r image.Rectangle, ct *world.ComponentType, whole, f *core.FieldSchema, v core.Value, mixed bool, key partKey) {
	c := colourOf(v)
	text := hexOf(c[0], c[1], c[2])
	if mixed {
		text = "Mixed"
	}
	in := p.well(r, false)
	mid := (r.Min.Y + r.Max.Y) / 2
	p.box(image.Rect(in.Min.X-4, mid-8, in.Min.X+12, mid+8), 3, shownRGB(c[0], c[1], c[2]), theme.Bevel)
	p.text(image.Rect(in.Min.X+20, in.Min.Y, in.Max.X, in.Max.Y), text, theme.Small, theme.Bright, false)
	name := fieldLabel(ct.Name(), whole)
	if key.item > 0 {
		name = fmt.Sprintf("%s %d", name, key.item)
	}
	p.register(r, button{name: name, role: "combobox", field: partID(ct.Name(), whole, key), value: text, tip: fieldTip(ct.Name(), whole), do: func() {
		if err := e.partsBlocked(); err != nil {
			e.fail(err)
			return
		}
		e.showBody(name, image.Pt(r.Max.X-colourWidth-20, r.Max.Y+2), &colourBox{of: key, f: *f})
		e.valuesMenu()
	}})
}

const colourWidth = 236

// value is the colour in the document, or in the drag that shows.
func (c *colourBox) value(e *studio) (core.Value, bool) {
	t, err := e.newPartEdit(c.of)
	if err != nil {
		return core.Value{}, false
	}
	id := e.subject().id
	v := t.old[id]
	if g := e.componentGesture(); g != nil && g.part != nil && g.part.key == c.of {
		v = g.part.now[id]
	}
	v, err = t.item(v)
	return v, err == nil
}

func (c *colourBox) sync(v core.Value) {
	if v == c.last {
		return
	}
	c.last = v
	rgb := colourOf(v)
	s := strength(rgb[0], rgb[1], rgb[2])
	was := c.at
	c.at = toHSV(toDisplay(rgb[0]/s), toDisplay(rgb[1]/s), toDisplay(rgb[2]/s))
	// Black and grey have no hue, and black no saturation: keep the old ones.
	if c.at.s == 0 {
		c.at.h = was.h
	}
	if c.at.v == 0 {
		c.at.s = was.s
	}
	c.alpha = float64(rgb[3])
	if !c.typed {
		c.hex = startLine(hexOf(rgb[0], rgb[1], rgb[2]))
	}
}

// change is what at and alpha make of an old value.
func (c *colourBox) change(part int) func(core.Value) (core.Value, error) {
	r, g, b := c.at.rgb()
	rgb := [3]float32{toLinear(r), toLinear(g), toLinear(b)}
	alpha := float32(c.alpha)
	return func(old core.Value) (core.Value, error) {
		if part == 2 {
			v := colourOf(old)
			v[3] = alpha
			return colourValue(old.Kind(), v), nil
		}
		return withRGB(&c.f, old, rgb), nil
	}
}

// aim moves the part of the picker under the pointer.
func (c *colourBox) aim(part int, pt image.Point) {
	r := c.parts[part]
	x := max(0, min(1, float64(pt.X-r.Min.X)/float64(r.Dx())))
	y := 1 - max(0, min(1, float64(pt.Y-r.Min.Y)/float64(r.Dy())))
	switch part {
	case 0:
		c.at.h, c.at.s = min(x, .9999), y
		if c.at.v == 0 {
			c.at.v = 1 // a black colour shows no hue
		}
	case 1:
		c.at.v = y
	case 2:
		c.alpha = math.Round(y*100) / 100
	}
}

// drag follows the pointer, as one gesture and so one undo step.
func (c *colourBox) drag(e *studio, part int, pt image.Point) {
	c.focus, c.typed = part, false
	e.beginPart(c.of, pt, false, func(t *partEdit) {
		t.slide = func(pt image.Point) error {
			c.aim(part, pt)
			err := e.try(t, c.change(part))
			if v, bad := t.item(t.now[e.subject().id]); bad == nil && t.key.item == 0 {
				c.last = v
				rgb := colourOf(v)
				c.hex = startLine(hexOf(rgb[0], rgb[1], rgb[2]))
			}
			return err
		}
	})
}

func (c *colourBox) set(e *studio, part int) {
	at, alpha := c.at, c.alpha
	e.setPart(c.of, "", c.change(part))
	if v, ok := c.value(e); ok {
		c.sync(v)
		c.at, c.alpha = at, alpha // rounding must not turn the hue
	}
}

// apply takes the typed hex, if it is one.
func (c *colourBox) apply(e *studio) {
	if !c.typed {
		return
	}
	rgb, ok := material.ParseHex(strings.TrimSpace(c.hex.text))
	if !ok {
		e.fail(fmt.Errorf("Enter six hex digits, for example #F0A050"))
		return
	}
	c.typed = false
	e.setPart(c.of, "", func(old core.Value) (core.Value, error) { return withRGB(&c.f, old, rgb), nil })
}

func (c *colourBox) leave(e *studio) {
	if _, ok := material.ParseHex(strings.TrimSpace(c.hex.text)); ok {
		c.apply(e)
	}
}

func (c *colourBox) text(e *studio, r rune) {
	if !c.typed {
		c.hex.all, c.typed = true, true
	}
	if err := c.hex.insert(string(r), 9); err != nil {
		e.fail(err)
	}
}

func (c *colourBox) arrows(k platform.Key) (dx, dy float64) {
	switch k {
	case platform.KeyLeft:
		return -1, 0
	case platform.KeyRight:
		return 1, 0
	case platform.KeyUp:
		return 0, 1
	case platform.KeyDown:
		return 0, -1
	}
	return 0, 0
}

func (c *colourBox) key(e *studio, k platform.Key, ctrl bool) {
	if e.drag != nil {
		return
	}
	switch k {
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if c.typed {
			c.apply(e)
		} else {
			e.closeMenu()
		}
		return
	case platform.KeyTab:
		c.typed = false
		n := 2
		if c.f.Kind == core.KindVec4 {
			n = 3
		}
		c.focus = (c.focus + 1) % n
		return
	}
	if dx, dy := c.arrows(k); !c.typed && !ctrl && (dx != 0 || dy != 0) {
		step := func(v, d float64) float64 { return max(0, min(1, v+d/50)) }
		switch c.focus {
		case 0:
			c.at.h, c.at.s = math.Mod(c.at.h+dx/60+1, 1), step(c.at.s, dy)
		case 1:
			c.at.v = step(c.at.v, dx+dy)
		case 2:
			c.alpha = step(c.alpha, dx+dy)
		}
		c.set(e, c.focus)
		return
	}
	was := c.hex.text
	if _, err := e.lineKey(&c.hex, k, ctrl, 9); err != nil {
		e.fail(err)
	}
	c.typed = c.typed || c.hex.text != was
}

// wheel is the hue across and the saturation up, at full brightness.
func (c *colourBox) wheel(size image.Point) *image.RGBA {
	if c.img == nil || c.img.Rect.Size() != size {
		c.img = image.NewRGBA(image.Rectangle{Max: size})
		for y := range size.Y {
			for x := range size.X {
				r, g, b := hsv{float64(x) / float64(size.X), 1 - float64(y)/float64(max(1, size.Y-1)), 1}.rgb()
				c.img.SetRGBA(x, y, color.RGBA{byte(r*255 + .5), byte(g*255 + .5), byte(b*255 + .5), 255})
			}
		}
	}
	return c.img
}

func (c *colourBox) paint(e *studio, p painter, m *popup) {
	v, ok := c.value(e)
	if !ok {
		e.menu = nil
		return
	}
	c.sync(v)
	c.remember(e, v)
	const high, strip = 150, 18
	hasAlpha := c.f.Kind == core.KindVec4
	r := p.sheet(m, image.Pt(colourWidth, high+10+ctlH+22+28))
	area := image.Rect(r.Min.X, r.Min.Y, r.Max.X-strip-10, r.Min.Y+high)
	if hasAlpha {
		area.Max.X -= strip + 10
	}
	bright := image.Rect(area.Max.X+10, area.Min.Y, area.Max.X+10+strip, area.Max.Y)
	c.parts = [3]image.Rectangle{area, bright, bright.Add(image.Pt(strip+10, 0))}
	ring := func(part int) {
		if c.focus == part && !c.typed {
			outline(p.fill, c.parts[part].Inset(-2), theme.Jade, 1)
		}
	}
	ring(0)
	p.picture(area, c.wheel(p.px(area).Size()))
	x, y := area.Min.X+int(c.at.h*float64(area.Dx())), area.Max.Y-int(c.at.s*float64(area.Dy()))
	x, y = max(area.Min.X+6, min(area.Max.X-6, x)), max(area.Min.Y+6, min(area.Max.Y-6, y))
	r0, g0, b0 := c.at.rgb()
	p.box(image.Rect(x-6, y-6, x+6, y+6), 6, theme.Coal, theme.Coal)
	p.box(image.Rect(x-5, y-5, x+5, y+5), 5, theme.Bright, theme.Bright)
	now := color.NRGBA{byte(r0*255 + .5), byte(g0*255 + .5), byte(b0*255 + .5), 255}
	rgb := uint32(now.R)<<16 | uint32(now.G)<<8 | uint32(now.B)
	p.box(image.Rect(x-4, y-4, x+4, y+4), 4, rgb, rgb)
	mark := func(r image.Rectangle, share float64) {
		y := r.Max.Y - int(share*float64(r.Dy()))
		y = max(r.Min.Y+2, min(r.Max.Y-2, y))
		p.box(image.Rect(r.Min.X-3, y-3, r.Max.X+3, y+3), 3, theme.Bright, theme.Coal)
	}
	ring(1)
	fr, fg, fb := hsv{c.at.h, c.at.s, 1}.rgb()
	p.styled(bright, style.Style{Fill: style.Brush{Top: color.NRGBA{byte(fr*255 + .5), byte(fg*255 + .5), byte(fb*255 + .5), 255}, Bottom: color.NRGBA{A: 255}}})
	mark(bright, c.at.v)
	register := func(part int, field, name, value, tip string) {
		p.register(c.parts[part], button{name: name, role: "slider", field: "menu/colour/" + field, value: value, tip: tip,
			begin: func(pt image.Point) { c.drag(e, part, pt) }, do: func() { c.focus, c.typed = part, false }})
	}
	register(0, "area", "Hue and saturation", fmt.Sprintf("%.0f°, %.0f%%", c.at.h*360, c.at.s*100), "")
	register(1, "brightness", "Brightness", fmt.Sprintf("%.0f%%", c.at.v*100), "")
	if hasAlpha {
		ring(2)
		a := c.parts[2]
		p.styled(a, style.Style{Fill: style.Brush{Top: now, Bottom: style.RGB(theme.Coal)}})
		mark(a, c.alpha)
		register(2, "alpha", "Alpha", fmt.Sprintf("%.0f%%", c.alpha*100), "")
	}
	y = area.Max.Y + 10
	p.box(image.Rect(r.Min.X, y, r.Min.X+ctlH, y+ctlH), 4, rgb, theme.Bevel)
	field := image.Rect(r.Min.X+ctlH+8, y, r.Min.X+ctlH+8+96, y+ctlH)
	in := p.well(field, c.typed)
	if c.typed {
		p.line(in, &c.hex)
	} else {
		p.own().text(in, c.hex.text, theme.Small, theme.Bright, false)
	}
	p.register(field, button{name: "Hex colour", role: "textbox", field: "menu/colour/hex", value: c.hex.text, editing: c.typed, do: func() { c.typed, c.hex.all = true, true }})
	if hasAlpha {
		p.put(image.Rect(field.Max.X+6, y, r.Max.X, y+ctlH), fmt.Sprintf("Alpha %.0f%%", c.alpha*100), theme.Small, theme.Soft, false, alignRight)
	}
	note := "Drag, or type six hex digits"
	if col := colourOf(v); strength(col[0], col[1], col[2]) > 1 {
		note = fmt.Sprintf("%s times brighter than white", shortNumber(float64(strength(col[0], col[1], col[2]))))
	}
	p.text(image.Rect(r.Min.X, y+ctlH+3, r.Max.X, y+ctlH+21), note, theme.Caption, theme.Quiet, false)
	c.paintRecent(e, p, image.Rect(r.Min.X, y+ctlH+26, r.Max.X, y+ctlH+48))
}

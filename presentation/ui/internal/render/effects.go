package render

import (
	"image"
	"reflect"
	"slices"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// EffectRenderer paints effects. It is a [textfx.Renderer] but for tests.
type EffectRenderer interface {
	Draw(t *textfx.Text, effects []textfx.Effect, now time.Duration) (*image.RGBA, image.Point)
}

// The effects engine. Tests replace it.
var (
	NewEffectRenderer = func() EffectRenderer { return new(textfx.Renderer) }
	EffectsAnimated   = textfx.Animated
	EffectsReach      = textfx.Reach
)

// TextSettings are how a text is shown besides its effects.
type TextSettings struct {
	Antialias textfx.Antialias
	NoEffects bool // the text is plain, in its [PlainColor]
}

// EffectPainter draws a text with effects and keeps the pictures, so that one
// that stays the same is painted only once. The zero value is ready to use.
type EffectPainter struct {
	kept    []*effectPicture // the last used first
	start   time.Time        // when the text first showed
	painted geometry.Insets
}

// effectPicture is a text as it was last painted.
type effectPicture struct {
	layout   LetterLayout
	letters  *textfx.Text // nil if they are more than the engine can paint
	renderer EffectRenderer

	given   []textfx.Effect // as they came, and a copy in case they change
	effects []textfx.Effect
	now     time.Duration
	drawn   bool
	picture *image.RGBA
	offset  image.Point
}

// maxPictures bounds what is kept for a text that moves. At most scales its
// corner falls on as many places within a pixel, or fewer.
const maxPictures = 4

// The largest picture that the effects engine paints, in pixels.
const (
	maxPictureSide = 8192
	maxPictureArea = 1 << 24
)

// Draw draws lines, which stand in bounds. It returns false if the text needs
// no engine, the canvas cannot show its pictures or the text is too large for
// them, and draws nothing then: the text has to be drawn plainly, in its
// [PlainColor]. animated reports that the text needs another frame, which it
// does only where it can be seen.
func (p *EffectPainter) Draw(ctx widget.Context, canvas widget.Canvas, bounds geometry.Rect, lines []TextLine, style widget.TextStyle, effects []textfx.Effect, settings TextSettings) (ok, animated bool) {
	if settings.NoEffects {
		style.Color, effects = PlainColor(effects, style.Color), nil
	}
	if len(effects) == 0 && settings.Antialias == textfx.Normal {
		p.Plain()
		return false, false
	}
	d, ok := canvas.(widget.ScaledImageDrawer)
	if !ok {
		p.painted = geometry.Insets{}
		return false, false
	}
	p.painted = effectOverflow(effects, bounds.Size())
	if !canvas.ClipBounds().Intersects(bounds.Inset(p.painted.Negate()).Translate(canvas.TransformOffset())) {
		return true, false
	}

	var now time.Duration
	if ctx != nil {
		t := ctx.Now()
		if p.start.IsZero() {
			p.start = t
		}
		if animated = EffectsAnimated(effects); animated {
			now = t.Sub(p.start)
		}
	}
	scale := d.DeviceScale()
	layout, corner := NewLetterLayout(canvas, scale, bounds, lines, style)
	layout.antialias = settings.Antialias
	e := p.picture(layout)
	if e.letters == nil {
		p.painted = geometry.Insets{}
		return false, false
	}
	if e.letters.Color != style.Color {
		e.letters.Color, e.drawn = style.Color, false
	}
	if !e.drawn || e.now != now || !e.same(effects) {
		e.picture, e.offset = e.renderer.Draw(e.letters, effects, now)
		e.given, e.effects, e.now, e.drawn = effects, cloneEffects(effects), now, true
	}
	if e.picture != nil {
		at := corner.Add(e.offset)
		d.DrawScaledImage(e.picture, geometry.Pt(float32(at.X)/scale, float32(at.Y)/scale).Sub(canvas.TransformOffset()), scale)
	}
	return true, animated
}

// picture returns what is kept for a layout, or new letters for it.
func (p *EffectPainter) picture(layout LetterLayout) *effectPicture {
	i := slices.IndexFunc(p.kept, func(e *effectPicture) bool { return e.layout.Equal(layout) })
	if i < 0 {
		p.kept = slices.DeleteFunc(p.kept, func(e *effectPicture) bool { return !e.layout.sameText(layout) })
		if len(p.kept) == maxPictures {
			p.kept = p.kept[:maxPictures-1]
		}
		p.kept = append(p.kept, newEffectPicture(layout, p.painted))
		i = len(p.kept) - 1
	}
	e := p.kept[i]
	copy(p.kept[1:i+1], p.kept[:i])
	p.kept[0] = e
	return e
}

// newEffectPicture makes the letters of a layout, for effects that reach that
// far.
func newEffectPicture(layout LetterLayout, reach geometry.Insets) *effectPicture {
	e := &effectPicture{layout: layout}
	if layout.height() > maxPictureSide {
		return e // without painting thousands of glyphs
	}
	letters, fine := layout.Text(), layout.fine()
	var ink image.Rectangle
	for _, l := range letters.Letters {
		ink = ink.Union(l.Mask.Rect)
	}
	width, height := ink.Dx()/fine, ink.Dy()/fine
	wide := min(width+int(reach.Horizontal()*layout.scale), maxPictureSide)
	if width <= maxPictureSide && height <= min(maxPictureSide, maxPictureArea/max(wide, 1)) {
		e.letters, e.renderer = letters, NewEffectRenderer()
	}
	return e
}

// PlainColor returns the color of a text that cannot have its effects: that of
// the last fill, or the one it has without them.
func PlainColor(effects []textfx.Effect, text widget.Color) widget.Color {
	for _, e := range slices.Backward(effects) {
		if f, ok := effectValue(e).(textfx.Fill); ok {
			if len(f.Paint.Colors) > 0 {
				return f.Paint.Colors[0]
			}
			break
		}
	}
	return text
}

// Overflow returns how far effects paint outside a text of a size, or did when
// the painter last drew, whichever is more.
func (p *EffectPainter) Overflow(effects []textfx.Effect, size geometry.Size) geometry.Insets {
	return p.painted.Max(effectOverflow(effects, size))
}

// Plain tells that the text has no effects, or is not drawn at all. It frees
// the pictures.
func (p *EffectPainter) Plain() { p.kept, p.painted = nil, geometry.Insets{} }

// effectOverflow adds a point to the reach, for a text that is moved to whole
// pixels.
func effectOverflow(effects []textfx.Effect, size geometry.Size) geometry.Insets {
	if len(effects) == 0 {
		return geometry.Insets{}
	}
	return EffectsReach(effects, size).Max(geometry.Insets{}).Add(geometry.UniformInsets(1))
}

// same reports whether effects are those that the picture shows.
func (e *effectPicture) same(effects []textfx.Effect) bool {
	if len(effects) != len(e.effects) {
		return false
	}
	// Functions cannot be compared, so the list that holds them must be the same.
	list := len(effects) == 0 || &effects[0] == &e.given[0]
	for i, x := range effects {
		x = effectValue(x)
		if f, ok := x.(textfx.Func); ok && list {
			if old, ok := e.effects[i].(textfx.Func); !ok || f.Reach != old.Reach || f.Animated != old.Animated {
				return false
			}
		} else if !reflect.DeepEqual(x, e.effects[i]) {
			return false
		}
	}
	return true
}

// cloneEffects returns a copy that stays the same if effects are changed in
// place.
func cloneEffects(effects []textfx.Effect) []textfx.Effect {
	all := make([]textfx.Effect, len(effects))
	for i, e := range effects {
		all[i] = effectValue(e)
		v := reflect.ValueOf(all[i])
		if v.Kind() != reflect.Struct {
			continue
		}
		c := reflect.New(v.Type()).Elem()
		c.Set(v)
		for j := range v.NumField() {
			if v.Field(j).Type() == reflect.TypeFor[textfx.Paint]() {
				paint := c.Field(j).Addr().Interface().(*textfx.Paint)
				paint.Colors, paint.Stops = slices.Clone(paint.Colors), slices.Clone(paint.Stops)
			}
		}
		all[i] = c.Interface().(textfx.Effect)
	}
	return all
}

// effectValue returns what an effect points to, if it is a pointer.
func effectValue(e textfx.Effect) textfx.Effect {
	if v := reflect.ValueOf(e); v.Kind() == reflect.Pointer && !v.IsNil() {
		if x, ok := v.Elem().Interface().(textfx.Effect); ok {
			return x
		}
	}
	return e
}

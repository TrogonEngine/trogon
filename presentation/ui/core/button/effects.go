package button

import (
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Effects paints the label with effects, the first at the bottom. They do not
// change the layout, and they work like those of a primitives.TextWidget. The
// painter must draw the label with DrawText of the canvas it is given.
func Effects(effects ...textfx.Effect) Option {
	return func(c *config) {
		c.effects = slices.Clone(effects)
	}
}

// EffectsReadonlySignal binds the effects of the label to a read-only signal.
// When set, the signal value takes precedence over [Effects].
func EffectsReadonlySignal(sig state.ReadonlySignal[[]textfx.Effect]) Option {
	return func(c *config) {
		c.readonlyEffectsSignal = sig
	}
}

// Antialias sets how smooth the edges of the label and of its effects are,
// instead of what the window says. See primitives.TextWidget.Antialias.
func Antialias(a textfx.Antialias) Option {
	return func(c *config) {
		c.antialias = &a
	}
}

// AntialiasReadonlySignal binds the antialiasing of the label to a read-only
// signal. When set, the signal value takes precedence over [Antialias].
func AntialiasReadonlySignal(sig state.ReadonlySignal[textfx.Antialias]) Option {
	return func(c *config) {
		c.readonlyAntialiasSignal = sig
	}
}

// textSettings returns those of the window, with what the button chooses
// itself.
func (c *config) textSettings(ctx widget.Context) primitives.TextSettings {
	s := primitives.TextSettingsOf(ctx)
	if c.readonlyAntialiasSignal != nil {
		s.Antialias = c.readonlyAntialiasSignal.Get()
	} else if c.antialias != nil {
		s.Antialias = *c.antialias
	}
	return s
}

// ResolvedEffects returns the current effects.
func (c *config) ResolvedEffects() []textfx.Effect {
	if c.readonlyEffectsSignal != nil {
		return c.readonlyEffectsSignal.Get()
	}
	return c.effects
}

// PaintOverflow returns how far the effects reach outside the button.
// Implements [widget.PaintOverflower].
func (w *Widget) PaintOverflow() geometry.Insets {
	return w.label.Overflow(w.cfg.ResolvedEffects(), w.Bounds().Size())
}

// labelCanvas paints the texts of a button painter with effects, so that they
// work with the painters of all themes.
type labelCanvas struct {
	widget.Canvas
	w        *Widget
	ctx      widget.Context
	effects  []textfx.Effect
	settings primitives.TextSettings
	drawn    bool
}

// DrawText draws the label.
func (c *labelCanvas) DrawText(text string, bounds geometry.Rect, fontSize float32, color widget.Color, bold bool, align widget.TextAlign) {
	style := widget.TextStyle{FontSize: fontSize, Color: color, Bold: bold, Align: align}
	ok, animated := c.w.label.Draw(c.ctx, c.Canvas, bounds, []render.TextLine{{Text: text, Bounds: bounds}}, style, c.effects, render.TextSettings(c.settings))
	c.drawn = true
	if !ok {
		c.Canvas.DrawText(text, bounds, fontSize, render.PlainColor(c.effects, color), bold, align)
		return
	}
	if !animated {
		return
	}
	c.w.SetNeedsRedraw(true)
	if sched, ok := c.ctx.(widget.AnimationScheduler); ok {
		sched.ScheduleAnimationFrame()
	} else {
		c.ctx.InvalidateRect(c.w.Bounds())
	}
}

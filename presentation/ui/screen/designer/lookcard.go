package designer

import (
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// lookCard is the closed picker: a picture of the look that the text has, its
// name and its preset. It opens the menu, and the left and the right arrow go
// through the looks.
type lookCard struct {
	widget.WidgetBase
	p       *lookPanel
	ctx     widget.Context // of the last frame
	hovered bool
	pressed bool
}

const (
	cardPicture = 64
	cardName    = 30
)

func newLookCard(p *lookPanel) *lookCard {
	c := &lookCard{p: p}
	c.SetVisible(true)
	c.SetEnabled(true)
	return c
}

// withSteps puts the buttons for the look before and after on the card.
func (c *lookCard) withSteps() widget.Widget {
	s := c.p.s
	_, before := s.tool("ui-previous", "Previous look", func() { c.p.step(-1) }, nil)
	_, after := s.tool("ui-next", "Next look", func() { c.p.step(1) }, nil)
	at := func(w widget.Widget, a primitives.Anchor) widget.Widget {
		return primitives.Sized(w, primitives.Hug(), primitives.Hug()).Anchor(a).Offset(2, 2)
	}
	return primitives.Sized(primitives.Stack(primitives.Sized(c, primitives.Fill(), primitives.Fill()),
		at(before, primitives.AnchorBottomLeft), at(after, primitives.AnchorBottomRight)), primitives.Fill(), primitives.Fixed(cardPicture+cardName))
}

// IsFocusable lets the keys reach the card.
func (c *lookCard) IsFocusable() bool { return c.IsVisible() && c.IsEnabled() }

// Layout takes all the space that there is.
func (c *lookCard) Layout(_ widget.Context, l geometry.Constraints) geometry.Size {
	return l.Constrain(geometry.Sz(200, cardPicture+cardName))
}

// Draw draws the picture over the name.
func (c *lookCard) Draw(ctx widget.Context, canvas widget.Canvas) {
	c.ctx = ctx
	p, s, b := c.p, c.p.s, c.Bounds()
	on, accent := s.color("onSurface"), s.accent()
	canvas.DrawRoundRect(b, on.WithAlpha(.06), previewRadius+1)
	look := p.ed.Look()
	pic := picture{bounds: geometry.NewRect(b.Min.X+1, b.Min.Y+1, b.Width()-2, cardPicture), key: "look "}
	name, preset := "None", "" //nolint:goconst // a label
	if look != nil {
		name, pic.key = look.Type, "now "+look.String()
		pic.look = func() *screen.Node { return look }
		preset = look.Get("preset").Text
	}
	for k := range p.previews.kept { // the settings before
		if k != pic.key && strings.HasPrefix(k, "now ") {
			delete(p.previews.kept, k)
		}
	}
	if again, _ := p.previews.draw(ctx, canvas, pic); again {
		c.SetNeedsRedraw(true)
	}

	border, width := on.WithAlpha(.14), float32(1)
	switch {
	case c.IsFocused() || p.menu != nil:
		border, width = accent, 1.5
	case c.hovered:
		border = on.WithAlpha(.35)
	}
	canvas.StrokeRoundRect(b.Expand(-.5), border, previewRadius+1, width)

	// The icon, the name, the preset and the arrow stand together in the middle.
	room := geometry.Rect{Min: geometry.Pt(b.Min.X+toolSize+4, b.Min.Y+1+cardPicture), Max: geometry.Pt(b.Max.X-toolSize-4, b.Max.Y)}
	if preset != "" {
		preset = " · " + preset
	}
	const before, arrow = 20, 14
	long, more := render.TextWidth(ctx, name, rowFont, true), render.TextWidth(ctx, preset, rowFont, false)
	x := round(max(room.Min.X, room.Center().X-(before+long+more+arrow)/2))
	icon := named("kind-none")
	if look != nil {
		icon = p.ed.icon(look.Type)
	}
	icon.paint(canvas, geometry.NewRect(x, room.Min.Y, iconSize, room.Height()), 14, on.WithAlpha(.7), accent)
	canvas.PushClip(geometry.Rect{Min: room.Min, Max: geometry.Pt(room.Max.X-arrow, room.Max.Y)})
	canvas.DrawText(name, geometry.NewRect(x+before, room.Min.Y, long+2, room.Height()), rowFont, on, true, widget.TextAlignLeft)
	canvas.DrawText(preset, geometry.NewRect(x+before+long, room.Min.Y, more+2, room.Height()), rowFont, on.WithAlpha(.6), false, widget.TextAlignLeft)
	canvas.PopClip()
	at := geometry.Pt(min(x+before+long+more+arrow-5, room.Max.X-5), room.Center().Y)
	canvas.DrawLine(at.Add(geometry.Pt(-3, -1.5)), at.Add(geometry.Pt(0, 1.5)), on.WithAlpha(.6), 1.5)
	canvas.DrawLine(at.Add(geometry.Pt(0, 1.5)), at.Add(geometry.Pt(3, -1.5)), on.WithAlpha(.6), 1.5)
}

// Event opens the menu, or goes to the next look.
func (c *lookCard) Event(ctx widget.Context, e event.Event) bool {
	switch e := e.(type) {
	case *event.MouseEvent:
		switch {
		case e.MouseType == event.MouseEnter, e.MouseType == event.MouseLeave:
			c.hovered = e.MouseType == event.MouseEnter
			ctx.SetCursor(map[bool]widget.CursorType{true: widget.CursorPointer, false: widget.CursorDefault}[c.hovered])
		case e.Button != event.ButtonLeft:
			return false
		case e.MouseType == event.MousePress:
			c.pressed = true
			ctx.RequestFocus(c)
		case e.MouseType == event.MouseRelease:
			if c.pressed && c.Bounds().Contains(e.Position) {
				c.p.openMenu(ctx, c.ScreenBounds(), "")
			}
			c.pressed = false
		default:
			return false
		}
		c.SetNeedsRedraw(true)
		return true
	case *event.KeyEvent:
		if !c.IsFocused() || e.KeyType == event.KeyRelease || e.Modifiers()&^event.ModShift != 0 {
			return false
		}
		switch e.Key {
		case event.KeyEnter, event.KeyNumpadEnter, event.KeySpace, event.KeyDown, event.KeyUp:
			c.p.openMenu(ctx, c.ScreenBounds(), "")
		case event.KeyLeft:
			c.p.step(-1)
		case event.KeyRight:
			c.p.step(1)
		default:
			if e.Rune <= ' ' || e.Rune == 0x7F {
				return false
			}
			c.p.openMenu(ctx, c.ScreenBounds(), string(e.Rune))
		}
		return true
	}
	return false
}

// Children returns nothing.
func (*lookCard) Children() []widget.Widget { return nil }

// AccessibilityRole returns that of a control with a menu.
func (*lookCard) AccessibilityRole() a11y.Role { return a11y.RoleComboBox }

// AccessibilityLabel returns what is chosen here.
func (*lookCard) AccessibilityLabel() string { return "Look of the text" }

// AccessibilityHint says how to use it.
func (*lookCard) AccessibilityHint() string {
	return "Left and right go through the looks, Enter shows them all"
}

// AccessibilityValue returns the look and its preset.
func (c *lookCard) AccessibilityValue() string {
	look := c.p.ed.Look()
	if look == nil {
		return "None"
	}
	if preset := look.Get("preset").Text; preset != "" {
		return look.Type + ", " + preset
	}
	return look.Type
}

// AccessibilityState returns whether the menu is open.
func (c *lookCard) AccessibilityState() a11y.State {
	return a11y.State{Focused: c.IsFocused(), Expanded: a11y.BoolPtr(c.p.menu != nil)}
}

// AccessibilityActions returns what can be done.
func (*lookCard) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionExpand, a11y.ActionIncrement, a11y.ActionDecrement}
}

// swatch is a preset as a small picture of the first letter. The chosen one
// among them has the focus, and the arrows choose another.
type presetSwatch struct {
	widget.WidgetBase
	p         *lookPanel
	i         int
	name, doc string
	hovered   bool
	pressed   bool
}

const (
	swatchWidth  = 34
	swatchHeight = 34
)

func (p *lookPanel) newSwatch(i int, name, doc string) (*presetSwatch, widget.Widget) {
	w := &presetSwatch{p: p, i: i, name: name, doc: doc}
	w.SetVisible(true)
	w.SetEnabled(true)
	tip := name
	if doc != "" {
		tip += "\n" + doc
	}
	return w, primitives.Sized(p.s.tip(w, tip, popover.Bottom), primitives.Fixed(swatchWidth), primitives.Fixed(swatchHeight))
}

// IsFocusable is true for the chosen one, so that Tab goes over the presets in one
// step.
func (w *presetSwatch) IsFocusable() bool { return w.i == w.p.preset }

// Layout takes the size of a swatch.
func (w *presetSwatch) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(swatchWidth, swatchHeight))
}

// Draw draws the picture, and a frame around the chosen one.
func (w *presetSwatch) Draw(ctx widget.Context, canvas widget.Canvas) {
	p, b := w.p, w.Bounds()
	on, accent := p.s.color("onSurface"), p.s.accent()
	again, _ := p.previews.draw(ctx, canvas, picture{bounds: b.Expand(-3), key: "preset " + p.presetsOf + " " + w.name, short: true, moves: w.hovered, look: func() *screen.Node {
		n := &screen.Node{Type: p.look.Name, OneLine: true}
		usePreset(p.look, n, w.name)
		return n
	}})
	switch {
	case w.i == p.preset:
		canvas.StrokeRoundRect(b.Expand(-1), accent, previewRadius+2, 2)
		if w.IsFocused() {
			canvas.StrokeRoundRect(b.Expand(1), accent.WithAlpha(.4), previewRadius+3, 2)
		}
	case w.hovered:
		canvas.StrokeRoundRect(b.Expand(-1.5), on.WithAlpha(.5), previewRadius+1, 1)
	default:
		canvas.StrokeRoundRect(b.Expand(-2.5), on.WithAlpha(.14), previewRadius, 1)
	}
	if again {
		w.SetNeedsRedraw(true)
		if sched, ok := ctx.(widget.AnimationScheduler); ok {
			sched.ScheduleAnimationFrame()
		}
	}
}

// Event shows the preset while the pointer is on it, and chooses it.
func (w *presetSwatch) Event(ctx widget.Context, e event.Event) bool {
	p := w.p
	switch e := e.(type) {
	case *event.MouseEvent:
		switch {
		case e.MouseType == event.MouseEnter:
			w.hovered = true
			ctx.SetCursor(widget.CursorPointer)
			p.tryPreset(w.i)
		case e.MouseType == event.MouseLeave:
			w.hovered = false
			ctx.SetCursor(widget.CursorDefault)
			p.tryPreset(-1)
		case e.Button != event.ButtonLeft:
			return false
		case e.MouseType == event.MousePress:
			w.pressed = true
		case e.MouseType == event.MouseRelease:
			if w.pressed && w.Bounds().Contains(e.Position) {
				p.choosePreset(ctx, w.i, "")
			}
			w.pressed = false
		default:
			return false
		}
		w.SetNeedsRedraw(true)
		return true
	case *event.KeyEvent:
		if !w.IsFocused() || e.KeyType == event.KeyRelease {
			return false
		}
		to := w.i
		switch e.Key {
		case event.KeyRight, event.KeyDown:
			to++
		case event.KeyLeft, event.KeyUp:
			to--
		case event.KeyHome:
			to = 0
		case event.KeyEnd:
			to = len(p.swatches) - 1
		default:
			return false
		}
		p.choosePreset(ctx, (to+len(p.swatches))%len(p.swatches), "flick preset")
		return true
	}
	return false
}

// Children returns nothing.
func (*presetSwatch) Children() []widget.Widget { return nil }

// AccessibilityRole returns that of one of several.
func (*presetSwatch) AccessibilityRole() a11y.Role { return a11y.RoleRadio }

// AccessibilityLabel returns the name of the preset.
func (w *presetSwatch) AccessibilityLabel() string { return w.name }

// AccessibilityHint says what it looks like.
func (w *presetSwatch) AccessibilityHint() string { return w.doc }

// AccessibilityValue returns nothing.
func (*presetSwatch) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it is the chosen one.
func (w *presetSwatch) AccessibilityState() a11y.State {
	st := a11y.State{Focused: w.IsFocused(), Checked: a11y.CheckedFalse}
	if w.i == w.p.preset {
		st.Checked = a11y.CheckedTrue
	}
	return st
}

// AccessibilityActions returns what can be done.
func (*presetSwatch) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionSelect}
}

var (
	_ widget.Focusable = (*lookCard)(nil)
	_ a11y.Accessible  = (*lookCard)(nil)
	_ widget.Focusable = (*presetSwatch)(nil)
	_ a11y.Accessible  = (*presetSwatch)(nil)
)

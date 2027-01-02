package designer

import (
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// effectList shows the effects of a look in painting order. A drag or Alt with
// the arrows moves one, the eye or Space hides it, and Delete removes it.
type effectList struct {
	widget.WidgetBase
	ed  *Editor // of the look
	s   Style
	ctx widget.Context

	rows  []*spot
	hover int  // row under the pointer, or -1
	eye   bool // whether the pointer is on its eye

	// A drag of the selected row.
	pressed bool
	dragged bool
	from    geometry.Point
	toLocal geometry.Point // from window coordinates
	gap     int            // before which row it would go
}

const (
	effectHeight = 30
	eyeWidth     = 28
	gripWidth    = 14
)

func newEffectList(ed *Editor, s Style) *effectList {
	l := &effectList{ed: ed, s: s, hover: -1}
	l.SetVisible(true)
	l.SetEnabled(true)
	return l
}

func (l *effectList) effects() []*screen.Node {
	if l.ed.file == nil {
		return nil
	}
	return l.ed.file.Root.Kids()
}

// selected returns the index of the selected effect, or -1.
func (l *effectList) selected() int { return slices.Index(l.effects(), l.ed.Selected()) }

// update shows the effects as they are now.
func (l *effectList) update() {
	all := l.effects()
	if len(all) != len(l.rows) {
		l.rows = make([]*spot, len(all))
		for i := range l.rows {
			r := newSpot(a11y.RoleListItem, "", "")
			r.SetParent(l) // who hears about the pointer
			r.state = func() a11y.State {
				return a11y.State{Selected: i == l.selected(), Focused: i == l.selected() && l.IsFocused()}
			}
			l.rows[i] = r
		}
		l.MarkNeedsLayout()
	}
	for i, n := range all {
		l.rows[i].label, l.rows[i].hint = caption(n), ""
		if slices.Contains(l.ed.hidden, i) {
			l.rows[i].hint = "Hidden for now"
		}
	}
	l.hover = min(l.hover, len(all)-1)
	l.SetNeedsRedraw(true)
}

// IsFocusable lets the keys reach the list.
func (l *effectList) IsFocusable() bool { return l.IsVisible() && l.IsEnabled() }

// Layout makes the list as high as its rows.
func (l *effectList) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(240, effectHeight*float32(max(1, len(l.rows)))))
}

func (l *effectList) row(i int) geometry.Rect {
	b := l.Bounds()
	return geometry.NewRect(b.Min.X, b.Min.Y+float32(i)*effectHeight, b.Width(), effectHeight)
}

// Draw draws the rows, and where a dragged one would go.
func (l *effectList) Draw(ctx widget.Context, canvas widget.Canvas) {
	l.ctx = ctx
	s, b := l.s, l.Bounds()
	on, accent := s.color("onSurface"), s.accent()
	canvas.DrawRoundRect(b, on.WithAlpha(.05), 6)
	all, selected := l.effects(), l.selected()
	if len(all) == 0 {
		canvas.DrawText("Nothing yet. Add an effect below.", b, rowFont, on.WithAlpha(.6), false, widget.TextAlignCenter)
	}
	origin := l.ScreenBounds().Min
	for i, n := range all {
		r := l.row(i)
		if i < len(l.rows) {
			l.rows[i].place(r.Translate(origin.Sub(b.Min)))
		}
		hidden := slices.Contains(l.ed.hidden, i)
		inner := r.Expand(-1)
		switch {
		case i == selected:
			canvas.DrawRoundRect(inner, accent.WithAlpha(.2), 5)
			if l.IsFocused() {
				canvas.StrokeRoundRect(inner.Expand(-.5), accent, 5, 1.5)
			}
		case i == l.hover && !l.dragged:
			canvas.DrawRoundRect(inner, on.WithAlpha(.07), 5)
		}
		strength := float32(1)
		if hidden {
			strength = .45
		}
		if l.dragged && i == selected {
			strength = .5
		}
		grip := on.WithAlpha(.25)
		if i == l.hover || i == selected {
			grip = on.WithAlpha(.55)
		}
		named("ui-grip").paint(canvas, geometry.NewRect(r.Min.X+2, r.Min.Y, gripWidth, r.Height()), 12, grip, grip)
		x := r.Min.X + gripWidth + 5
		l.ed.icon(n.Type).paint(canvas, geometry.NewRect(x, r.Min.Y, iconSize, r.Height()), iconSize, on.WithAlpha(.85*strength), accent.WithAlpha(strength))
		x += iconSize + 8
		canvas.PushClip(geometry.Rect{Min: geometry.Pt(x, r.Min.Y), Max: geometry.Pt(r.Max.X-eyeWidth-2, r.Max.Y)})
		name := geometry.Rect{Min: geometry.Pt(x, r.Min.Y), Max: r.Max}
		canvas.DrawText(n.Type, name, rowFont, on.WithAlpha(.95*strength), false, widget.TextAlignLeft)
		if more := caption(n)[len(n.Type):]; more != "" {
			name.Min.X += round(render.TextWidth(ctx, n.Type, rowFont, false))
			canvas.DrawText(more, name, rowFont, on.WithAlpha(.5*strength), false, widget.TextAlignLeft)
		}
		canvas.PopClip()
		eye, color := "ui-eye", on.WithAlpha(.35)
		if hidden {
			eye, color = "ui-hidden", on.WithAlpha(.8)
		}
		at := l.eyeOf(i)
		if i == l.hover && l.eye {
			canvas.DrawRoundRect(at, on.WithAlpha(.1), 5)
			color = on
		}
		named(eye).paint(canvas, at, iconSize, color, color)
	}
	if l.dragged {
		y := b.Min.Y + float32(l.gap)*effectHeight
		y = min(max(y, b.Min.Y+1), b.Max.Y-1)
		canvas.DrawRoundRect(geometry.NewRect(b.Min.X+4, y-1, b.Width()-8, 2), accent, 1)
		canvas.DrawCircle(geometry.Pt(b.Min.X+4, y), 3, accent)
	}
}

func (l *effectList) eyeOf(i int) geometry.Rect {
	r := l.row(i)
	return geometry.NewRect(r.Max.X-eyeWidth, r.Min.Y+2, eyeWidth-3, r.Height()-4)
}

// Event selects, moves, hides and removes effects.
func (l *effectList) Event(ctx widget.Context, e event.Event) bool {
	switch e := e.(type) {
	case *event.MouseEvent:
		return l.mouse(ctx, e)
	case *event.KeyEvent:
		return l.IsFocused() && e.KeyType != event.KeyRelease && l.key(e)
	}
	return false
}

// HoverChanged forgets the row under the pointer. The rows are widgets too, so
// the list does not hear it otherwise.
func (l *effectList) HoverChanged(ctx widget.Context, inside bool) {
	if !inside {
		l.hover = -1
		ctx.SetCursor(widget.CursorDefault)
		l.SetNeedsRedraw(true)
	}
}

func (l *effectList) mouse(ctx widget.Context, e *event.MouseEvent) bool { //nolint:gocyclo,cyclop // one case after the other
	at := e.Position
	if l.pressed {
		at = e.GlobalPosition.Add(l.toLocal) // a captured pointer is in window coordinates
	}
	b := l.Bounds()
	i := int((at.Y - b.Min.Y) / effectHeight)
	if !b.Contains(at) || i >= len(l.rows) {
		i = -1
	}
	pc, captures := ctx.(widget.PointerCapturer)
	switch e.MouseType {
	case event.MouseMove:
		l.hover, l.eye = i, i >= 0 && l.eyeOf(i).Contains(at)
		if !l.pressed {
			ctx.SetCursor(widget.CursorPointer)
			break
		}
		if d := at.Sub(l.from); d.Y*d.Y > 16 {
			l.dragged = true
		}
		l.gap = min(max(int((at.Y-b.Min.Y)/effectHeight+.5), 0), len(l.rows))
	case event.MousePress:
		if e.Button != event.ButtonLeft || i < 0 {
			return false
		}
		ctx.RequestFocus(l)
		if l.eyeOf(i).Contains(at) {
			l.ed.toggleHidden(i)
			break
		}
		l.ed.Select(l.effects()[i])
		l.pressed, l.dragged, l.from, l.toLocal = true, false, at, at.Sub(e.GlobalPosition)
		if captures {
			pc.CapturePointer(l)
		}
	case event.MouseRelease:
		if !l.pressed || e.Button != event.ButtonLeft {
			return false
		}
		if captures {
			pc.ReleasePointer(l)
		}
		if n := l.selected(); l.dragged && n >= 0 && l.gap != n && l.gap != n+1 {
			_ = l.ed.Move(l.effects()[n], l.ed.file.Root, l.gap) // Message has the error
		}
		l.pressed, l.dragged = false, false
	default:
		return false
	}
	l.SetNeedsRedraw(true)
	return true
}

func (l *effectList) key(e *event.KeyEvent) bool {
	all, i := l.effects(), l.selected()
	mods := e.Modifiers()
	if l.dragged && e.Key == event.KeyEscape {
		l.pressed, l.dragged = false, false
		l.SetNeedsRedraw(true)
		return true
	}
	if len(all) == 0 {
		return false
	}
	to := func(i int) bool { l.ed.Select(all[min(max(i, 0), len(all)-1)]); return true }
	switch {
	case mods == event.ModAlt && (e.Key == event.KeyUp || e.Key == event.KeyDown):
		by := 1
		if e.Key == event.KeyUp {
			by = -1
		}
		_ = l.ed.Shift(by) // Message has the error
		return true
	case mods == event.ModCtrl && e.Key == event.KeyD && i >= 0:
		_ = l.ed.Duplicate()
		return true
	case mods != 0:
		return false
	}
	switch e.Key {
	case event.KeyUp:
		return to(i - 1)
	case event.KeyDown:
		return to(i + 1)
	case event.KeyHome:
		return to(0)
	case event.KeyEnd:
		return to(len(all) - 1)
	case event.KeySpace:
		if i >= 0 {
			l.ed.toggleHidden(i)
		}
		return true
	case event.KeyDelete, event.KeyBackspace:
		if i >= 0 {
			_ = l.ed.Delete()
		}
		return true
	}
	return false
}

// Children returns what only screen readers see as widgets.
func (l *effectList) Children() []widget.Widget {
	all := make([]widget.Widget, len(l.rows))
	for i, r := range l.rows {
		all[i] = r
	}
	return all
}

// AccessibilityRole returns that of a list.
func (*effectList) AccessibilityRole() a11y.Role { return a11y.RoleList }

// AccessibilityLabel returns what is in it.
func (*effectList) AccessibilityLabel() string { return "Effects of the look" }

// AccessibilityHint says how to use it.
func (*effectList) AccessibilityHint() string {
	return "The first is at the bottom. Alt with up and down moves an effect, Space hides it, Delete removes it"
}

// AccessibilityValue returns the selected effect.
func (l *effectList) AccessibilityValue() string {
	if i := l.selected(); i >= 0 {
		return caption(l.effects()[i])
	}
	return ""
}

// AccessibilityState returns whether the list has the focus.
func (l *effectList) AccessibilityState() a11y.State { return a11y.State{Focused: l.IsFocused()} }

// AccessibilityActions returns what can be done.
func (*effectList) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionSelect, a11y.ActionFocus}
}

var (
	_ widget.Focusable    = (*effectList)(nil)
	_ widget.HoverWatcher = (*effectList)(nil)
	_ a11y.Accessible     = (*effectList)(nil)
)

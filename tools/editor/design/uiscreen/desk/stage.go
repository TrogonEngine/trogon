package desk

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// stage is the canvas of the stock designer with the rest on top of it. The
// canvas still draws the screen, and handles sizes and the entries of lists.
type stage struct {
	*primitives.BoxWidget
	d      *Desk
	canvas *designer.Canvas
	g      *gesture
	edit   *edit

	click   time.Time // the last press, for a double-click
	clickAt geometry.Point
}

func newStage(d *Desk) *stage {
	c := d.Canvas()
	s := &stage{d: d, canvas: c, BoxWidget: primitives.Stack(primitives.Sized(c, primitives.Fill(), primitives.Fill()))}
	s.SetSelf(s)
	return s
}

// LayoutFlex makes it take the space there is.
func (*stage) LayoutFlex(bool) widget.Flex { return widget.FlexFill }

// Layout takes all the space there is.
func (s *stage) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	size := c.BiggestFinite(640, 400)
	s.BoxWidget.Layout(ctx, geometry.Tight(size))
	return size
}

func (s *stage) scale() float32 { return max(.01, s.canvas.Zoom()) }

// origin is the corner of the screen in the canvas.
func (s *stage) origin() geometry.Point {
	size, all, k := s.d.ed.Size(), s.canvas.Bounds().Size(), s.scale()
	return geometry.Pt(
		float32(math.Round(float64(all.Width-size.Width*k)/2)),
		float32(math.Round(float64(all.Height-size.Height*k)/2)))
}

// toScreen converts a point of the window to one of the screen being edited.
func (s *stage) toScreen(p geometry.Point) geometry.Point {
	p = p.Sub(s.canvas.ScreenOrigin()).Sub(s.origin())
	return geometry.Pt(p.X/s.scale(), p.Y/s.scale())
}

// shown converts a place on the screen to one in the stage.
func (s *stage) shown(r geometry.Rect) geometry.Rect {
	k, o := s.scale(), s.origin().Add(s.Bounds().Min)
	return geometry.NewRect(r.Min.X*k+o.X, r.Min.Y*k+o.Y, r.Width()*k, r.Height()*k)
}

func (s *stage) contains(window geometry.Point) bool {
	return s.IsScreenOriginValid() && s.ScreenBounds().Contains(window)
}

// quiet is what the canvas gets of a context: the stage captures the pointer
// itself, and wants to know which cursor the canvas would show.
type quiet struct {
	widget.Context
	s      *stage
	cursor widget.CursorType
}

func (q *quiet) SetCursor(c widget.CursorType) { q.cursor = c; q.Context.SetCursor(c) }
func (q *quiet) IsFocused(w widget.Widget) bool {
	return w == widget.Widget(q.s.canvas) || q.Context.IsFocused(w)
}

// give passes a mouse event on to the canvas, at the place it has there.
func (s *stage) give(ctx widget.Context, e *event.MouseEvent) widget.CursorType {
	q := &quiet{Context: ctx, s: s}
	local := *e
	local.Position = e.GlobalPosition.Sub(s.canvas.ScreenOrigin()).Add(s.canvas.Bounds().Min)
	s.canvas.Event(q, &local)
	return q.cursor
}

func (s *stage) giveKey(ctx widget.Context, e *event.KeyEvent) bool {
	return s.canvas.Event(&quiet{Context: ctx, s: s}, e)
}

func (s *stage) capture(ctx widget.Context, on bool) {
	if pc, ok := ctx.(widget.PointerCapturer); ok {
		if on {
			pc.CapturePointer(s)
		} else {
			pc.ReleasePointer(s)
		}
	}
}

// Event edits the screen.
func (s *stage) Event(ctx widget.Context, ev event.Event) bool {
	switch e := ev.(type) {
	case *event.MouseEvent:
		if s.edit != nil && s.g == nil {
			if s.edit.box.Contains(e.GlobalPosition.Sub(s.ScreenOrigin())) {
				return s.BoxWidget.Event(ctx, ev)
			}
			if e.IsPress() {
				s.Commit()
			}
		}
		return s.mouse(ctx, e)
	case *event.KeyEvent:
		if s.edit != nil {
			return s.BoxWidget.Event(ctx, ev)
		}
		if !ctx.IsFocused(s.canvas) || e.KeyType == event.KeyRelease {
			return false
		}
		return s.key(ctx, e)
	}
	return s.BoxWidget.Event(ctx, ev)
}

func (s *stage) mouse(ctx widget.Context, e *event.MouseEvent) bool {
	if s.d.ed.File() == nil || s.d.ed.Err() != nil {
		return false
	}
	switch {
	case e.IsPress() && e.IsLeftButton():
		s.press(ctx, e)
	case (e.IsMove() || e.IsDrag()) && s.g != nil:
		s.drag(ctx, e)
	case e.IsRelease() && s.g != nil:
		s.release(ctx, e)
	default:
		if e.IsLeave() {
			return s.BoxWidget.Event(ctx, e)
		}
		s.give(ctx, e)
	}
	return true
}

const (
	doubleClick = 400 * time.Millisecond
	slack       = 4 // points before a press becomes a drag
)

func (s *stage) press(ctx widget.Context, e *event.MouseEvent) {
	d, p := s.d, s.toScreen(e.GlobalPosition)
	// The canvas shows another cursor over what it handles itself.
	probe := *e
	probe.MouseType, probe.Button, probe.Buttons = event.MouseMove, event.ButtonNone, 0
	cursor := s.give(ctx, &probe)
	ctrl := e.Modifiers().IsCtrl()
	whole := cursor == widget.CursorMove && e.Modifiers().IsShift()
	g := &gesture{from: p, at: p, node: d.deepest(p, nil), ctrl: ctrl, more: ctrl || e.Modifiers().IsShift(), keep: d.selection()}
	twice := s.doubled(e.GlobalPosition)
	if d.passes(p, g.node) || d.main != nil && d.Locked(d.main) && cursor != widget.CursorDefault {
		// The canvas knows no locks: choose here what is below one, and give
		// it neither the press nor the handles of a locked widget.
		ctx.RequestFocus(s.canvas)
		switch {
		case g.node == nil:
			d.Select()
		case g.more:
			d.toggle(g.node)
		case !slices.ContainsFunc(d.Paths(), func(q screen.Path) bool { return within(g.node, q) }):
			d.Select(g.node)
		}
		s.start(ctx, g)
		g.silent = true
		return
	}

	if twice && !g.more && g.node != nil && !d.inLook() && d.typeable(d.ed.File().At(g.node)) {
		// Also on a handle: those of a small text cover it.
		if !slices.Equal(d.main, g.node) || len(d.also) > 0 {
			d.Select(g.node)
		}
		ctx.RequestFocus(s.canvas)
		d.EditText()
		return
	}
	if cursor != widget.CursorDefault && !whole {
		g.kind = yielded
		if len(d.also) > 0 {
			d.Select(d.main)
		}
		s.give(ctx, e)
		s.start(ctx, g)
		return
	}
	if d.inLook() {
		s.give(ctx, e)
		return
	}
	if ctrl {
		ctx.RequestFocus(s.canvas)
		s.start(ctx, g)
		return
	}
	among := g.node != nil && slices.ContainsFunc(d.Paths(), func(q screen.Path) bool { return within(g.node, q) }) && len(d.also) > 0
	if !among {
		g.given = true
		s.give(ctx, e)
		if g.node == nil {
			d.Select()
		}
	} else {
		ctx.RequestFocus(s.canvas)
	}
	s.start(ctx, g)
}

// doubled notes a press and reports whether it is the second one there.
func (s *stage) doubled(at geometry.Point) bool {
	twice := time.Since(s.click) < doubleClick && far(at, s.clickAt) < slack
	s.click, s.clickAt = time.Now(), at
	if twice {
		s.click = time.Time{}
	}
	return twice
}

func far(a, b geometry.Point) float32 { return max(abs(a.X-b.X), abs(a.Y-b.Y)) }

func (s *stage) start(ctx widget.Context, g *gesture) {
	s.g = g
	s.capture(ctx, true)
}

func (s *stage) drag(ctx widget.Context, e *event.MouseEvent) {
	g, d := s.g, s.d
	p := s.toScreen(e.GlobalPosition)
	switch g.kind {
	case yielded:
		s.give(ctx, e)
		return
	case pressing:
		if far(p, g.from)*s.scale() < slack {
			return
		}
		s.click = time.Time{}
		if g.given && d.ed.Selected() != nil { // the canvas forgets its press
			s.giveKey(ctx, event.NewKeyEvent(event.KeyPress, event.KeyEscape, 0, event.ModNone))
		}
		f := d.ed.File()
		movable := g.node != nil && (len(g.node) > 0 || d.isFree(f, f.Root))
		if !movable || g.ctrl || !d.beginMove(g) {
			g.kind = boxing
		}
		if g.kind == boxing && !g.more {
			d.Select()
			g.keep = nil
		}
	}
	switch g.kind {
	case moving:
		d.moveTo(g, p, e.Modifiers().IsCtrl())
		ctx.SetCursor(widget.CursorMove)
	case boxing:
		g.at = p
	}
	s.SetNeedsRedraw(true)
}

func (s *stage) release(ctx widget.Context, e *event.MouseEvent) {
	g, d := s.g, s.d
	s.g = nil
	s.capture(ctx, false)
	switch g.kind {
	case yielded:
		s.give(ctx, e)
	case pressing:
		switch {
		case g.silent:
		case g.ctrl:
			if g.node != nil {
				d.toggle(g.node)
			}
		case len(d.also) > 0 && g.node != nil:
			d.Select(g.node)
		default:
			s.give(ctx, e) // opens the entries of a Dropdown
		}
	case moving:
		d.drop(g)
		ctx.SetCursor(widget.CursorDefault)
	case boxing:
		all := d.enclosed(frame(g.from, s.toScreen(e.GlobalPosition)))
		for _, p := range g.keep {
			if !slices.ContainsFunc(all, func(q screen.Path) bool { return within(p, q) || within(q, p) }) {
				all = append(all, p)
			}
		}
		d.Select(all...)
	}
	s.SetNeedsRedraw(true)
}

// cancel ends what Esc ends: a drag or typing on the canvas.
func (s *stage) cancel(ctx widget.Context) bool {
	if s.edit != nil {
		s.close()
		ctx.RequestFocus(s.canvas)
		return true
	}
	g := s.g
	if g == nil || g.kind == yielded || g.kind == pressing {
		return false
	}
	s.g = nil
	if g.kind != adding {
		s.capture(ctx, false)
	}
	if g.live {
		s.d.ed.Undo()
	}
	s.SetNeedsRedraw(true)
	return true
}

// key runs a key on the selected widgets.
func (s *stage) key(ctx widget.Context, e *event.KeyEvent) bool {
	d := s.d
	if s.g != nil && s.g.kind != yielded {
		return true
	}
	if d.inLook() {
		return s.giveKey(ctx, e)
	}
	if e.Modifiers().IsCtrl() || e.Modifiers().IsSuper() {
		switch e.Key {
		case event.KeyC:
			d.Copy()
		case event.KeyX:
			_ = d.Cut() // Message has the error, here and below
		case event.KeyV:
			_ = d.Paste()
		case event.KeyD:
			_ = d.Duplicate()
		case event.KeyA:
			d.selectAll()
		default:
			return d.historyKey(e) || s.giveKey(ctx, e)
		}
		return true
	}
	many := len(d.also) > 0
	switch e.Key {
	case event.KeyDelete, event.KeyBackspace:
		_ = d.Delete()
		return true
	case event.KeyEscape:
		if many {
			d.Select(d.main)
			return true
		}
	case event.KeyEnter:
		if n := d.ed.Selected(); !many && n != nil && d.typeable(n) {
			d.EditText()
			return true
		}
	case event.KeyLeft, event.KeyRight, event.KeyUp, event.KeyDown:
		if d.main != nil && d.checkLocks() != nil {
			return true
		}
		if many {
			d.nudge(e)
			return true
		}
		if n := d.ed.Selected(); n != nil && d.isFree(d.ed.File(), n) {
			done := s.giveKey(ctx, e)
			d.warnClash()
			return done
		}
	}
	return s.giveKey(ctx, e)
}

// selectAll selects what stands beside the selected widget, or everything in
// the outermost one.
func (d *Desk) selectAll() {
	f := d.ed.File()
	if f == nil {
		return
	}
	in := screen.Path{}
	if len(d.main) > 0 {
		in = d.main[:len(d.main)-1]
	}
	var all []screen.Path
	for i, kid := range f.At(in).Kids() {
		if p := append(in[:len(in):len(in)], i); !d.isEffect(kid) && !d.Locked(p) {
			all = append(all, p)
		}
	}
	if len(all) > 0 {
		d.Select(all...)
	}
}

// nudge moves several free widgets a little.
func (d *Desk) nudge(e *event.KeyEvent) {
	by := map[event.Key]geometry.Point{
		event.KeyLeft: geometry.Pt(-1, 0), event.KeyRight: geometry.Pt(1, 0), event.KeyUp: geometry.Pt(0, -1), event.KeyDown: geometry.Pt(0, 1),
	}[e.Key]
	if e.Modifiers().IsShift() {
		by = geometry.Pt(by.X*10, by.Y*10)
	}
	moved := false
	paths := d.selection()
	_ = d.change("nudge", func(f *screen.File) []*screen.Node {
		all := pick(f, paths)
		for _, n := range all {
			if !d.isFree(f, n) {
				continue
			}
			moved = true
			ax, ay := d.anchorSide(f, n)
			x, y := by.X, by.Y
			if ax == 1 {
				x = -x
			}
			if ay == 1 {
				y = -y
			}
			if x != 0 {
				d.ed.SetProperty(n, "x", screen.NumberValue(d.ed.PropertyValue(n, "x").Num()+float64(x)))
			}
			if y != 0 {
				d.ed.SetProperty(n, "y", screen.NumberValue(d.ed.PropertyValue(n, "y").Num()+float64(y)))
			}
		}
		return all
	})
	if !moved {
		d.ed.Say("These widgets stand in order. Drag them to another place.")
		return
	}
	d.warnClash()
}

var (
	accent = widget.Hex(0x4DA3FF)
	warn   = widget.Hex(0xFF8A65)
	guide  = widget.Hex(0xFF5FA8)
)

// Draw draws the canvas, and what goes on over it.
func (s *stage) Draw(ctx widget.Context, canvas widget.Canvas) {
	s.BoxWidget.Draw(ctx, canvas)
	if s.edit != nil && s.edit.about != "" {
		s.drawAbout(canvas, s.edit)
	}
	f := s.d.ed.File()
	if f == nil || s.d.ed.Err() != nil || s.edit != nil {
		return
	}
	canvas.PushClip(s.Bounds())
	defer canvas.PopClip()
	hi := s.d.s.accent()
	if s.d.compare.on || s.d.inLook() {
		return
	}
	for _, p := range s.d.also {
		if n := f.At(p); n != nil {
			canvas.StrokeRect(s.shown(s.d.ed.Rect(n)), hi, 2)
		}
	}
	if g := s.g; g != nil {
		s.drawGesture(canvas, g, hi)
	}
}

func (s *stage) drawGesture(canvas widget.Canvas, g *gesture, hi widget.Color) {
	if g.kind == boxing {
		r := s.shown(frame(g.from, g.at))
		canvas.DrawRect(r, hi.WithAlpha(.12))
		canvas.StrokeRect(r, hi, 1)
		for _, p := range s.d.enclosed(frame(g.from, g.at)) {
			canvas.StrokeRect(s.shown(s.d.ed.Rect(s.d.ed.File().At(p))), hi, 1)
		}
		return
	}
	if g.kind != moving && g.kind != adding {
		return
	}
	for _, x := range g.guides {
		r := s.shown(x)
		canvas.DrawLine(r.Min, r.Max, guide, 1)
	}
	for _, x := range g.gaps {
		a, b := s.shown(geometry.Rect{Min: x.a, Max: x.a}).Min, s.shown(geometry.Rect{Min: x.b, Max: x.b}).Min
		canvas.DrawLine(a, b, guide.WithAlpha(.7), 1)
		text := fmt.Sprintf("%.0f", x.size)
		w := canvas.MeasureText(text, 11, false) + 8
		if max(b.X-a.X, b.Y-a.Y) < 14 {
			continue // no room; the line is short enough to see
		}
		m := geometry.Pt((a.X+b.X)/2, (a.Y+b.Y)/2)
		tag := geometry.NewRect(m.X-w/2, m.Y-8, w, 16)
		canvas.DrawRoundRect(tag, guide, 3)
		canvas.DrawText(text, tag, 11, widget.Hex(0x1B0A12), false, widget.TextAlignCenter)
	}
	at := s.shown(geometry.Rect{Min: g.at, Max: g.at}).Min
	say, color := "", hi
	if l := g.land; l != nil {
		in := s.shown(s.d.ed.Rect(s.d.ed.File().At(l.to)))
		if l.free || l.line.IsEmpty() || len(s.d.ed.File().At(l.to).Kids()) == 0 {
			canvas.DrawRect(in, hi.WithAlpha(.14))
		}
		canvas.StrokeRect(in, hi, 2)
		if !l.free {
			line := s.shown(l.line)
			canvas.DrawRect(line, hi)
			ends := []geometry.Point{geometry.Pt(line.Min.X, line.Center().Y), geometry.Pt(line.Max.X, line.Center().Y)}
			if line.Height() > line.Width() {
				ends = []geometry.Point{geometry.Pt(line.Center().X, line.Min.Y), geometry.Pt(line.Center().X, line.Max.Y)}
			}
			for _, p := range ends {
				canvas.DrawCircle(p, 4, hi)
			}
		}
		for i, r := range g.rects {
			if by := g.at.Sub(g.from); !g.live || i == 0 {
				canvas.StrokeRect(s.shown(r.Translate(by)), hi.WithAlpha(.5), 1)
			}
		}
		say = l.say
	} else if g.kind == adding {
		say = "Drop it on the screen"
	}
	for _, c := range g.clash {
		r := s.shown(c.at)
		canvas.DrawRect(r, warn.WithAlpha(.35))
		canvas.StrokeRect(r, warn, 2)
	}
	if len(g.clash) > 0 {
		say, color = "Covers "+g.clash[0].over, warn
	}
	if g.kind == adding && say != "" {
		say = g.name + ": " + say
	}
	if say != "" {
		s.chip(canvas, at, say, color)
	}
}

// chip says something beside the pointer, inside the stage.
func (s *stage) chip(canvas widget.Canvas, at geometry.Point, text string, color widget.Color) {
	b, text := s.Bounds(), s.d.s.t(text)
	w := canvas.MeasureText(text, 12, false) + 16
	x := max(b.Min.X+4, min(at.X+14, b.Max.X-w-4))
	y := at.Y + 18
	if y+24 > b.Max.Y-4 {
		y = at.Y - 34
	}
	r := geometry.NewRect(x, max(b.Min.Y+4, y), w, 24)
	canvas.DrawRoundRect(r, widget.Hex(0x20242A), 5)
	canvas.StrokeRoundRect(r, color, 5, 1)
	canvas.DrawText(text, r, 12, widget.Hex(0xEAEFF4), false, widget.TextAlignCenter)
}

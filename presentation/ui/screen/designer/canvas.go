package designer

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Canvas shows the screen as it looks, and edits it with the mouse and the
// keyboard. Make one with [NewCanvas].
//
//   - Click selects a widget, and Esc the one around it.
//   - Dragging moves it: to another place among its siblings, into another
//     container, or freely in a Stack.
//   - The handles change its width and height.
//   - Drag a literal row, tile or radio entry to reorder it. Shift moves
//     the widget as a whole. Click a dropdown to rearrange its entries.
//   - Arrow keys move it, Delete removes it, and Ctrl+Z, Y, C, X, V and D
//     undo, redo, copy, cut, paste and duplicate.
type Canvas struct {
	widget.WidgetBase

	// OnSave runs on Ctrl+S.
	OnSave func()

	ed                  *Editor
	highlight, labelInk widget.Color
	zoom                float32 // 0 fits the screen into the canvas

	picture     *image.RGBA // the screen at scale
	pictureOf   widget.Widget
	animated    bool      // whether the picture looks different later on
	pictureAt   time.Time // when it looks so
	scale       float32
	origin      geometry.Point // of the screen, from the canvas's corner
	hover       *screen.Node
	drag        *drag
	order       *itemMenu
	removeWatch []func()
}

// drag is a press that may become a move or a resize.
type drag struct {
	item   *itemDrag
	handle handle
	node   screen.Path
	from   geometry.Point // on the screen
	rect   geometry.Rect  // of the widget when it began
	x, y   float32        // its properties then
	global geometry.Point // from window to canvas coordinates
	moved  bool
	to     *screen.Node // where it would go
	index  int
	mark   geometry.Rect // shows that place
	merge  string
}

// handle tells which edges a drag moves; none moves the whole widget.
type handle struct{ x, y int } // -1 left or top, 1 right or bottom

// Grid is the step, in pixels, that places and sizes snap to.
const Grid = 4

// NewCanvas makes the view of the screen.
func NewCanvas(ed *Editor) *Canvas {
	c := &Canvas{ed: ed, scale: 1, highlight: accent, labelInk: widget.Hex(0x0B1017)}
	c.SetVisible(true)
	c.SetEnabled(true)
	c.SetSelf(c)
	return c
}

// Zoom returns how large the screen is shown.
func (c *Canvas) Zoom() float32 { return c.scale }

// SetZoom shows the screen at a scale, or fits it into the canvas if it is
// 0.
func (c *Canvas) SetZoom(z float32) {
	c.zoom = max(0, min(z, 8))
	c.redraw()
}

func (c *Canvas) redraw() {
	c.SetNeedsRedraw(true)
}

// Mount follows the editor.
func (c *Canvas) Mount(ctx widget.Context) {
	c.removeWatch = []func(){c.ed.OnChange(func() {
		if c.order != nil && c.order.dragging || c.drag != nil && c.drag.item != nil {
			if pc, ok := ctx.(widget.PointerCapturer); ok {
				pc.ReleasePointer(c)
			}
		}
		if c.drag != nil && c.drag.item != nil {
			c.drag = nil
		}
		c.order, c.hover = nil, nil
		c.redraw()
	}), listen(&c.ed.onPreview, c.redraw)}
}

// Unmount stops following it.
func (c *Canvas) Unmount() {
	call(c.removeWatch)
	c.removeWatch = nil
}

// Children returns nil. The screen is shown as a picture, so that nothing
// in it reacts.
func (c *Canvas) Children() []widget.Widget { return nil }

// IsFocusable reports that the canvas takes keys.
func (c *Canvas) IsFocusable() bool { return c.IsVisible() && c.IsEnabled() }

// LayoutFlex makes the canvas take the space there is.
func (c *Canvas) LayoutFlex(bool) widget.Flex { return widget.FlexFill }

// Layout takes all the space there is.
func (c *Canvas) Layout(_ widget.Context, l geometry.Constraints) geometry.Size {
	size := l.BiggestFinite(640, 400)
	c.SetBounds(geometry.FromPointSize(c.Position(), size))
	return size
}

const margin = 24

// arrange decides the scale and the place of the screen.
func (c *Canvas) arrange() {
	size, all := c.ed.Size(), c.Bounds().Size()
	if c.scale = c.zoom * c.ed.PixelRatio(); c.scale == 0 {
		c.scale = max(.05, min(c.ed.PixelRatio(), (all.Width-2*margin)/size.Width, (all.Height-2*margin)/size.Height))
	}
	c.origin = geometry.Pt(
		float32(math.Round(float64(all.Width-size.Width*c.scale)/2)),
		float32(math.Round(float64(all.Height-size.Height*c.scale)/2)))
}

var (
	accent = widget.Hex(0x4DA3FF)
	warn   = widget.Hex(0xFF8A65)
)

// Draw draws the screen and the selection.
func (c *Canvas) Draw(ctx widget.Context, canvas widget.Canvas) { //nolint:gocyclo,cyclop // one part after the other
	b := c.Bounds()
	if !c.IsVisible() || b.IsEmpty() {
		return
	}
	c.arrange()
	canvas.PushClip(b)
	defer canvas.PopClip()
	canvas.DrawRect(b, widget.Hex(0x15181D))
	at, size := b.Min.Add(c.origin), c.ed.Size()
	frame := geometry.FromPointSize(at, geometry.Sz(size.Width*c.scale, size.Height*c.scale))
	root := c.ed.shownRoot()
	if root == nil {
		canvas.DrawText("This file has mistakes, see below", b, 14, warn, false, widget.TextAlignCenter)
		return
	}
	if want := image.Pt(int(math.Round(float64(frame.Width()))), int(math.Round(float64(frame.Height())))); c.pictureOf != root || c.picture == nil || c.animated && c.pictureAt != ctx.Now() ||
		abs(c.picture.Rect.Dx()-want.X) > 1 || abs(c.picture.Rect.Dy()-want.Y) > 1 {
		c.pictureOf, c.pictureAt = root, ctx.Now()
		c.picture, c.animated = c.ed.draw(root, c.scale, c.pictureAt)
	}
	if c.animated {
		c.redraw()
		if s, ok := ctx.(widget.AnimationScheduler); ok {
			s.ScheduleAnimationFrame()
		}
	}
	canvas.DrawImage(c.picture, frame.Min)
	canvas.StrokeRect(frame, widget.Hex(0x3A414C), 1)

	if c.order != nil && (c.order.node != c.ed.Selected() || len(c.ed.choices(c.order.node)) < 2) {
		c.order = nil
	}
	if c.ed.look != nil {
		return // nothing covers the look that is being changed
	}
	for _, p := range c.ed.Problems() {
		canvas.StrokeRect(c.shown(p.Node), warn, 1)
	}
	if c.hover != nil && c.drag == nil {
		canvas.StrokeRect(c.shown(c.hover), c.highlight.WithAlpha(.65), 1)
	}
	if d := c.drag; d != nil && d.moved && d.to != nil {
		canvas.StrokeRect(c.shown(d.to), c.highlight.WithAlpha(.65), 1)
		m := d.mark
		canvas.DrawRect(geometry.FromPointSize(c.toCanvas(m.Min), geometry.Sz(max(3, m.Width()*c.scale), max(3, m.Height()*c.scale))), c.highlight)
	}
	if n := c.ed.Selected(); n != nil {
		r := c.shown(n)
		canvas.StrokeRect(r, c.highlight, 2)
		c.drawLabel(canvas, n, r)
		for _, h := range c.handles(n) {
			p := h.place(r)
			canvas.DrawRect(p, widget.ColorWhite)
			canvas.StrokeRect(p, c.highlight, 1)
		}
	}
	if c.drag != nil && c.drag.item != nil && c.drag.moved {
		c.drawItemDrag(canvas, c.drag.item)
	}
	if c.order != nil {
		c.drawOrder(canvas)
	}
}

func abs(v int) int { return max(v, -v) }

// drawLabel names the selected widget above its corner.
func (c *Canvas) drawLabel(canvas widget.Canvas, n *screen.Node, r geometry.Rect) {
	own := c.ed.Rect(n)
	text := n.Type
	if id := n.Get("id").Text; id != "" {
		text += " " + id
	}
	if !c.ed.isEffect(n) {
		text = fmt.Sprintf("%s  %.0f × %.0f", text, own.Width(), own.Height())
	}
	w := canvas.MeasureText(text, 11, false) + 12
	tag := geometry.NewRect(r.Min.X, r.Min.Y-20, w, 18)
	if tag.Min.Y < c.Bounds().Min.Y {
		tag = geometry.NewRect(r.Min.X, r.Max.Y+3, w, 18)
	}
	canvas.DrawRoundRect(tag, c.highlight, 3)
	canvas.DrawText(text, tag, 11, c.labelInk, false, widget.TextAlignCenter)
}

// shown returns where a widget is drawn.
func (c *Canvas) shown(n *screen.Node) geometry.Rect {
	return c.canvasRect(c.ed.Rect(n))
}

func (c *Canvas) toCanvas(p geometry.Point) geometry.Point {
	return geometry.Pt(p.X*c.scale, p.Y*c.scale).Add(c.origin).Add(c.Bounds().Min)
}

func (c *Canvas) toScreen(p geometry.Point) geometry.Point {
	p = p.Sub(c.Bounds().Min).Sub(c.origin)
	return geometry.Pt(p.X/c.scale, p.Y/c.scale)
}

const handleSize = 8

// place returns the square of a handle on a rectangle.
func (h handle) place(r geometry.Rect) geometry.Rect {
	m := r.Center()
	x, y := []float32{r.Min.X, m.X, r.Max.X}[h.x+1], []float32{r.Min.Y, m.Y, r.Max.Y}[h.y+1]
	return geometry.NewRect(x-handleSize/2, y-handleSize/2, handleSize, handleSize)
}

// handles returns the edges that can be dragged. Those that the widget is
// anchored to stay where they are. An effect has none.
func (c *Canvas) handles(n *screen.Node) []handle {
	if c.ed.isEffect(n) {
		return nil
	}
	ax, ay := c.anchor(n)
	var xs, ys []int
	if ax != 1 {
		xs = append(xs, 1)
	}
	if ax != -1 {
		xs = append(xs, -1)
	}
	if ay != 1 {
		ys = append(ys, 1)
	}
	if ay != -1 {
		ys = append(ys, -1)
	}
	var all []handle
	for _, x := range xs {
		all = append(all, handle{x, 0})
		for _, y := range ys {
			all = append(all, handle{x, y})
		}
	}
	for _, y := range ys {
		all = append(all, handle{0, y})
	}
	return all
}

// anchor returns the side a widget is anchored to: -1 the left or the top,
// 0 the middle, 1 the right or the bottom.
func (c *Canvas) anchor(n *screen.Node) (x, y int) {
	x, y = c.parentAnchor(n)
	if c.ed.PropertyValue(n, "xTarget").Kind != screen.NoValue {
		x = -1
	}
	if c.ed.PropertyValue(n, "yTarget").Kind != screen.NoValue {
		y = -1
	}
	return x, y
}

func (c *Canvas) parentAnchor(n *screen.Node) (x, y int) {
	if !c.free(n) {
		return -1, -1
	}
	switch c.ed.PropertyValue(n, "anchor").Text {
	case "top":
		return 0, -1
	case "topRight":
		return 1, -1
	case "left":
		return -1, 0
	case "center":
		return 0, 0
	case "right":
		return 1, 0
	case "bottomLeft":
		return -1, 1
	case "bottom":
		return 0, 1
	case "bottomRight":
		return 1, 1
	}
	return -1, -1
}

// typeStack is the container whose children stand where their x and y say.
const typeStack = "Stack"

// anchors reports whether children of a container have an anchor, an x and a
// y. A Hud has too, but its children also stand in an order.
func anchors(container string) bool { return freeContainer(container) || container == "Hud" }

// free reports whether a widget stands where its x and y say.
func (c *Canvas) free(n *screen.Node) bool {
	parent, _ := c.ed.File().Parent(n)
	if parent == nil {
		return c.ed.PropertyValue(n, "anchor").Kind != screen.NoValue
	}
	return freeContainer(parent.Type)
}

// Event edits the screen.
func (c *Canvas) Event(ctx widget.Context, ev event.Event) bool {
	if !c.IsVisible() || !c.IsEnabled() {
		return false
	}
	switch e := ev.(type) {
	case *event.MouseEvent:
		if c.drag == nil && c.orderMouse(ctx, e) {
			return true
		}
		return c.mouse(ctx, e)
	case *event.WheelEvent:
		if !e.Modifiers().IsCtrl() && (c.orderWheel(e) || c.scrollChoices(e)) {
			return true
		}
		if e.Modifiers().IsCtrl() {
			c.SetZoom(c.scale / c.ed.PixelRatio() * float32(math.Pow(1.1, float64(e.Delta.Y))))
			return true
		}
	case *event.KeyEvent:
		if !ctx.IsFocused(c) || e.KeyType == event.KeyRelease {
			return false
		}
		if c.order != nil && c.order.dragging || c.drag != nil && c.drag.item != nil {
			if e.Key != event.KeyEscape {
				return true
			}
			c.order, c.drag = nil, nil
			c.redraw()
			if pc, ok := ctx.(widget.PointerCapturer); ok {
				pc.ReleasePointer(c)
			}
			return true
		}
		return c.key(e)
	}
	return false
}

func (c *Canvas) mouse(ctx widget.Context, e *event.MouseEvent) bool {
	if c.ed.File() == nil {
		return false
	}
	switch {
	case e.IsPress() && e.IsLeftButton():
		ctx.RequestFocus(c)
		c.press(e)
		if pc, ok := ctx.(widget.PointerCapturer); ok && c.drag != nil {
			pc.CapturePointer(c)
		}
		return true
	case e.IsMove() || e.IsDrag():
		if c.drag != nil {
			// A captured pointer comes in window coordinates.
			c.move(c.toScreen(e.GlobalPosition.Add(c.drag.global)))
			return true
		}
		p := c.toScreen(e.Position)
		ctx.SetCursor(c.cursor(e.Position))
		if n := c.ed.NodeAt(p); n != c.hover {
			c.hover = n
			c.redraw()
		}
		return true
	case e.IsRelease() && c.drag != nil:
		c.releasePress(ctx, e)
		return true
	case e.IsLeave() && c.drag == nil && c.hover != nil:
		c.hover = nil
		c.redraw()
	}
	return false
}

func (c *Canvas) releasePress(ctx widget.Context, e *event.MouseEvent) {
	d := c.drag
	if pc, ok := ctx.(widget.PointerCapturer); ok {
		pc.ReleasePointer(c)
	}
	if d.item != nil {
		c.drag = nil
		c.finishItemDrag(d, c.toScreen(e.GlobalPosition.Add(d.global)))
		c.redraw()
	} else {
		c.release()
		if n := c.ed.Selected(); !d.moved && d.handle == (handle{}) && len(c.ed.choices(n)) > 1 && n.Type == typeDropdown {
			c.toggleOrder()
		}
	}
}

func (c *Canvas) handleAt(p geometry.Point) (handle, bool) {
	if n := c.ed.Selected(); n != nil {
		for _, h := range c.handles(n) {
			if h.place(c.shown(n)).Expand(3).Contains(p) {
				return h, true
			}
		}
	}
	return handle{}, false
}

func (c *Canvas) cursor(p geometry.Point) widget.CursorType {
	h, ok := c.handleAt(p)
	switch {
	case !ok:
		at := c.toScreen(p)
		if c.ed.choiceLayout(c.ed.NodeAt(at)).hit(at) >= 0 {
			return widget.CursorMove
		}
		return widget.CursorDefault
	case h.y == 0:
		return widget.CursorResizeEW
	case h.x == 0:
		return widget.CursorResizeNS
	case h.x == h.y:
		return widget.CursorResizeNWSE
	}
	return widget.CursorResizeNESW
}

var drags int // gives every drag a name of its own

func (c *Canvas) press(e *event.MouseEvent) {
	h, ok := c.handleAt(e.Position)
	if !ok {
		c.ed.Select(c.ed.NodeAt(c.toScreen(e.Position)))
	}
	n := c.ed.Selected()
	if n == nil {
		return
	}
	drags++
	path, _ := c.ed.File().PathOf(n)
	c.drag = &drag{
		handle: h, node: path, from: c.toScreen(e.Position), rect: c.ed.Rect(n), merge: fmt.Sprint("drag ", drags),
		x: float32(c.ed.PropertyValue(n, "x").Num()), y: float32(c.ed.PropertyValue(n, "y").Num()), global: e.Position.Sub(e.GlobalPosition),
	}
	if !ok && !e.Modifiers().IsShift() {
		l := c.ed.choiceLayout(n)
		if i := l.hit(c.drag.from); i >= 0 {
			c.drag.item = &itemDrag{layout: l, source: i, at: c.drag.from}
		}
	}
}

func snap(v float32) float32 { return float32(math.Round(float64(v)/Grid)) * Grid }

func (c *Canvas) margin(n *screen.Node) geometry.Insets {
	if w, ok := c.ed.view.WidgetOf(n).(interface{ Margin() geometry.Insets }); ok {
		return w.Margin()
	}
	return geometry.Insets{}
}

// move follows the pointer. Sizes and free places change at once, and a
// place among others is only shown until the release.
func (c *Canvas) move(p geometry.Point) {
	d := c.drag
	by := p.Sub(d.from)
	if !d.moved && max(float32(math.Abs(float64(by.X))), float32(math.Abs(float64(by.Y))))*c.scale < 4 {
		return
	}
	d.moved = true
	if d.item != nil {
		d.item.at = p
		c.redraw()
		return
	}
	n := c.ed.File().At(d.node)
	if n == nil {
		c.drag = nil
		return
	}
	ax, ay := c.anchor(n)
	if d.handle != (handle{}) {
		size := func(side, anchor int, was, by float32) float32 {
			by *= float32(side)
			if anchor == 0 {
				by *= 2 // both sides move
			}
			return max(Grid, snap(was+by))
		}
		margin := c.margin(n)
		w, h := size(d.handle.x, ax, d.rect.Width()-margin.Horizontal(), by.X), size(d.handle.y, ay, d.rect.Height()-margin.Vertical(), by.Y)
		c.set(d, func(n *screen.Node) {
			if d.handle.x != 0 {
				c.ed.SetProperty(n, "width", screen.NumberValue(float64(w)))
			}
			if d.handle.y != 0 {
				c.ed.SetProperty(n, "height", screen.NumberValue(float64(h)))
			}
		})
		return
	}

	d.to = nil
	to, index, mark := c.target(n, p)
	parent, at := c.ed.File().Parent(n)
	if c.free(n) && (to == nil || to == parent) {
		place := func(anchor int, was, by float32) float32 {
			if anchor == 1 {
				by = -by
			}
			return snap(was + by)
		}
		x, y := place(ax, d.x, by.X), place(ay, d.y, by.Y)
		c.set(d, func(n *screen.Node) {
			c.ed.SetProperty(n, "x", screen.NumberValue(float64(x)))
			c.ed.SetProperty(n, "y", screen.NumberValue(float64(y)))
		})
		return
	}
	if to != nil && (to != parent || index != at && index != at+1) {
		d.to, d.index, d.mark = to, index, mark
	}
	c.redraw()
}

func (c *Canvas) set(d *drag, fn func(*screen.Node)) {
	_ = c.ed.Change(d.merge, func(f *screen.File) *screen.Node { // Message has the error
		n := f.At(d.node)
		fn(n)
		return n
	})
}

// target returns the container at a point that can take a widget, the index
// there, and where to show a line for it.
func (c *Canvas) target(n *screen.Node, p geometry.Point) (to *screen.Node, index int, mark geometry.Rect) {
	inside := func(x *screen.Node) bool { return !n.Walk(func(y *screen.Node) bool { return y != x }) }
	for x := c.ed.nodeAtBut(n, p); x != nil; x, _ = c.ed.File().Parent(x) {
		if inside(x) || !c.ed.takes(x, false) {
			continue
		}
		to = x
		break
	}
	if to == nil {
		return nil, 0, mark
	}
	kids := to.Kids()
	if freeContainer(to.Type) {
		return to, len(kids), geometry.NewRect(p.X, p.Y, 8/c.scale, 8/c.scale)
	}
	multi := to.Type == "AutoGrid" || to.Type == "Grid" || to.Type == "Wrap"
	across := to.Type == "Row" || multi
	for index = range kids {
		k := c.ed.Rect(kids[index])
		if across && (multi && p.Y < k.Min.Y || (!multi || p.Y <= k.Max.Y) && p.X < k.Center().X) ||
			!across && p.Y < k.Center().Y {
			break
		}
		if index == len(kids)-1 {
			index++
			break
		}
	}
	return to, index, c.line(to, index, across)
}

// line returns where to show that a widget goes before the child of to with
// the given index. across is whether the next one stands to the right.
func (c *Canvas) line(to *screen.Node, index int, across bool) geometry.Rect {
	r, kids := c.ed.Rect(to), to.Kids()
	line := 3 / c.scale
	switch {
	case len(kids) == 0:
		return geometry.NewRect(r.Min.X+4, r.Min.Y+4, max(line, r.Width()-8), line)
	case across && index < len(kids):
		k := c.ed.Rect(kids[index])
		return geometry.NewRect(k.Min.X-line-1, k.Min.Y, line, k.Height())
	case across:
		k := c.ed.Rect(kids[len(kids)-1])
		return geometry.NewRect(k.Max.X+1, k.Min.Y, line, k.Height())
	case index < len(kids):
		k := c.ed.Rect(kids[index])
		return geometry.NewRect(r.Min.X, k.Min.Y-line-1, r.Width(), line)
	}
	k := c.ed.Rect(kids[len(kids)-1])
	return geometry.NewRect(r.Min.X, k.Max.Y+1, r.Width(), line)
}

func (c *Canvas) release() {
	d := c.drag
	c.drag = nil
	c.ed.EndMerge()
	if n := c.ed.File().At(d.node); d.to != nil && n != nil {
		if freeContainer(d.to.Type) {
			_ = c.drop(d) // Message has the error
		} else {
			_ = c.ed.Move(n, d.to, d.index)
		}
	}
	c.redraw()
}

// drop puts a widget into a stack, at the place it was let go.
func (c *Canvas) drop(d *drag) error {
	stack := c.ed.Rect(d.to)
	to, _ := c.ed.File().PathOf(d.to)
	at := d.mark.Min.Sub(d.from).Add(d.rect.Min).Sub(stack.Min)
	x, y := snap(at.X), snap(at.Y)
	return c.ed.Change("", func(f *screen.File) *screen.Node {
		n := f.At(d.node)
		f.Move(n, f.At(to), d.index)
		clearLinks(n)
		n.Unset("anchor")
		c.ed.SetProperty(n, "x", screen.NumberValue(float64(x)))
		c.ed.SetProperty(n, "y", screen.NumberValue(float64(y)))
		return n
	})
}

// key runs a key, and reports whether it means something here.
func (c *Canvas) key(e *event.KeyEvent) bool {
	ed := c.ed
	if e.Modifiers().IsCtrl() || e.Modifiers().IsSuper() {
		return c.shortcut(e)
	}
	if c.order != nil {
		return c.orderKey(e)
	}
	if e.Key == event.KeyEnter && c.drag == nil && len(ed.choices(ed.Selected())) > 1 {
		c.toggleOrder()
		return true
	}
	step := map[event.Key]geometry.Point{
		event.KeyLeft: geometry.Pt(-1, 0), event.KeyRight: geometry.Pt(1, 0), event.KeyUp: geometry.Pt(0, -1), event.KeyDown: geometry.Pt(0, 1),
	}[e.Key]
	switch {
	case e.Key == event.KeyDelete || e.Key == event.KeyBackspace:
		_ = ed.Delete()
	case e.Key == event.KeyEscape && c.drag != nil:
		if c.drag.moved && c.drag.to == nil && ed.merge == c.drag.merge {
			ed.Undo()
		}
		c.drag = nil
		c.redraw()
	case e.Key == event.KeyEscape:
		ed.SelectParent()
	case step != (geometry.Point{}) && ed.Selected() != nil:
		c.nudge(step, e.Modifiers().IsShift())
	default:
		return false
	}
	return true
}

// shortcut runs a key with Ctrl or Command, and reports whether it means
// something here.
func (c *Canvas) shortcut(e *event.KeyEvent) bool {
	ed := c.ed
	switch {
	case e.Key == event.KeyZ && e.Modifiers().IsShift(), e.Key == event.KeyY:
		ed.Redo()
	case e.Key == event.KeyZ:
		ed.Undo()
	case e.Key == event.KeyS && c.OnSave != nil:
		c.OnSave()
	case e.Key == event.KeyC:
		ed.Copy()
	case e.Key == event.KeyX:
		_ = ed.Cut() // Message has the error, here and below
	case e.Key == event.KeyV:
		_ = ed.Paste()
	case e.Key == event.KeyD:
		_ = ed.Duplicate()
	default:
		return false
	}
	return true
}

// nudge moves a free widget a little, and another one among its siblings.
func (c *Canvas) nudge(by geometry.Point, far bool) {
	n := c.ed.Selected()
	if !c.free(n) {
		_ = c.ed.Shift(int(by.X + by.Y))
		return
	}
	ax, ay := c.anchor(n)
	k := float32(1)
	if far {
		k = 10
	}
	if ax == 1 {
		by.X = -by.X
	}
	if ay == 1 {
		by.Y = -by.Y
	}
	_ = c.ed.edit("nudge", func(_ *screen.File, n *screen.Node) *screen.Node {
		if by.X != 0 {
			c.ed.SetProperty(n, "x", screen.NumberValue(c.ed.PropertyValue(n, "x").Num()+float64(k*by.X)))
		}
		if by.Y != 0 {
			c.ed.SetProperty(n, "y", screen.NumberValue(c.ed.PropertyValue(n, "y").Num()+float64(k*by.Y)))
		}
		return n
	})
}

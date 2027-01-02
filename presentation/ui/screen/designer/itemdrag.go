package designer

import (
	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/radio"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A virtual view supplies only its visible rows. Use the same measured
// bounds as the renderer, including scrolling, spacing and grid wrapping.
type choiceView interface {
	VisibleRange() (int, int)
	ItemBounds(int) geometry.Rect
	ScrollToIndex(int)
}

type choiceLayout struct {
	node       *screen.Node
	view       choiceView
	radio      *radio.Group
	rect       geometry.Rect
	horizontal bool
}

// The node may have outer size and spacing wrappers. Descend only through
// those wrappers, never into another node or a virtualized row.
func (e *Editor) choiceLayout(n *screen.Node) *choiceLayout {
	if len(e.choices(n)) < 2 || n.Type == typeDropdown || e.view == nil {
		return nil
	}
	l := &choiceLayout{node: n, rect: e.Rect(n)}
	for w := e.view.WidgetOf(n); w != nil; {
		switch v := w.(type) {
		case choiceView:
			l.view = v
			_, l.horizontal = v.(*gridview.Widget)
			return l
		case *radio.Group:
			l.radio = v
			l.horizontal = v.ItemCount() > 1 && v.ItemAt(1).Bounds().Min.X > 0
			return l
		}
		kids := w.Children()
		if len(kids) != 1 {
			break
		}
		child, ok := kids[0].(interface{ Bounds() geometry.Rect })
		if !ok {
			break
		}
		l.rect = child.Bounds().Translate(l.rect.Min)
		w = kids[0]
	}
	return nil
}

func (l *choiceLayout) visible() (int, int) {
	if l.radio != nil {
		return 0, l.radio.ItemCount()
	}
	return l.view.VisibleRange()
}

func (l *choiceLayout) bounds(i int) geometry.Rect {
	var r geometry.Rect
	if l.radio != nil {
		r = l.radio.ItemAt(i).Bounds()
	} else {
		r = l.view.ItemBounds(i)
	}
	return r.Translate(l.rect.Min).Intersection(l.rect)
}

func (l *choiceLayout) hit(p geometry.Point) int {
	if l == nil || !l.rect.Contains(p) {
		return -1
	}
	for i, end := l.visible(); i < end; i++ {
		b := l.bounds(i)
		if !b.IsEmpty() && b.Contains(p) && p.Y < b.Max.Y && p.X < b.Max.X {
			return i
		}
	}
	return -1
}

type itemDrag struct {
	layout *choiceLayout
	source int
	at     geometry.Point
}

func (c *Canvas) scrollChoices(e *event.WheelEvent) bool {
	if c.order != nil || e.Delta.Y == 0 {
		return false
	}
	p := c.toScreen(e.Position)
	l := c.ed.choiceLayout(c.ed.NodeAt(p))
	if d := c.drag; d != nil {
		if d.item == nil {
			return false
		}
		l = d.item.layout
		p = c.toScreen(e.GlobalPosition.Add(d.global))
	}
	if l == nil || l.view == nil || !l.rect.Contains(p) {
		return false
	}
	first, end := l.visible()
	if end <= first {
		return false
	}
	target := end - 1
	if e.Delta.Y > 0 {
		target = first
		if l.view.ItemBounds(first).Min.Y >= 0 {
			target--
		}
	} else if l.view.ItemBounds(target).Max.Y <= l.rect.Height() {
		target = end
	}
	l.view.ScrollToIndex(target)
	c.pictureOf = nil
	if c.drag != nil {
		c.drag.item.at = p
		c.drag.moved = true
	}
	c.redraw()
	return true
}

func (c *Canvas) finishItemDrag(d *drag, p geometry.Point) {
	v := d.item
	if !d.moved || v.layout.node != c.ed.Selected() || !c.Bounds().Contains(c.toCanvas(p)) {
		return
	}
	target := v.layout.hit(p)
	if target < 0 || target == v.source {
		return
	}
	if err := c.ed.MoveItem(v.source, target); err != nil {
		return
	}
	// The new file has fresh scroll views. Keep the drop in sight.
	if l := c.ed.choiceLayout(c.ed.Selected()); l != nil && l.view != nil {
		l.view.ScrollToIndex(target)
	}
}

func (c *Canvas) drawItemDrag(canvas widget.Canvas, d *itemDrag) {
	l := d.layout
	if l.node != c.ed.Selected() {
		return
	}
	if r := l.bounds(d.source); !r.IsEmpty() {
		canvas.DrawRect(c.canvasRect(r), c.highlight.WithAlpha(.24))
	}
	target := l.hit(d.at)
	if target < 0 || target == d.source {
		return
	}
	r := c.canvasRect(l.bounds(target))
	canvas.DrawRect(r, c.highlight.WithAlpha(.16))
	canvas.StrokeRect(r, c.highlight, 1)
	edge := r.Min
	if target > d.source {
		edge = r.Max
	}
	line := geometry.NewRect(r.Min.X, edge.Y-1, r.Width(), 2)
	if l.horizontal {
		line = geometry.NewRect(edge.X-1, r.Min.Y, 2, r.Height())
	}
	canvas.DrawRect(line, c.highlight)
	canvas.DrawCircle(line.Min, 3, c.highlight)
	label := c.ed.choices(l.node)[d.source].Text
	p := c.toCanvas(d.at)
	b := c.Bounds().Expand(-6)
	w := min(b.Width(), max(54, min(220, canvas.MeasureText(label, 12, true)+24)))
	tag := geometry.NewRect(max(b.Min.X, min(p.X+12, b.Max.X-w)), max(b.Min.Y, min(p.Y+14, b.Max.Y-26)), w, 26)
	canvas.DrawRoundRect(tag, c.highlight, 5)
	canvas.PushClip(tag.Expand(-4))
	canvas.DrawText(label, tag, 12, c.labelInk, true, widget.TextAlignCenter)
	canvas.PopClip()
}

func (c *Canvas) canvasRect(r geometry.Rect) geometry.Rect {
	return geometry.Rect{Min: c.toCanvas(r.Min), Max: c.toCanvas(r.Max)}
}

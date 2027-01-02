package desk

import (
	"errors"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/treeview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A locked widget has this word first in the comment behind it. The program
// that shows the screen does not see it, and people who read the file do.
const lockWord = "locked"

var errLocked = errors.New("this widget is locked: unlock it in Structure first")

// entry returns the entry of the file that holds a widget. The outermost
// one has none.
func entry(f *screen.File, p screen.Path) *screen.Item {
	n := f.At(p)
	parent, _ := f.Parent(n)
	if n == nil || parent == nil {
		return nil
	}
	i := slices.IndexFunc(parent.Items, func(it *screen.Item) bool { return it.Child == n })
	if i < 0 {
		return nil
	}
	return parent.Items[i]
}

// marked splits the lock off a comment. The parser keeps the slashes.
func marked(comment string) (rest string, locked bool) {
	text := strings.TrimSpace(strings.TrimPrefix(comment, "//"))
	if text == lockWord {
		return "", true
	}
	if rest, ok := strings.CutPrefix(text, lockWord+": "); ok {
		return rest, true
	}
	return text, false
}

// Locked reports whether the widget at p is locked, by itself or with a
// container around it.
func (d *Desk) Locked(p screen.Path) bool {
	f := d.ed.File()
	if f == nil {
		return false
	}
	for i := range p {
		if it := entry(f, p[:i+1]); it != nil {
			if _, locked := marked(it.After); locked {
				return true
			}
		}
	}
	return false
}

func (d *Desk) ownLock(p screen.Path) bool {
	f := d.ed.File()
	if f == nil {
		return false
	}
	it := entry(f, p)
	if it == nil {
		return false
	}
	_, locked := marked(it.After)
	return locked
}

// checkLocks refuses what must not happen to a locked widget.
func (d *Desk) checkLocks() error {
	if slices.ContainsFunc(d.Paths(), d.Locked) {
		d.ed.Say(sentence(errLocked))
		return errLocked
	}
	return nil
}

// passes reports whether the canvas would take a locked widget at p, where the
// pointer goes through to another one.
func (d *Desk) passes(p geometry.Point, to screen.Path) bool {
	n := d.ed.NodeAt(p)
	if n == nil {
		return false
	}
	at, ok := d.ed.File().PathOf(n)
	return ok && d.Locked(at) && !slices.Equal(at, to)
}

// SetLocked locks widgets, so that the mouse goes through them on the canvas,
// or unlocks them.
func (d *Desk) SetLocked(paths []screen.Path, on bool) error {
	selected := d.selection()
	if on { // a lock that nobody meant to select again
		selected = slices.DeleteFunc(selected, func(p screen.Path) bool {
			return slices.ContainsFunc(paths, func(q screen.Path) bool { return within(p, q) })
		})
	}
	return d.change("", func(f *screen.File) []*screen.Node {
		for _, p := range paths {
			it := entry(f, p)
			if it == nil {
				continue
			}
			rest, was := marked(it.After)
			switch {
			case was == on:
				continue
			case !on:
				it.After = ""
				if rest != "" {
					it.After = "// " + rest
				}
			case rest == "":
				it.After = "// " + lockWord
			default:
				it.After = "// " + lockWord + ": " + rest
			}
		}
		return pick(f, selected)
	})
}

// Hidden reports whether the file hides the widget at p.
func (d *Desk) Hidden(p screen.Path) bool {
	f := d.ed.File()
	if f == nil {
		return false
	}
	n := f.At(p)
	return n != nil && isFalse(d.ed.PropertyValue(n, "visible"))
}

// The eye keeps what a hidden widget was shown by in the comment behind
// "visible", after these words.
const hiddenWord = "hidden, was "

// shownBy splits what the eye keeps off a comment.
func shownBy(comment string) (was screen.Value, rest string) {
	text := strings.TrimSpace(strings.TrimPrefix(comment, "//"))
	if value, ok := strings.CutPrefix(text, hiddenWord); ok {
		value, after, _ := strings.Cut(value, ": ")
		if v, err := screen.ParseValue(value); err == nil {
			return v, after
		}
	}
	return screen.Value{}, text
}

func slashed(text string) string {
	if text == "" {
		return ""
	}
	return "// " + text
}

// visibles are the entries that say when a widget is shown: its own, if there
// is one, and those for some sizes of the screen.
func visibles(n *screen.Node) (own *screen.Item, all []*screen.Item) {
	if own = ownItem(n, "visible"); own != nil {
		all = append(all, own)
	}
	for _, it := range n.Items {
		if it.When != nil {
			if x := ownItem(it.When.Values, "visible"); x != nil {
				all = append(all, x)
			}
		}
	}
	return own, all
}

func isFalse(v screen.Value) bool { return v.Kind == screen.Name && v.Text == "false" }

func hide(n *screen.Node) {
	own, all := visibles(n)
	if own != nil && !slices.ContainsFunc(all, func(it *screen.Item) bool { return !isFalse(it.Value) }) {
		return // hidden already
	}
	for _, it := range all {
		was, rest := shownBy(it.After)
		if isFalse(it.Value) && was.Kind != screen.NoValue {
			continue
		}
		note := hiddenWord + it.Value.String()
		if rest != "" {
			note += ": " + rest
		}
		it.Value, it.After = screen.NameValue("false"), slashed(note)
	}
	n.Set("visible", screen.NameValue("false"))
}

// show takes back what hide did, and then what still hides the widget at the
// size of the canvas.
func (d *Desk) show(n *screen.Node) {
	own, all := visibles(n)
	added := own != nil && isFalse(own.Value)
	back := false
	for _, it := range all {
		was, rest := shownBy(it.After)
		if !isFalse(it.Value) || was.Kind == screen.NoValue {
			continue
		}
		it.Value, it.After, back = was, slashed(rest), true
		added = added && it != own
	}
	if added && back {
		n.Unset("visible")
	}
	for isFalse(d.ed.PropertyValue(n, "visible")) {
		if w := d.ed.PropertyBlock(n, "visible"); w != nil {
			n.SetWhen(w, "visible", screen.Value{})
		} else {
			n.Unset("visible")
		}
	}
}

// SetHidden hides widgets, in the game too, or shows them. A widget that the
// game shows by one of its values is again shown by that.
func (d *Desk) SetHidden(paths []screen.Path, on bool) error {
	selected := d.selection()
	return d.change("", func(f *screen.File) []*screen.Node {
		for _, p := range paths {
			n := f.At(p)
			if n == nil {
				continue
			}
			if on {
				hide(n)
			} else {
				d.show(n)
			}
		}
		return pick(f, selected)
	})
}

// structure is the tree of the stock designer with two switches at the end of
// each row: an eye that hides the widget, and a lock.
type structure struct {
	*primitives.BoxWidget
	d    *Desk
	tree *treeview.Widget
	rows []treeRow // as painted last
}

type treeRow struct {
	path screen.Path
	at   geometry.Rect
}

const (
	switchWidth = 20
	switchRoom  = 2*switchWidth + 4
)

func newStructure(d *Desk, look designer.Style) *structure {
	s := &structure{d: d}
	t, on := material3.NewDark(d.s.accent()), d.s.color("onSurface")
	t.Colors.Primary, t.Colors.OnSurface, t.Colors.OnSurfaceVariant = d.s.accent(), on, on.WithAlpha(.7)
	look.Tree = &rowPainter{Painter: material3.TreeViewPainter{Theme: t}, s: s, ink: on, active: d.s.accent()}
	outline := designer.NewOutline(d.ed, look)
	s.tree = firstTree(outline)
	s.BoxWidget = primitives.VBox(primitives.Expanded(newSpoken(d.s, primitives.Expanded(outline), "Structure"))).CrossAlign(primitives.CrossAxisStretch)
	s.SetSelf(s)
	return s
}

func firstTree(w widget.Widget) *treeview.Widget {
	if t, ok := w.(*treeview.Widget); ok {
		return t
	}
	for _, c := range w.Children() {
		if t := firstTree(c); t != nil {
			return t
		}
	}
	return nil
}

// at finds the switch at a point of the window: 1 is the eye and 2 the lock.
func (s *structure) at(window geometry.Point) (path screen.Path, which int) {
	if s.tree == nil || !s.tree.IsScreenOriginValid() || !s.tree.ScreenBounds().Contains(window) {
		return nil, 0
	}
	p := window.Sub(s.tree.ScreenOrigin()).Add(s.tree.Bounds().Min)
	for _, r := range s.rows {
		if !r.at.Contains(p) || len(r.path) == 0 {
			continue
		}
		switch x := r.at.Max.X - p.X; {
		case x < switchWidth:
			return r.path, 2
		case x < 2*switchWidth:
			return r.path, 1
		}
	}
	return nil, 0
}

func (s *structure) Event(ctx widget.Context, ev event.Event) bool {
	if e, ok := ev.(*event.MouseEvent); ok && e.IsPress() && e.IsLeftButton() && s.d.ed.Err() == nil && !s.d.inLook() {
		if p, which := s.at(e.GlobalPosition); which != 0 {
			s.d.Commit()
			paths := []screen.Path{p}
			if which == 1 {
				_ = s.d.SetHidden(paths, !s.d.Hidden(p)) // Message has the error, also below
			} else {
				_ = s.d.SetLocked(paths, !s.d.ownLock(p))
			}
			return true
		}
	}
	return s.BoxWidget.Event(ctx, ev)
}

// rowPainter looks like the stock tree and leaves room for the switches.
type rowPainter struct {
	treeview.Painter
	s           *structure
	ink, active widget.Color
	path        screen.Path // of the row being painted
	full        geometry.Rect
	hover       bool
}

func (p *rowPainter) PaintRowBackground(c widget.Canvas, s treeview.RowPaintState) {
	path, _ := s.Node.Data.(screen.Path)
	p.path, p.full, p.hover = path, s.Bounds, s.Hovered
	rows := &p.s.rows
	// A row that comes again starts a new round of painting.
	if i := slices.IndexFunc(*rows, func(r treeRow) bool { return slices.Equal(r.path, path) || r.at.Min.Y >= s.Bounds.Min.Y }); i >= 0 {
		*rows = (*rows)[:i]
	}
	*rows = append(*rows, treeRow{slices.Clone(path), s.Bounds})
	if s.Hovered && !s.Selected {
		c.DrawRoundRect(s.Bounds.Inset(geometry.Insets{Top: 1, Bottom: 1}), p.ink.WithAlpha(.06), 4)
	}
}

func (p *rowPainter) PaintSelection(c widget.Canvas, s treeview.RowPaintState) {
	if !s.Selected {
		return
	}
	b := s.Bounds.Inset(geometry.Insets{Top: 1, Bottom: 1})
	c.DrawRoundRect(b, p.active.WithAlpha(.14), 4)
	c.DrawRoundRect(geometry.NewRect(b.Min.X, b.Min.Y+3, 3, b.Height()-6), p.active, 1.5)
	if s.Focused {
		c.StrokeRoundRect(b, p.active.WithAlpha(.65), 4, 1)
	}
}

func (p *rowPainter) PaintExpandIcon(c widget.Canvas, s treeview.ExpandIconState) {
	pt, ink := s.Bounds.Center(), p.ink.WithAlpha(.65)
	if s.Hovered {
		ink = p.active
	}
	points := [3]geometry.Point{{X: -1.5, Y: -3.5}, {X: 2}, {X: -1.5, Y: 3.5}}
	if s.Expanded {
		points = [3]geometry.Point{{X: -3.5, Y: -2}, {Y: 1.5}, {X: 3.5, Y: -2}}
	}
	c.DrawLine(pt.Add(points[0]), pt.Add(points[1]), ink, 1.5)
	c.DrawLine(pt.Add(points[1]), pt.Add(points[2]), ink, 1.5)
}

func (p *rowPainter) PaintConnectorLines(c widget.Canvas, s treeview.ConnectorState) {
	r, color := s.RowBounds, p.ink.WithAlpha(.16)
	mid := r.Center().Y
	for i, more := range s.ParentHasMore {
		x, last := r.Min.X+(float32(i)+.5)*s.IndentWidth, i == s.Depth-1
		if !more && !last {
			continue
		}
		bottom := r.Max.Y
		if !more {
			bottom = mid
		}
		c.DrawLine(geometry.Pt(x, r.Min.Y), geometry.Pt(x, bottom), color, 1)
		if last {
			length := s.IndentWidth - 6
			if !s.HasChildren {
				length += s.IndentWidth - 2
			}
			c.DrawLine(geometry.Pt(x, mid), geometry.Pt(x+length, mid), color, 1)
		}
	}
}

func (p *rowPainter) PaintLabel(c widget.Canvas, s treeview.LabelState) {
	hidden, locked := p.s.d.Hidden(p.path), p.s.d.Locked(p.path)
	b := s.Bounds
	b.Max.X -= 7
	inside := len(p.path) > 0
	if inside {
		b.Max.X = min(b.Max.X, p.full.Max.X-switchRoom)
		p.switches(c, hidden, locked)
	}
	if b.Width() < 10 {
		return
	}
	kind, name, named := strings.Cut(s.Text, "  ")
	kind = p.s.d.s.t(kind)
	if !named || name == "" {
		name = kind
	} else if space := c.MeasureText(kind, 11, false) + 10; b.Width()-space > 46 {
		c.DrawText(kind, b, 11, p.ink.WithAlpha(.60), false, widget.TextAlignRight)
		b.Max.X -= space
	}
	ink := p.ink.WithAlpha(.92)
	switch {
	case hidden:
		ink = p.ink.WithAlpha(.4)
	case s.Selected:
		ink = p.ink
	}
	c.PushClip(b)
	c.DrawText(name, b, rowFont, ink, s.Selected, widget.TextAlignLeft)
	c.PopClip()
}

// switches draws the eye and the lock. They show on the row under the pointer
// and where they are on.
func (p *rowPainter) switches(c widget.Canvas, hidden, locked bool) {
	y := p.full.Center().Y
	if hidden || p.hover {
		x, ink := p.full.Max.X-1.5*switchWidth, p.ink.WithAlpha(.55)
		if hidden {
			ink = p.active
		}
		up, down := []geometry.Point{{X: -6}, {X: -3, Y: -3}, {X: 3, Y: -3}, {X: 6}}, []geometry.Point{{X: -6}, {X: -3, Y: 3}, {X: 3, Y: 3}, {X: 6}}
		for _, half := range [][]geometry.Point{up, down} {
			for i := range half[1:] {
				c.DrawLine(geometry.Pt(x+half[i].X, y+half[i].Y), geometry.Pt(x+half[i+1].X, y+half[i+1].Y), ink, 1.3)
			}
		}
		if hidden {
			c.DrawLine(geometry.Pt(x-5, y+5), geometry.Pt(x+5, y-5), ink, 1.5)
		} else {
			c.DrawCircle(geometry.Pt(x, y), 1.8, ink)
		}
	}
	if locked || p.hover {
		x, ink := p.full.Max.X-.5*switchWidth, p.ink.WithAlpha(.55)
		if locked {
			ink = p.active
			if !p.s.d.ownLock(p.path) {
				ink = ink.WithAlpha(.45) // with its container
			}
		}
		c.DrawRoundRect(geometry.NewRect(x-4.5, y-1, 9, 7), ink, 1.5)
		side := float32(0)
		if !locked {
			side = 4 // open
		}
		c.DrawLine(geometry.Pt(x-2.5+side, y-1), geometry.Pt(x-2.5+side, y-4), ink, 1.3)
		c.DrawLine(geometry.Pt(x-2.5+side, y-4.5), geometry.Pt(x+2.5+side, y-4.5), ink, 1.3)
		c.DrawLine(geometry.Pt(x+2.5+side, y-4), geometry.Pt(x+2.5+side, y-2), ink, 1.3)
	}
}

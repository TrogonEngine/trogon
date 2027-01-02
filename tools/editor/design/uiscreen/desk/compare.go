package desk

import (
	"fmt"
	"image"
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// shapes are the previews of Compare sizes. The size menu has them too, so
// that a click can go on at one of them.
type previewShape struct {
	name string
	size geometry.Size
}

var shapes = []previewShape{{"Phone", geometry.Sz(390, 844)}, {"Tablet", geometry.Sz(1024, 768)}, {"Desktop", geometry.Sz(1280, 720)}}

// compare shows the screen on three devices at once. Each has an editor of
// its own that only reads, so when blocks and problems are those of its size.
type compare struct {
	widget.WidgetBase
	d        *Desk
	on       bool
	variants bool
	size     geometry.Size
	of       *screen.File // what the previews are made of
	views    []preview
}

type preview struct {
	shape   previewShape
	changes int
	ed      *designer.Editor
	picture *image.RGBA
	scale   float32
	at      geometry.Rect   // of the picture, in the widget
	bad     []geometry.Rect // widgets that do not fit, on the screen
}

func newCompare(d *Desk) *compare {
	c := &compare{d: d}
	c.SetVisible(true)
	c.SetEnabled(true)
	c.SetSelf(c)
	return c
}

// ToggleCompare shows phone, tablet and desktop side by side, or goes back to
// the canvas.
func (d *Desk) ToggleCompare() {
	d.setCompare(!d.compare.on || d.compare.variants, false)
}

func (d *Desk) setCompare(on, variants bool) {
	d.Commit()
	d.compare.on, d.compare.variants = on, on && variants
	d.compare.of, d.compare.views = nil, nil
	d.arrange()
	d.SetNeedsRedraw(true)
}

// Comparing reports whether the previews show.
func (d *Desk) Comparing() bool { return d.compare.on }

func (*compare) Children() []widget.Widget   { return nil }
func (*compare) LayoutFlex(bool) widget.Flex { return widget.FlexFill }
func (c *compare) Layout(_ widget.Context, l geometry.Constraints) geometry.Size {
	return l.BiggestFinite(640, 400)
}

// update makes the previews again after a change of the file.
func (c *compare) update() {
	f := c.d.ed.File()
	if f == c.of && c.views != nil && (!c.variants || c.size == c.d.ed.Size()) {
		return
	}
	c.of, c.views, c.size = f, nil, c.d.ed.Size()
	layout := shapes
	if c.variants {
		layout = []previewShape{{"Current", c.size}, {"Compact", c.size}, {"Spacious", c.size}}
	}
	for i, x := range layout {
		o := c.d.ed.Options()
		o.Size = x.size
		text, changes := c.d.ed.Text(), 0
		if c.variants && i > 0 && f != nil {
			copy := *f
			copy.Root = f.Root.Clone()
			if changes = vary(copy.Root, i == 2); changes > 0 {
				text = screen.Format(&copy)
			}
		}
		ed := designer.NewEditor(c.d.ed.Name(), text, o)
		c.views = append(c.views, preview{ed: ed, shape: x, changes: changes, bad: misfits(ed)})
	}
}

// misfits returns the widgets that have too little room, and those that stand
// outside the screen. The editor only knows the first: what a Stack places by
// x and y never has too little room.
func misfits(ed *designer.Editor) []geometry.Rect {
	f := ed.File()
	if f == nil {
		return nil
	}
	seen := map[*screen.Node]bool{}
	var all []geometry.Rect
	for _, p := range ed.Problems() {
		if !seen[p.Node] {
			seen[p.Node] = true
			all = append(all, ed.Rect(p.Node))
		}
	}
	size := ed.Size()
	// The innermost widget says it best: a full-size container that is only
	// too large because of one child is not what to change.
	var walk func(n *screen.Node) bool
	walk = func(n *screen.Node) bool {
		found := false
		if n.Type != "Scroll" { // what is in it may be larger
			for _, kid := range n.Kids() {
				found = walk(kid) || found
			}
		}
		r := ed.Rect(n)
		if found || seen[n] || n.Type == "Image" || r.IsEmpty() || r.Min.X >= -1 && r.Min.Y >= -1 && r.Max.X <= size.Width+1 && r.Max.Y <= size.Height+1 {
			return found || seen[n]
		}
		all = append(all, r)
		return true
	}
	walk(f.Root)
	return all
}

const (
	previewGap  = 20
	previewHead = 26
	previewFoot = 34
)

// Draw gives the three pictures the same height.
func (c *compare) Draw(_ widget.Context, canvas widget.Canvas) {
	c.update()
	b := c.Bounds()
	canvas.PushClip(b)
	defer canvas.PopClip()
	canvas.DrawRect(b, widget.Hex(0x15181D))
	var sum float32
	for _, v := range c.views {
		sum += v.shape.size.Width / v.shape.size.Height
	}
	on := c.d.s.color("onSurface")
	height := min((b.Width()-float32(len(c.views)+1)*previewGap)/sum, b.Height()-previewHead-previewFoot-2*previewGap)
	if height < 40 {
		canvas.DrawText(c.d.s.t("Make the window larger to compare"), b, 13, on, false, widget.TextAlignCenter)
		return
	}
	x := b.Min.X + (b.Width()-sum*height-float32(len(c.views)-1)*previewGap)/2
	y := b.Min.Y + max(previewGap, (b.Height()-height-previewHead-previewFoot)/2) + previewHead
	for i := range c.views {
		v, shape := &c.views[i], c.views[i].shape
		v.at = geometry.NewRect(float32(math.Round(float64(x))), float32(math.Round(float64(y))), height*shape.size.Width/shape.size.Height, height)
		x += v.at.Width() + previewGap
		k := height / shape.size.Height
		if v.picture == nil || v.scale != k {
			v.scale, v.picture = k, v.ed.Picture(k)
		}
		head := geometry.NewRect(v.at.Min.X-previewGap/2, v.at.Min.Y-previewHead, v.at.Width()+previewGap, 20)
		title := fmt.Sprintf("%s  %.0f × %.0f", shape.name, shape.size.Width, shape.size.Height)
		if c.variants && i > 0 {
			title = fmt.Sprintf("%s (%d)", shape.name, v.changes)
		}
		if canvas.MeasureText(title, rowFont, false) > head.Width() {
			title = shape.name
		}
		canvas.DrawText(c.d.s.t(title), head, rowFont, on, false, widget.TextAlignCenter)
		if v.picture == nil {
			canvas.StrokeRect(v.at, warn, 1)
			continue
		}
		canvas.DrawImage(v.picture, v.at.Min)
		canvas.StrokeRect(v.at, widget.Hex(0x3A414C), 1)
		canvas.PushClip(v.at)
		for _, r := range v.bad {
			canvas.StrokeRect(v.shown(r), warn, 2)
		}
		for _, p := range c.d.selection() {
			if n := v.ed.File().At(p); n != nil {
				canvas.StrokeRect(v.shown(v.ed.Rect(n)), c.d.s.accent(), 2)
			}
		}
		canvas.PopClip()
		say, color := "Everything fits", on.WithAlpha(.6)
		if n := len(v.bad); n == 1 {
			say, color = "1 does not fit", warn
		} else if n > 1 {
			say, color = fmt.Sprintf("%d do not fit", n), warn
		}
		canvas.DrawText(c.d.s.t(say), geometry.NewRect(head.Min.X, v.at.Max.Y+4, head.Width(), 18), 11, color, false, widget.TextAlignCenter)
	}
	foot := geometry.NewRect(b.Min.X, b.Max.Y-30, b.Width(), 20)
	hint := "Click a widget to select it and change it on the right. Double-click a screen to edit at that size."
	if c.variants {
		hint = "Double-click a design to keep it. Choose Current to cancel."
	}
	canvas.DrawText(c.d.s.t(hint), foot, rowFont, on.WithAlpha(.7), false, widget.TextAlignCenter)
}

func (v *preview) shown(r geometry.Rect) geometry.Rect {
	return geometry.NewRect(v.at.Min.X+r.Min.X*v.scale, v.at.Min.Y+r.Min.Y*v.scale, r.Width()*v.scale, r.Height()*v.scale)
}

// Event selects what is under a press, and goes on at a size with two.
func (c *compare) Event(_ widget.Context, ev event.Event) bool {
	e, ok := ev.(*event.MouseEvent)
	if !ok || !e.IsPress() || !e.IsLeftButton() {
		return false
	}
	s := c.d.stage
	twice := s.doubled(e.GlobalPosition)
	for i, v := range c.views {
		if !v.at.Contains(e.Position) || v.ed.File() == nil {
			continue
		}
		if twice {
			if c.variants {
				if err := c.d.applyVariation(i); err != nil {
					c.d.ed.Say(sentence(err))
				}
				return true
			}
			c.d.ed.SetDevice(designer.Device{Pixels: v.shape.size, Scale: 1})
			c.d.ToggleCompare()
			return true
		}
		p := e.Position.Sub(v.at.Min)
		if path, ok := v.ed.File().PathOf(v.ed.NodeAt(geometry.Pt(p.X/v.scale, p.Y/v.scale))); ok {
			if e.Modifiers().IsCtrl() {
				c.d.toggle(path)
			} else {
				c.d.Select(path)
			}
		}
		return true
	}
	return false
}

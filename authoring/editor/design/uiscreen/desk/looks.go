package desk

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// looks shows the selected button in each state that a player can see, drawn
// by the button itself.
type looks struct {
	widget.WidgetBase
	d     *Desk
	key   string
	drawn []lookPicture
}

type lookPicture struct {
	name string
	img  *image.RGBA
}

var buttonStates = []string{"Normal", "Pointed at", "Pressed", "Has the focus", "Turned off"}

const (
	lookGap    = 8
	lookLabel  = 18
	lookHeight = 52
	lookMargin = 6 // for what a state draws around the button
)

func newLooks(d *Desk) *looks {
	l := &looks{d: d}
	l.SetVisible(true)
	return l
}

func (*looks) Event(widget.Context, event.Event) bool { return false }
func (*looks) Children() []widget.Widget              { return nil }
func (*looks) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	rows := float32((len(buttonStates) + 1) / 2)
	return c.Constrain(geometry.Sz(c.MaxWidth, rows*(lookLabel+lookHeight+lookGap)))
}

func (l *looks) Draw(_ widget.Context, c widget.Canvas) {
	b, on := l.Bounds(), l.d.s.color("onSurface")
	cell := (b.Width() - lookGap) / 2
	l.update(cell)
	for i, x := range l.drawn {
		at := geometry.NewRect(b.Min.X+float32(i%2)*(cell+lookGap), b.Min.Y+float32(i/2)*(lookLabel+lookHeight+lookGap), cell, lookLabel)
		c.DrawText(l.d.s.t(x.name), at, 11, on.WithAlpha(.7), false, widget.TextAlignLeft)
		frame := geometry.NewRect(at.Min.X, at.Max.Y, cell, lookHeight)
		c.DrawRoundRect(frame, widget.Hex(0x15181D), 4)
		if x.img == nil {
			c.DrawText(l.d.s.t("Cannot be drawn"), frame, 11, on.WithAlpha(.5), false, widget.TextAlignCenter)
			continue
		}
		size := x.img.Rect.Size()
		c.PushClip(frame)
		c.DrawImage(x.img, geometry.Pt(frame.Min.X+(cell-float32(size.X))/2, frame.Min.Y+(lookHeight-float32(size.Y))/2))
		c.PopClip()
	}
}

// update draws the button again after it or its look has changed.
func (l *looks) update(width float32) {
	d := l.d
	n := d.ed.Selected()
	if n == nil || n.Type != "Button" {
		l.drawn = nil
		return
	}
	look := d.ed.Options().Look
	key := fmt.Sprint(n.String(), width, d.ed.Rect(n).Size(), look.Colors, d.ed.Size())
	if key == l.key {
		return
	}
	l.key, l.drawn = key, nil
	for i, name := range buttonStates {
		l.drawn = append(l.drawn, lookPicture{name, d.drawState(n, i, geometry.Sz(width, lookHeight))})
	}
}

// drawState draws a button in one of buttonStates, no larger than room.
func (d *Desk) drawState(n *screen.Node, state int, room geometry.Size) *image.RGBA {
	size := d.ed.Rect(n).Size()
	if size.Width < 1 || size.Height < 1 {
		return nil
	}
	c := n.Clone()
	clearPlace(c)
	for _, p := range []string{"weight", "margin", "visible", "minWidth", "maxWidth", "minHeight", "maxHeight"} {
		c.Unset(p)
	}
	c.Set("width", screen.NumberValue(float64(size.Width)))
	c.Set("height", screen.NumberValue(float64(size.Height)))
	c.Set("enabled", screen.NameValue(fmt.Sprint(state != 4)))
	root := &screen.Node{Type: "Stack"}
	root.Set("width", screen.NameValue("fill"))
	root.Set("height", screen.NameValue("fill"))
	c.Set("x", screen.NumberValue(lookMargin))
	c.Set("y", screen.NumberValue(lookMargin))
	root.Insert(0, c)
	o := d.ed.Options()
	o.Size = geometry.Sz(size.Width+2*lookMargin, size.Height+2*lookMargin)
	f, err := screen.Parse(d.ed.Name(), root.String())
	if err != nil {
		return nil
	}
	v, err := screen.Build(d.ed.Name(), f, o)
	if err != nil {
		return nil
	}
	win := offscreen.NewWindow(v.Root)
	defer win.Close()
	k := min(1, room.Width/o.Size.Width, room.Height/o.Size.Height)
	win.Resize(int(o.Size.Width+.5), int(o.Size.Height+.5), float64(k))
	win.Draw()
	at := geometry.Pt(o.Size.Width/2, o.Size.Height/2)
	switch state {
	case 1, 2:
		win.HandleEvent(event.NewMouseEvent(event.MouseMove, event.ButtonNone, 0, at, at, 0))
		if state == 2 {
			win.Draw()
			win.HandleEvent(event.NewMouseEvent(event.MousePress, event.ButtonLeft, event.ButtonStateLeft, at, at, 0))
		}
	case 3:
		win.Window().FocusManager().Next()
	}
	win.RequestRedraw()
	img, _ := win.Draw()
	return img
}

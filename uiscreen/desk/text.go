package desk

import (
	"errors"
	"strings"

	"github.com/trogonengine/ui/core/textfield"
	"github.com/trogonengine/ui/event"
	"github.com/trogonengine/ui/geometry"
	"github.com/trogonengine/ui/primitives"
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/ui/state"
	"github.com/trogonengine/ui/widget"
)

// edit is a field on top of a widget: for its text, or for its name.
type edit struct {
	field   *textfield.Widget
	box     geometry.Rect // in the stage
	value   state.Signal[string]
	was     string
	take    func(string) error
	focused bool
}

var errName = errors.New("not a name")

// typeable reports whether a widget has a text of its own to edit.
func (d *Desk) typeable(n *screen.Node) bool {
	if n == nil || d.isEffect(n) {
		return false
	}
	own, _ := d.ed.Props(n)
	for _, p := range own {
		if p.Name == "text" && p.Kind == screen.KindText {
			return true
		}
	}
	return false
}

// EditText puts a field on the selected widget to edit its text. A text that
// comes from a language file or from the game is not in this screen, and so
// the desk says where it is and offers to put a fixed one in its place.
func (d *Desk) EditText() {
	n := d.ed.Selected()
	if !d.typeable(n) || d.compare.on {
		d.ed.Say("This widget has no text to edit here.")
		return
	}
	if v := d.value(n, "textKey"); v.Kind != screen.NoValue {
		file := ""
		if d.cfg.Catalogue != nil {
			file = d.cfg.Catalogue()
		}
		if file == "" {
			file = "a language file"
		}
		d.elsewhere(n, "This text comes from "+file, "Text “"+v.Text+"” comes from "+file+". Change it there, for every language.")
		return
	}
	if v := d.value(n, "text"); v.Kind == screen.Name {
		d.elsewhere(n, "This text comes from the game", "The game gives this text: "+v.Text+".")
		return
	}
	p := d.main
	d.stage.open(n, d.value(n, "text").Text, "Text", func(s string) error {
		return d.editAt(p, "", func(_ *screen.File, n *screen.Node) { d.put(n, "text", screen.StringValue(s)) })
	})
}

// elsewhere explains why a text cannot be typed over, and offers a fixed one.
func (d *Desk) elsewhere(n *screen.Node, title, say string) {
	d.ed.Say(say)
	if d.cfg.Menu == nil {
		return
	}
	shown := d.textOf(n)
	if d.value(n, "textKey").Kind == screen.NoValue {
		shown = "Text"
	}
	r := d.stage.shown(d.ed.Rect(n))
	at := geometry.Pt(r.Min.X, r.Max.Y+4).Sub(d.stage.Bounds().Min).Add(d.stage.ScreenOrigin())
	d.cfg.Menu(title, at, []Command{
		{Label: "Use a fixed text here instead", Icon: "text", Do: func() {
			if d.edit("", func(_ *screen.File, all []*screen.Node) []*screen.Node {
				for _, p := range []string{"textKey", "format", "decimals"} {
					d.put(all[0], p, screen.Value{})
				}
				d.put(all[0], "text", screen.StringValue(shown))
				return all
			}) == nil {
				d.EditText()
			}
		}},
		{Label: "Keep it", Do: func() {}},
	})
}

// EditName puts a field on the selected widget for its name.
func (d *Desk) EditName() {
	n := d.ed.Selected()
	if n == nil || d.isEffect(n) || d.compare.on {
		return
	}
	p := d.main
	d.stage.open(n, n.Get("id").Text, "Name", func(s string) error {
		v := screen.Value{}
		if s = strings.Join(strings.Fields(s), "_"); s != "" {
			if !idName.MatchString(s) {
				d.ed.Say("Use letters, digits and _ in a name, and start with a letter.")
				return errName
			}
			v = screen.NameValue(s)
		}
		return d.rename(p, "", v)
	})
}

// open puts a field over a widget.
func (s *stage) open(n *screen.Node, text, label string, take func(string) error) {
	s.close()
	r, all := s.shown(s.d.ed.Rect(n)), s.Bounds()
	r = r.TranslateXY(-all.Min.X, -all.Min.Y)
	const height = 34
	w := min(max(180, r.Width()+16), all.Width()-16)
	x := max(8, min(r.Center().X-w/2, all.Width()-w-8))
	y := max(8, min(r.Center().Y-height/2, all.Height()-height-8))
	e := &edit{was: text, take: take, value: state.NewSignal(text), box: geometry.NewRect(x, y, w, height)}
	e.field = textfield.New(textfield.ValueSignal(e.value), textfield.A11yLabel(label), textfield.Placeholder(label),
		textfield.PainterOpt(&fieldPainter{s: s.d.s, solid: true}), textfield.OnSubmit(func(string) { s.Commit() }))
	s.AddChild(primitives.Sized(e.field, primitives.Fixed(w), primitives.Fixed(height)).Offset(x, y))
	s.edit = e
	s.SetNeedsRedraw(true)
}

// close takes the field away.
func (s *stage) close() {
	s.edit = nil
	for s.ChildCount() > 1 {
		s.RemoveChildAt(s.ChildCount() - 1)
	}
	s.SetNeedsRedraw(true)
}

// Commit takes over what was typed on the canvas, if something was.
func (s *stage) Commit() {
	e := s.edit
	if e == nil {
		return
	}
	if text := e.value.Get(); text != e.was {
		if e.take(text) != nil {
			return // the message has the reason, and the field stays
		}
	}
	s.close()
}

// Commit takes over what was typed on the canvas, if something was.
func (d *Desk) Commit() { d.stage.Commit() }

// Typing reports whether a field is open on the canvas.
func (d *Desk) Typing() bool { return d.stage.edit != nil }

// tick runs before a frame. It gives a new field the keys, and a field that
// has lost them is done.
func (s *stage) tick(ctx widget.Context) {
	if s.edit == nil {
		if s.ChildCount() > 1 {
			s.close()
		}
		return
	}
	e := s.edit
	switch {
	case !e.focused:
		e.focused = true
		ctx.RequestFocus(e.field)
		e.field.Event(ctx, event.NewKeyEvent(event.KeyPress, event.KeyA, 0, event.ModCtrl)) // typing replaces it
	case !e.field.IsFocused():
		s.Commit()
		if s.edit == e {
			s.close() // a name that cannot be used
		}
	}
}

package desk

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// translation is an edit of a language file, which is not part of the screen.
type translation struct {
	file, key string
	was, now  uiscreen.Message
}

// The history of the editor only knows texts of the screen, and hands out
// nothing else. So that Ctrl+Z meets an edit of a language file in the right
// order, the desk puts a mark for it there: the screen with a comment at its end
// that nobody has, and then the screen as it was. Undo and Redo know the mark,
// change the language file and go on over it, so that a person never sees it. The
// editor forgets the mark by itself when a new edit ends what could be redone,
// and the whole history when another screen opens. The language file then keeps
// what was typed.
func (d *Desk) mark(t translation) {
	text := d.ed.Text()
	d.steps++
	marked := fmt.Sprintf("%s\n// language step %d\n", strings.TrimRight(text, "\n"), d.steps)
	if d.marks == nil {
		d.marks = map[string]translation{}
	}
	d.marks[marked] = t
	d.quietly(func() {
		d.ed.SetText(marked)
		d.ed.SetText(text) // this also shows the new text
	})
}

// quietly changes the text of the editor and keeps what is selected.
func (d *Desk) quietly(fn func()) {
	d.busy = true
	defer func() { d.busy = false }()
	fn()
	d.file, d.main = d.ed.File(), d.selectedPath()
	if d.main == nil {
		d.also = nil
	}
	d.changed()
}

// Undo takes the last edit back, be it of the screen or of a language file.
// Undo and Redo do nothing while the pointer drags, as the widgets that the
// drag knows by their place could go. Esc ends a drag.
func (d *Desk) Undo() { d.travel(d.ed.Undo, d.ed.Redo, true) }

// Redo makes an edit again that was undone.
func (d *Desk) Redo() { d.travel(d.ed.Redo, d.ed.Undo, false) }

func (d *Desk) travel(on, back func(), undo bool) {
	if d.stage.g != nil {
		return
	}
	if d.inLook() { // the history is that of the look
		on()
		return
	}
	var t translation
	marked := false
	// A press of the key over a mark is two steps of the editor.
	d.busy = true
	on()
	if t, marked = d.marks[d.ed.Text()]; !marked {
		d.busy = false
		d.changed()
		return
	}
	from, to, what := t.now, t.was, "Undone in "
	if !undo {
		from, to, what = t.was, t.now, "Redone in "
	}
	err := d.cfg.SetMessage(what+path.Base(t.file), t.file, t.key, from, to)
	switch {
	case errors.Is(err, uiscreen.ErrMessageChanged):
		// Their text stays, and the steps before it can still be reached.
		d.quietly(on)
		d.ed.Say("Another program changed " + t.key + " in " + path.Base(t.file) + ", so that text stays as it is.")
	case err != nil:
		d.quietly(back)
		d.ed.Say(sentence(err))
	default:
		d.quietly(on)
	}
}

func sentence(err error) string {
	s := err.Error()
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// catalogue is the language file that shows now, or "".
func (d *Desk) catalogue() string {
	if d.cfg.Catalogue == nil || d.cfg.Message == nil || d.cfg.SetMessage == nil {
		return ""
	}
	return d.cfg.Catalogue()
}

// english is the file that the texts missing in another one come from.
func english(file string) string { return path.Join(path.Dir(file), "en.json") }

// editTranslation puts a field on a widget to edit the text of its key in the
// language that shows. A text that is not a plain one stays with its file.
func (d *Desk) editTranslation(n *screen.Node, key string) {
	file := d.catalogue()
	if file == "" {
		d.elsewhere(n, "This text comes from a language file", "The project has no language files for “"+key+"”. Add locale/en.json.")
		return
	}
	name := path.Base(file)
	was, err := d.cfg.Message(file, key)
	shown, from := was, name
	if err == nil && !was.Found && english(file) != file {
		shown, err = d.cfg.Message(english(file), key)
		from = "en.json"
	}
	switch {
	case err != nil:
		d.ed.Say(sentence(err))
		return
	case len(shown.Forms) > 0:
		d.elsewhere(n, "This text has plural forms in "+from,
			"“"+key+"” has plural forms ("+strings.Join(shown.Forms, ", ")+") in "+path.Join(path.Dir(file), from)+". Change them there.")
		return
	}
	about := "Text in " + name
	if !was.Found {
		about = "New text in " + name
	}
	d.stage.open(n, shown.Text, about, func(s string) error {
		return d.translate(translation{file: file, key: key, was: was, now: uiscreen.Message{Found: true, Text: s}}, shown.Text)
	})
	d.stage.edit.about = about
}

// translate writes a text to its language file, as one step of undo. old is
// what the field had.
func (d *Desk) translate(t translation, old string) error {
	err, done := kept(old, t.now.Text), "Saved in "+path.Base(t.file)
	if !t.was.Found {
		done = "Added " + t.key + " to " + path.Base(t.file)
	}
	if err == nil {
		err = d.cfg.SetMessage(done, t.file, t.key, t.was, t.now)
	}
	if err != nil {
		say := sentence(err)
		if errors.Is(err, uiscreen.ErrMessageChanged) {
			say += " Press Esc and open it again to see the new one."
			d.quietly(d.ed.Refresh)
		}
		d.ed.Say(say)
		return err
	}
	d.mark(t)
	return nil
}

// kept reports a value of the game that a text would no longer show.
func kept(old, text string) error {
	now := uiscreen.Placeholders(text)
	for _, p := range uiscreen.Placeholders(old) {
		if !slices.Contains(now, p) {
			return errors.New("keep {" + p + "} in the text: the game puts a value there")
		}
	}
	return nil
}

// fixText offers a text of the screen's own in place of a translated one.
func (d *Desk) fixText(n *screen.Node, shown string) Command {
	return Command{Label: "Use a fixed text here instead", Icon: "text", Do: func() {
		if d.edit("", func(_ *screen.File, all []*screen.Node) []*screen.Node {
			for _, p := range []string{"textKey", "format", "decimals"} {
				d.ed.SetProperty(all[0], p, screen.Value{})
			}
			d.ed.SetProperty(all[0], "text", screen.StringValue(shown))
			return all
		}) == nil {
			d.EditText()
		}
	}}
}

// translated is what the button for a translated text says, or "" for a
// widget without one.
func (d *Desk) translated(n *screen.Node) string {
	file := d.catalogue()
	if file == "" || !d.typeable(n) || d.ed.PropertyValue(n, "textKey").Kind != screen.String {
		return ""
	}
	return "Edit text in " + path.Base(file)
}

// translateButton is the row of the inspector below the key of a text.
func (d *Desk) translateButton(label string) widget.Widget {
	return primitives.Box(button.New(button.Text(label), button.PainterOpt(buttonPainter{s: d.s, framed: true}),
		button.OnClick(d.EditText), button.DisabledFn(func() bool { return d.compare.on }))).CrossAlign(primitives.CrossAxisStretch)
}

// drawAbout says beside the open field where its text goes, because that is
// not this screen alone.
func (s *stage) drawAbout(canvas widget.Canvas, e *edit) {
	const size, height, pad = 12, 24, 8
	all := s.Bounds()
	text := e.about + ", for every screen that uses it"
	w := canvas.MeasureText(text, size, false) + 2*pad
	if w > all.Width()-16 {
		text = e.about
		w = min(canvas.MeasureText(text, size, false)+2*pad, all.Width()-16)
	}
	box := e.box.TranslateXY(all.Min.X, all.Min.Y)
	x, y := min(box.Min.X, all.Max.X-w-8), box.Min.Y-height // it hides the size that the canvas shows there
	if y < all.Min.Y+4 {
		y = box.Max.Y + 4
	}
	r := geometry.NewRect(x, y, w, height)
	canvas.DrawRoundRect(r, s.d.s.color("surface"), 5)
	canvas.StrokeRoundRect(r, s.d.s.accent(), 5, 1)
	canvas.PushClip(r)
	canvas.DrawText(text, geometry.NewRect(x+pad, y, w-pad, height), size, s.d.s.color("onSurface"), false, widget.TextAlignLeft)
	canvas.PopClip()
}

// historyKey runs undo and redo, which are the desk's and not the canvas's.
func (d *Desk) historyKey(e *event.KeyEvent) bool {
	switch {
	case e.Key == event.KeyY, e.Key == event.KeyZ && e.Modifiers().IsShift():
		d.Redo()
	case e.Key == event.KeyZ:
		d.Undo()
	default:
		return false
	}
	return true
}

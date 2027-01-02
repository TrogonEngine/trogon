package designer

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Look returns the look that the section "Look" of the inspector shows: the
// selected one, or else the first in the selected text. It is nil if there is
// none.
func (e *Editor) Look() *screen.Node {
	_, look := e.lookPlace()
	return look
}

// lookPlace returns the selected text, or that around the selected look, and
// the look. There is no text around a look that is a file of its own. Both are
// nil where no look can be.
func (e *Editor) lookPlace() (text, look *screen.Node) {
	n := e.Selected()
	switch {
	case n == nil || e.err != nil:
		return nil, nil
	case e.takes(n, true):
		if i := slices.IndexFunc(n.Kids(), e.isLook); i >= 0 {
			look = n.Kids()[i]
		}
		return n, look
	case e.isLook(n):
		text, _ = e.file.Parent(n)
		return text, n
	}
	return nil, nil
}

// isLook reports whether a node is a look, or a form of effects.
func (e *Editor) isLook(n *screen.Node) bool {
	if t := e.typeOf(n.Type); t != nil {
		return t.IsLook()
	}
	return e.isEffect(n)
}

// SetLook gives the selected text a look in place of the one that [Editor.Look]
// returns, or takes it away if name is "". Other effects stay.
func (e *Editor) SetLook(name string) error { return e.setLook("", name) }

func (e *Editor) setLook(merge, name string) error {
	if look := e.Look(); look != nil && look.Type == name || look == nil && name == "" {
		return nil
	}
	fn, err := e.withLook(name)
	if err != nil {
		e.Say(err.Error())
		return err
	}
	return e.Change(merge, fn)
}

// withLook returns the change that [Editor.SetLook] makes.
func (e *Editor) withLook(name string) (func(f *screen.File) *screen.Node, error) { //nolint:gocognit // the steps belong together
	text, look := e.lookPlace()
	if text == nil && look == nil {
		return nil, errors.New("a look goes into a text or a button, select one first")
	}
	var fresh *screen.Node
	if name != "" { //nolint:nestif // the steps belong together
		all := e.looks()
		i := slices.IndexFunc(all, func(it Item) bool { return it.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("there is no look %s", name)
		}
		x, err := screen.Parse("", all[i].Text)
		if err != nil {
			return nil, err
		}
		fresh = x.Root
		if look != nil {
			own, _ := e.Props(fresh)
			if scale := look.Get("scale"); scale.Kind != screen.NoValue && slices.ContainsFunc(own, func(p screen.Prop) bool { return p.Name == "scale" }) {
				fresh.Set("scale", scale)
			}
		}
	} else if text == nil {
		return nil, errors.New("this file is a look, and needs one")
	}
	textAt, _ := e.file.PathOf(text)
	lookAt, _ := e.file.PathOf(look)
	inside := e.Selected() == look
	return func(f *screen.File) *screen.Node {
		var old, added *screen.Node
		if look != nil {
			old = f.At(lookAt)
		}
		if fresh != nil {
			added = fresh.Clone()
		}
		if text == nil { // the whole file
			for i, it := range old.Items {
				if it.Property {
					added.Items = slices.Insert(added.Items, min(i, len(added.Items)), it)
					added.OneLine = false
				}
			}
			f.Root = added
			return added
		}
		parent := f.At(textAt)
		switch {
		case added == nil:
			f.Remove(old)
			return parent
		case old == nil:
			parent.Insert(e.lookIndex(parent), added)
			return parent
		}
		for _, it := range parent.Items {
			if it.Child == old {
				it.Child = added // with the comments of the old one
			}
		}
		if inside {
			return added
		}
		return parent
	}, nil
}

// overlays are the effects that work on what is before them in a text, or
// anywhere.
var overlays = []string{"Shine", "Move", "Reveal", "Dissolve", "Glitch", "Reflection", "Trace", "Wipe", "Particles", "Veil", "Lightning", "Echo", "Rough", "Pixelate"}

// lookIndex returns where a new look goes in a text: over what is there, as it
// paints the whole letters, but below effects that need something to work on.
func (e *Editor) lookIndex(text *screen.Node) int {
	kids := text.Kids()
	i := len(kids)
	for i > 0 && slices.Contains(overlays, kids[i-1].Type) {
		i--
	}
	return i
}

// changeLook changes the look that [Editor.Look] returns, and keeps the
// selection.
func (e *Editor) changeLook(merge string, fn func(n *screen.Node)) error {
	look := e.Look()
	if look == nil {
		return errors.New("there is no look")
	}
	at, _ := e.file.PathOf(look)
	selected := e.selected
	return e.Change(merge, func(f *screen.File) *screen.Node {
		fn(f.At(at))
		return f.At(selected)
	})
}

// setOption sets an option or another property of the look. What the preset has
// anyway is not written.
func (e *Editor) setOption(merge, name string, v screen.Value) error {
	return e.changeLook(merge, func(n *screen.Node) {
		if o, def, ok := e.option(n, name); ok && e.sameValue(o, v, def) {
			v = screen.Value{}
		}
		n.Set(name, v)
	})
}

// usePreset changes a look to one of its presets, without options of its own.
func usePreset(k *looks.Look, n *screen.Node, name string) {
	for _, o := range k.Options {
		n.Unset(o.Name)
	}
	if name == "" || name == k.Presets[0].Name {
		n.Unset("preset")
	} else {
		n.Set("preset", screen.NameValue(name))
	}
}

// scaleOption is the scale of a look as an option. A file can have more.
var scaleOption = looks.Option{Name: "scale", Doc: "How strong it is for the size of the text.", Max: 2, Default: float32(1)}

// option returns an option of a look, or its scale, and the value it has
// without a setting: that of the preset or the default.
func (e *Editor) option(n *screen.Node, name string) (o looks.Option, def any, ok bool) {
	t := e.typeOf(n.Type)
	if t == nil || t.TextLook() == nil {
		return o, nil, false
	}
	k := t.TextLook()
	if name == scaleOption.Name {
		return scaleOption, scaleOption.Default, true
	}
	i := slices.IndexFunc(k.Options, func(o looks.Option) bool { return o.Name == name })
	if i < 0 {
		return o, nil, false
	}
	o = k.Options[i]
	def = o.Default
	for _, p := range k.Presets {
		if v, has := p.Settings[name]; has && p.Name == n.Get("preset").Text {
			def = v
		}
	}
	return o, def, true
}

// optionValue returns the value of an option as a file has it.
func optionValue(v any) screen.Value {
	switch x := v.(type) {
	case float32:
		return screen.NumberValue(math.Round(float64(x)*1e4) / 1e4)
	case widget.Color:
		return screen.ColorValue(x)
	case string:
		return screen.NameValue(x)
	}
	return screen.NameValue(fmt.Sprint(v))
}

// sameValue reports whether a value of a file is that of an option.
func (e *Editor) sameValue(o looks.Option, v screen.Value, is any) bool {
	want := optionValue(is)
	switch {
	case v.Kind != want.Kind:
		return false
	case o.Kind == looks.Number:
		return math.Abs(v.Num()-want.Num()) < 1e-4
	case o.Kind == looks.Color:
		c, ok := e.options.Look.Color(v)
		return ok && screen.ColorValue(c).Text == want.Text
	}
	return v.Text == want.Text
}

// looks returns all that the section "Look" offers: those without a group, the
// forms of the folder, and the others by their groups.
func (e *Editor) looks() []Item {
	all := slices.DeleteFunc(e.Items(), func(it Item) bool { return !it.Look && (!it.Form || !it.Effect) })
	slices.SortStableFunc(all, func(a, b Item) int {
		first := func(it Item) int {
			switch it.Group {
			case "":
				return 0
			case formGroup:
				return 1
			}
			return 2
		}
		return cmp.Or(cmp.Compare(first(a), first(b)), cmp.Compare(a.Group, b.Group), cmp.Compare(a.Name, b.Name))
	})
	return all
}

// formGroup is the group of the forms of effects.
const formGroup = "Saved"

// SaveLook writes all effects and looks of the selected text, in their order and
// with their settings, as one look into a file of the folder. The text has the
// new one in their place then.
func (e *Editor) SaveLook(name string) error {
	return e.said(e.makeLook(name, false, e.collected))
}

// newLook makes a look of what the selected text has, or of a simple start, and
// begins to change it.
func (e *Editor) newLook(name string) error {
	return e.said(e.makeLook(name, true, e.collected))
}

// copyLook makes a copy of a look, gives it to the selected text and begins to
// change it.
func (e *Editor) copyLook(from, name string) error {
	return e.said(e.makeLook(name, true, func() (*newLook, error) { return e.copyOf(from) }))
}

// checkFormName reports why a name cannot be that of a new form.
func (e *Editor) checkFormName(name string) error {
	for i, r := range name {
		capital := r >= 'A' && r <= 'Z'
		if i == 0 && !capital {
			return errors.New("the name starts with a capital letter, such as MyGold")
		}
		if !capital && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return errors.New("the name has only letters and digits, such as MyGold")
		}
	}
	if name == "" {
		return errors.New("the look needs a name, such as MyGold")
	}
	taken := strings.EqualFold(name+screen.Ext, path.Base(e.name))
	for _, t := range e.options.Library.Types() {
		taken = taken || strings.EqualFold(t.Name, name)
	}
	// Some systems take Gold.screen and gold.screen for the same.
	for _, file := range e.forms() {
		taken = taken || strings.EqualFold(path.Base(file), name+screen.Ext)
	}
	if taken {
		return fmt.Errorf("there is already something called %s", name)
	}
	return nil
}

// freeName returns a name for a form that is not taken.
func (e *Editor) freeName(name string) string {
	for i := 1; ; i++ {
		s := name
		if i > 1 {
			s += fmt.Sprint(i)
		}
		if err := e.checkFormName(s); err == nil || i == 100 {
			return s
		}
	}
}

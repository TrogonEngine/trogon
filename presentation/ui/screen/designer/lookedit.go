package designer

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// lookEdit is a saved look that is being changed. An editor for its file has the
// text with the changes, and the screen is built with that instead of the file,
// so that all that use the look show it at once.
type lookEdit struct {
	ed         *Editor
	name, file string
	disk       string // what the file holds, as far as known
	folder     fs.FS  // what the screen is built with otherwise
	files      *overlay

	// The look is as new as the editing, and Cancel takes both back.
	made string // its first text, "" if it was there before
	used string // the screen after the step that gave it the look, "" without one
}

// EditLook begins to change a look that is a file of the folder. The inspector
// shows its effects, and every text with the look shows the changes. Until
// [Editor.DoneLook] or [Editor.CancelLook] the screen itself cannot be changed,
// and Add, Undo and Redo are for the look. The file stays as it is until
// [Editor.WriteLook] or DoneLook.
func (e *Editor) EditLook(name string) error {
	return e.said(e.editLook(name))
}

func (e *Editor) editLook(name string) error {
	if err := e.canWrite(); err != nil {
		return err
	}
	file := e.fileOf(name)
	src, err := fs.ReadFile(e.options.Files, file)
	if err != nil {
		return fmt.Errorf("%s is not a saved look of this folder", name)
	}
	if err := e.WriteFile(file, string(src), string(src)); err != nil {
		return fmt.Errorf("%s cannot be changed: %w", name, err)
	}
	return e.openLook(name, string(src), string(src))
}

// folder returns the files as they are on the disk.
func (e *Editor) folder() fs.FS {
	if e.look != nil {
		return e.look.folder
	}
	return e.options.Files
}

// canWrite reports why the files of looks cannot be changed now.
func (e *Editor) canWrite() error {
	switch {
	case e.WriteFile == nil || e.options.Files == nil:
		return errors.New("this program cannot save looks here")
	case e.look != nil:
		return fmt.Errorf("finish the look %s first: Done keeps its changes, and Cancel drops them", e.look.name)
	}
	return nil
}

// said shows an error.
func (e *Editor) said(err error) error {
	if err != nil {
		e.Say(mistake(err))
	}
	return err
}

// mistake returns the first of the mistakes in a file, or another error.
func mistake(err error) string {
	if all := screen.Errors(nil); errors.As(err, &all) && len(all) > 0 {
		return all[0].Msg
	}
	if one := (*screen.Error)(nil); errors.As(err, &one) {
		return one.Msg
	}
	return err.Error()
}

// openLook edits text for a look whose file holds disk.
func (e *Editor) openLook(name, disk, text string) error {
	file := e.fileOf(name)
	f, err := screen.Parse(file, text)
	if err != nil {
		return fmt.Errorf("%s has a mistake: %s", path.Base(file), mistake(err))
	}
	if t := e.typeOf(f.Root.Type); t != nil && !t.IsEffect() {
		return fmt.Errorf("%s is not a look, but a part of a screen", name)
	}
	listed, err := asList(file, text)
	if err != nil {
		return err
	}
	o := e.options
	sub := NewEditor(file, listed, o)
	if err := sub.Err(); err != nil {
		return fmt.Errorf("%s has a mistake: %s", path.Base(file), mistake(err))
	}
	if text != disk { // what is opened has changes already
		sub.saved, _ = asList(file, disk)
	}
	l := &lookEdit{ed: sub, name: name, file: file, disk: disk, folder: o.Files}
	l.files = &overlay{FS: o.Files, name: file, text: text}
	sub.owner, sub.sample = e, e.textSize()
	sub.accept = func(f *screen.File, hidden []int) error { return e.showLook(l, f, hidden) }
	e.endPreview()
	e.EndMerge()
	e.look, e.options.Files, e.message = l, l.files, ""
	e.load(e.text)
	if kids := sub.file.Root.Kids(); len(kids) > 0 {
		sub.selected = screen.Path{0}
	}
	sub.OnChange(func() { e.message = sub.message; e.notify() })
	e.notify()
	return nil
}

// asList returns the text of a look as a list of effects. It may be a single one.
func asList(file, text string) (string, error) {
	f, err := screen.Parse(file, text)
	if err != nil || f.Root.Type == "Effects" { //nolint:goconst // the name of a type
		return text, err
	}
	f.WrapRoot("Effects")
	return screen.Format(f), nil
}

// without returns the text of a look without some of its effects.
func without(f *screen.File, hidden []int) (string, error) {
	text := screen.Format(f)
	if len(hidden) == 0 {
		return text, nil
	}
	f, err := screen.Parse("", text)
	if err != nil {
		return "", err
	}
	kids := f.Root.Kids()
	for _, i := range hidden {
		if i < len(kids) {
			f.Remove(kids[i])
		}
	}
	return screen.Format(f), nil
}

// showLook builds the screen with a look as it is now, but for its hidden
// effects.
func (e *Editor) showLook(l *lookEdit, f *screen.File, hidden []int) error {
	text, err := without(f, hidden)
	if err != nil {
		return err
	}
	if text == l.files.text || e.look != l || e.file == nil {
		l.files.text = text
		return nil
	}
	old := l.files.text
	l.files.text = text
	v, err := screen.Build(e.name, e.file, e.options)
	if err != nil {
		l.files.text = old
		return fmt.Errorf("%s would not work any more: %s", path.Base(e.name), mistake(err))
	}
	e.view, e.err = v, nil
	e.shown()
	return nil
}

// tryLook returns the screen with a change of the look that is being changed, or
// nil if it does not work.
func (e *Editor) tryLook(change func(f *screen.File) *screen.Node) *screen.View {
	l := e.look
	f, err := screen.Parse(l.file, l.ed.text)
	if err != nil {
		return nil
	}
	change(f)
	text, err := without(f, l.ed.hidden)
	if err != nil {
		return nil
	}
	old := l.files.text
	l.files.text = text
	defer func() { l.files.text = old }()
	v, err := screen.Build(e.name, e.file, e.options)
	if err != nil {
		return nil
	}
	return v
}

// textSize returns the font size of the selected text.
func (e *Editor) textSize() float32 {
	text, _ := e.lookPlace()
	if text != nil && e.view != nil {
		for w := e.view.WidgetOf(text); w != nil; {
			if t, ok := w.(*primitives.TextWidget); ok {
				return t.Style().FontSize
			}
			kids := w.Children()
			if len(kids) == 0 {
				break
			}
			w = kids[0]
		}
	}
	return 48
}

// target returns the editor that changes go to: that of the look that is being
// changed, or this one.
func (e *Editor) target() *Editor {
	if e.look != nil {
		return e.look.ed
	}
	return e
}

// toggleHidden shows the screen without an effect of the look, or with it again.
// The file keeps it. It is a step of undo.
func (e *Editor) toggleHidden(i int) {
	hidden := slices.DeleteFunc(slices.Clone(e.hidden), func(x int) bool { return x == i })
	if len(hidden) == len(e.hidden) {
		hidden = append(hidden, i)
		slices.Sort(hidden)
	}
	if e.accept != nil && e.said(e.accept(e.file, hidden)) != nil {
		return
	}
	e.remember("")
	e.hidden, e.message = hidden, ""
	e.notify()
}

// WriteLook writes the look that is being changed into its file, and goes on.
// Programs call it when they save the screen. If somebody else has changed the
// file, it only says so, with an error that wraps [ErrChanged], and replaces the
// file the next time. Without a look it does nothing.
func (e *Editor) WriteLook() error { return e.said(e.writeLook()) }

func (e *Editor) writeLook() error {
	l := e.look
	if l == nil {
		return nil
	}
	if l.ed.err != nil {
		return l.ed.err
	}
	if l.ed.Dirty() { //nolint:nestif // the steps belong together
		now, err := fs.ReadFile(l.folder, l.file)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if string(now) != l.disk {
			l.disk = string(now)
			what := "has changed"
			if len(now) == 0 {
				what = "is gone"
			}
			return changedError(path.Base(l.file) + " " + what + " on the disk. Save once more to write your look over it, or Cancel.")
		}
		if err := e.WriteFile(l.file, l.disk, l.ed.text); err != nil {
			return err
		}
		l.disk, l.ed.saved = l.ed.text, l.ed.text
	}
	l.made, l.used = "", "" // it is there to stay
	return nil
}

// changedError is an [ErrChanged] that says what to do.
type changedError string

func (e changedError) Error() string { return string(e) }
func (changedError) Unwrap() error   { return ErrChanged }

// DoneLook writes the look that is being changed, and goes back to the screen.
// See [Editor.WriteLook] for a file that somebody else has changed.
func (e *Editor) DoneLook() error {
	l := e.look
	if l == nil {
		return nil
	}
	changed := l.ed.Dirty() || l.made != ""
	if err := e.WriteLook(); err != nil {
		return err
	}
	e.closeLook()
	if changed {
		e.tell(l.name + " is saved.")
	}
	return nil
}

// CancelLook goes back to the screen and drops the changes of the look since it
// was last saved. A look that was made only now goes too, and the text gets back
// what it had.
func (e *Editor) CancelLook() error {
	l := e.look
	if l == nil {
		return nil
	}
	e.closeLook()
	if l.used != "" && l.used == e.text {
		e.takeBack()
	}
	if l.made != "" {
		if len(e.lookUses(l.name)) > 0 {
			return nil // somebody has begun to use it
		}
		if err := e.WriteFile(l.file, l.made, ""); err != nil {
			return e.said(err)
		}
		e.formsChanged()
	}
	return nil
}

func (e *Editor) closeLook() {
	l := e.look
	e.look, e.options.Files, e.message = nil, l.folder, ""
	e.load(e.text)
	e.notify()
}

// takeBack undoes the last change for good.
func (e *Editor) takeBack() {
	e.Undo()
	if n := len(e.redo); n > 0 {
		e.redo = e.redo[:n-1]
	}
}

// formsChanged reads the forms of the folder again.
func (e *Editor) formsChanged() {
	e.load(e.text)
	e.notify()
}

// lookRefresh takes over what others have written into the file of the look that
// is being changed, if it has no changes here.
func (e *Editor) lookRefresh() {
	l := e.look
	if l == nil {
		return
	}
	now, err := fs.ReadFile(l.folder, l.file)
	if err != nil || string(now) == l.disk {
		l.ed.load(l.ed.text) // another form or a picture
		return
	}
	if !l.ed.Dirty() {
		text, err := asList(l.file, string(now))
		if err == nil {
			before := l.ed.text
			l.ed.SetText(text)
			if l.ed.err == nil {
				l.disk, l.ed.saved = string(now), text
				return
			}
			l.ed.SetText(before)
		}
	}
	e.Say(path.Base(l.file) + " has changed on the disk. Done asks before it writes over that.")
}

// LookDraft is a look with changes that its file does not have.
type LookDraft struct {
	Name string // of the look
	Disk string // what its file held when the changes were begun
	Text string
}

// LookDraft returns the look that is being changed, if it has changes that are
// not saved, for a program that keeps them in case of a crash.
func (e *Editor) LookDraft() (LookDraft, bool) {
	if e.look == nil || !e.look.ed.Dirty() || e.look.ed.file == nil {
		return LookDraft{}, false
	}
	return LookDraft{e.look.name, e.look.disk, e.look.ed.text}, true
}

// ResumeLook goes on with the changes of [Editor.LookDraft]. If the file has
// another text by now, saving asks first.
func (e *Editor) ResumeLook(d LookDraft) error {
	err := e.canWrite()
	if err == nil {
		err = e.openLook(d.Name, d.Disk, d.Text)
	}
	return e.said(err)
}

// lookUse is a file that uses a look.
type lookUse struct {
	file  string
	nodes []*screen.Node // none if the file has a mistake, and only has the word
}

// lookUses returns the files of the folder that use a look, the open one first.
// Other folders cannot use it, as a form is for the files next to it.
func (e *Editor) lookUses(name string) (all []lookUse) {
	in := func(file, text string) {
		u := lookUse{file: path.Base(file)}
		f, err := screen.Parse(file, text)
		if err != nil {
			if strings.Contains(text, name) {
				all = append(all, u)
			}
			return
		}
		f.Root.Walk(func(n *screen.Node) bool {
			if n.Type == name {
				u.nodes = append(u.nodes, n)
			}
			return true
		})
		if len(u.nodes) > 0 {
			all = append(all, u)
		}
	}
	in(e.name, e.text)
	open := len(all) > 0
	for _, file := range e.forms() {
		file = path.Clean(file)
		if file == path.Clean(e.fileOf(name)) || open && file == path.Clean(e.name) {
			continue
		}
		if src, err := fs.ReadFile(e.options.Files, file); err == nil {
			in(file, string(src))
		}
	}
	return all
}

// DeleteLook deletes the file of a look, unless a file of the folder uses it.
func (e *Editor) DeleteLook(name string) error { return e.said(e.deleteLook(name)) }

func (e *Editor) deleteLook(name string) error {
	if err := e.canWrite(); err != nil {
		return err
	}
	if err := e.canDelete(name); err != nil {
		return err
	}
	file := e.fileOf(name)
	src, err := fs.ReadFile(e.options.Files, file)
	if err != nil || len(src) == 0 || !e.isEffect(&screen.Node{Type: name}) {
		return fmt.Errorf("%s is not a saved look of this folder", name)
	}
	if err := e.WriteFile(file, string(src), ""); err != nil {
		return err
	}
	e.formsChanged()
	e.tell(name + " is deleted.")
	return nil
}

// canDelete reports which file needs a look.
func (e *Editor) canDelete(name string) error {
	uses := e.lookUses(name)
	if len(uses) == 0 {
		return nil
	}
	u := uses[0]
	open := u.file == path.Base(e.name)
	switch {
	case len(u.nodes) == 0:
		return fmt.Errorf("%s has a mistake and mentions %s", u.file, name)
	case open && !strings.Contains(e.text, name):
		return fmt.Errorf("the saved %s still uses %s. Save the screen first", u.file, name)
	}
	return fmt.Errorf("%s uses %s. Give it another look first", u.file, name)
}

// makeLook writes a new look and puts it where it belongs: what comes from
// returns. edit is whether to go on with changing it.
func (e *Editor) makeLook(name string, edit bool, from func() (*newLook, error)) error {
	err := e.canWrite()
	if err == nil {
		err = e.checkFormName(name)
	}
	if err != nil {
		return err
	}
	made, err := from()
	if err != nil {
		return err
	}
	file := e.fileOf(name)
	// It must work by itself before there is a file.
	f, err := screen.Parse(file, made.text)
	if err == nil {
		_, err = screen.Build(file, f, e.options)
	}
	if err != nil {
		return err
	}
	if err := e.WriteFile(file, "", made.text); err != nil {
		return err
	}
	e.effects = nil
	steps := len(e.undo)
	e.EndMerge()
	if made.use != nil {
		if err = e.change("", func(f *screen.File) *screen.Node { return made.use(f, name) }); err != nil {
			err = errors.Join(err, e.WriteFile(file, made.text, ""))
			e.formsChanged()
			return err
		}
	}
	used := ""
	if len(e.undo) > steps {
		used = e.text
	}
	e.formsChanged()
	if !edit {
		e.tell(name + " is one of the looks now.")
		return nil
	}
	if err := e.editLook(name); err != nil {
		return err
	}
	e.look.made, e.look.used = made.text, used
	return nil
}

// newLook is the text of a new look, and what gives it to the screen.
type newLook struct {
	text string
	use  func(f *screen.File, name string) *screen.Node // may be nil
}

// editLookOf gives the text a saved look, if it has another, and begins to
// change it. Cancel takes both back.
func (e *Editor) editLookOf(name string) error {
	e.EndMerge()
	steps := len(e.undo)
	if err := e.setLook("", name); err != nil {
		return err
	}
	used := len(e.undo) > steps
	if err := e.EditLook(name); err != nil {
		if used {
			said := e.message
			e.takeBack()
			e.Say(said)
		}
		return err
	}
	if used {
		e.look.used = e.text
	}
	return nil
}

// starter is what a new look has for a text without effects.
const starter = `Effects { Shadow { y: 3; blur: 6; color: "#0008" }; Fill { colors: ["#ffffff", "#9fc5ff"]; angle: 90 } }`

// collected returns all that the selected text has as a new look in its place:
// the effects and looks in their order, with their comments.
func (e *Editor) collected() (*newLook, error) {
	text, look := e.lookPlace()
	if text == nil {
		if look == nil {
			return nil, errors.New("a look goes into a text or a button, select one first")
		}
		return e.copied(look) // of a file that is a look
	}
	at, _ := e.file.PathOf(text)
	root := &screen.Node{Type: "Effects"}
	if len(text.Kids()) == 0 {
		f, err := screen.Parse("", starter)
		if err != nil {
			return nil, err
		}
		root = f.Root
		root.OneLine = false
	} else {
		for _, it := range text.Clone().Items {
			if it.Child != nil {
				root.Items = append(root.Items, it)
			}
		}
	}
	options, err := e.bind(root)
	if err != nil {
		return nil, err
	}
	return &newLook{text: screen.Format(&screen.File{Root: root}), use: func(f *screen.File, name string) *screen.Node {
		text := f.At(at)
		first := slices.IndexFunc(text.Items, func(it *screen.Item) bool { return it.Child != nil })
		if first < 0 {
			first = len(text.Items)
		}
		text.Items = slices.DeleteFunc(text.Items, func(it *screen.Item) bool { return it.Child != nil })
		text.Items = slices.Insert(text.Items, min(first, len(text.Items)), &screen.Item{Child: useOf(name, options)})
		text.OneLine = false
		return text
	}}, nil
}

// useOf returns what gives a look its options by the names that the screen has.
func useOf(name string, options []string) *screen.Node {
	n := &screen.Node{Type: name, OneLine: true}
	for _, o := range options {
		n.Set(o, screen.NameValue(o))
	}
	return n
}

// bind declares the properties of the screen that effects use as options of a
// new look, and returns their names.
func (e *Editor) bind(root *screen.Node) (names []string, err error) {
	var value func(prop string, v screen.Value)
	value = func(prop string, v screen.Value) {
		for _, x := range v.List {
			value(prop, x)
		}
		if v.Kind != screen.Name || slices.Contains(names, v.Text) {
			return
		}
		if strings.HasPrefix(v.Text, "item.") {
			err = fmt.Errorf("%s is %s, which only a list has", prop, v.Text)
		}
		for _, of := range e.file.Root.Items {
			if of.Property && of.Name == v.Text {
				names = append(names, v.Text)
				root.Items = slices.Insert(root.Items, len(names)-1, &screen.Item{Name: of.Name, Property: true, Value: of.Value})
			}
		}
	}
	root.Walk(func(n *screen.Node) bool {
		for _, it := range slices.Clone(n.Items) {
			if !it.Property && it.Child == nil {
				value(it.Name, it.Value)
			}
		}
		return true
	})
	return names, err
}

// copied returns a copy of a look with its settings, in its place.
func (e *Editor) copied(look *screen.Node) (*newLook, error) {
	if e.typeOf(look.Type) == nil {
		src, err := fs.ReadFile(e.options.Files, e.fileOf(look.Type))
		if err != nil {
			return nil, err
		}
		return &newLook{text: string(src), use: e.inPlaceOf(look, func(name string) *screen.Node {
			n := look.Clone() // the options are the same
			n.Type = name
			return n
		})}, nil
	}
	own := look.Clone()
	own.Items = slices.DeleteFunc(own.Items, func(it *screen.Item) bool { return it.Property })
	root := &screen.Node{Type: "Effects"}
	root.Insert(0, own)
	root.OneLine = false
	options, err := e.bind(root)
	if err != nil {
		return nil, err
	}
	return &newLook{text: screen.Format(&screen.File{Root: root}), use: e.inPlaceOf(look, func(name string) *screen.Node { return useOf(name, options) })}, nil
}

// inPlaceOf puts another look into the place of one of the screen. A file that
// is a look itself stays as it is.
func (e *Editor) inPlaceOf(look *screen.Node, with func(name string) *screen.Node) func(f *screen.File, name string) *screen.Node {
	at, ok := e.file.PathOf(look)
	if !ok || len(at) == 0 {
		return nil
	}
	selected := e.selected
	return func(f *screen.File, name string) *screen.Node {
		parent, old := f.At(at[:len(at)-1]), f.At(at)
		for _, it := range parent.Items {
			if it.Child == old {
				it.Child = with(name)
			}
		}
		return f.At(selected)
	}
}

// copyOf returns a copy of a look that the selected text gets. If it has that
// look already, the settings stay.
func (e *Editor) copyOf(name string) (*newLook, error) {
	if look := e.Look(); look != nil && look.Type == name {
		return e.copied(look)
	}
	give, err := e.withLook(name)
	if err != nil {
		return nil, err
	}
	// given returns the look that a change of the screen has added.
	given := func(f *screen.File) (selected, look *screen.Node) {
		selected = give(f)
		if selected.Type == name {
			return selected, selected
		}
		kids := selected.Kids()
		return selected, kids[slices.IndexFunc(kids, func(k *screen.Node) bool { return k.Type == name })]
	}
	trial, err := screen.Parse(e.name, e.text)
	if err != nil {
		return nil, err
	}
	_, look := given(trial) // has also the scale of the one before
	made, err := e.copied(look)
	if err != nil {
		return nil, err
	}
	made.use = func(f *screen.File, as string) *screen.Node {
		selected, look := given(f)
		look.Type = as
		if e.typeOf(name) != nil {
			look.Items = nil // they are in the file of the new one
		}
		return selected
	}
	return made, nil
}

// asOption makes a property of the selected effect an option of the look, with a
// name and what it is without a setting.
func (e *Editor) asOption(prop, name string, def screen.Value) error {
	n := e.Selected()
	if n == nil {
		return errors.New("select an effect first")
	}
	if err := e.checkOption(n, prop, name); err != nil {
		return err
	}
	if def.Kind == screen.NoValue {
		return errors.New("the option needs a value for texts that do not set it")
	}
	at := e.selected
	return e.Change("", func(f *screen.File) *screen.Node {
		i := 0
		for i < len(f.Root.Items) && f.Root.Items[i].Property {
			i++
		}
		f.Root.Items = slices.Insert(f.Root.Items, i, &screen.Item{Name: name, Property: true, Value: def})
		f.Root.OneLine = false
		f.At(at).Set(prop, screen.NameValue(name))
		return f.At(at)
	})
}

func (e *Editor) checkOption(n *screen.Node, prop, name string) error {
	for i, r := range name {
		if small := r >= 'a' && r <= 'z'; !small && (i == 0 || (r < 'A' || r > 'Z') && (r < '0' || r > '9')) {
			return errors.New("the name starts with a small letter and has only letters and digits, such as edgeColor")
		}
	}
	if name == "" {
		return errors.New("the option needs a name, such as edgeColor")
	}
	if slices.ContainsFunc(e.file.Root.Items, func(it *screen.Item) bool { return it.Property && it.Name == name }) {
		return fmt.Errorf("there is already an option %s", name)
	}
	if slices.Contains([]string{"true", "false", "id", "property"}, name) { //nolint:goconst // how a file writes it
		return fmt.Errorf("%s means something else here, choose another name", name)
	}
	// A word of the property would win over the option.
	own, _ := e.Props(n)
	for _, p := range own {
		_, color := e.options.Look.Color(screen.NameValue(name))
		if p.Name == prop && (slices.Contains(p.Choices, name) || color && (p.Kind == screen.KindColor || p.Kind == screen.KindColors)) {
			return fmt.Errorf("%s is one of the values of %s, choose another name", name, prop)
		}
	}
	return nil
}

// optionName returns a name for an option that is not taken.
func (e *Editor) optionName(n *screen.Node, prop string) string {
	long := strings.ToLower(n.Type[:1]) + n.Type[1:] + strings.ToUpper(prop[:1]) + prop[1:]
	for i, name := range []string{prop, long, long + "2", long + "3", long + "4"} {
		if e.checkOption(n, prop, name) == nil || i == 4 {
			return name
		}
	}
	return ""
}

// defaultOf returns what a property of an effect or a look is without a setting,
// if that is known.
func (e *Editor) defaultOf(n *screen.Node, prop string) screen.Value {
	if _, def, ok := e.option(n, prop); ok {
		return optionValue(def)
	}
	if t := e.typeOf(n.Type); t != nil {
		return t.DefaultOf(prop)
	}
	if f := e.form(n.Type); f != nil {
		for _, it := range f.Root.Items {
			if it.Property && it.Name == prop {
				return it.Value
			}
		}
	}
	return screen.Value{}
}

// optionValueOf returns what an option of this look is without a setting.
func (e *Editor) optionValueOf(name string) screen.Value {
	if e.file != nil {
		for _, it := range e.file.Root.Items {
			if it.Property && it.Name == name {
				return it.Value
			}
		}
	}
	return screen.Value{}
}

// setOptionValue changes what an option is without a setting.
func (e *Editor) setOptionValue(name string, v screen.Value) error {
	if v.Kind == screen.NoValue {
		return nil // while the user types another one
	}
	at := e.selected
	return e.Change("option "+name, func(f *screen.File) *screen.Node {
		for _, it := range f.Root.Items {
			if it.Property && it.Name == name {
				it.Value = v
			}
		}
		return f.At(at)
	})
}

// dropOption makes an option a plain value again.
func (e *Editor) dropOption(name string) error {
	def, at := e.optionValueOf(name), e.selected
	var plain func(v screen.Value) screen.Value
	plain = func(v screen.Value) screen.Value {
		if v.Kind == screen.Name && v.Text == name {
			return def
		}
		v.List = slices.Clone(v.List)
		for i, x := range v.List {
			v.List[i] = plain(x)
		}
		return v
	}
	return e.Change("", func(f *screen.File) *screen.Node {
		f.Root.Walk(func(n *screen.Node) bool {
			for _, it := range n.Items {
				if it.Child == nil && !it.Property {
					it.Value = plain(it.Value)
				}
			}
			return true
		})
		n := f.At(at)
		f.Root.Items = slices.DeleteFunc(f.Root.Items, func(it *screen.Item) bool { return it.Property && it.Name == name })
		return n
	})
}

// dropLookOption is [Editor.dropOption] for the look that is being changed. It
// refuses if a file sets the option, as that would not work any more.
func (e *Editor) dropLookOption(name string) error {
	for _, u := range e.lookUses(e.look.name) {
		if slices.ContainsFunc(u.nodes, func(n *screen.Node) bool { return n.Get(name).Kind != screen.NoValue }) {
			err := fmt.Errorf("%s sets %s. Take that away first", u.file, name)
			e.Say(err.Error())
			return err
		}
	}
	return e.look.ed.dropOption(name)
}

// overlay is a folder in which one file has another text.
type overlay struct {
	fs.FS
	name, text string
}

func (o *overlay) Open(name string) (fs.File, error) {
	if name == o.name {
		return &overlaid{strings.NewReader(o.text), o}, nil
	}
	return o.FS.Open(name)
}

// ReadDir lists what is there, with the file.
func (o *overlay) ReadDir(name string) ([]fs.DirEntry, error) {
	all, err := fs.ReadDir(o.FS, name)
	if name == path.Dir(o.name) && !slices.ContainsFunc(all, func(d fs.DirEntry) bool { return d.Name() == path.Base(o.name) }) {
		all = append(all, fs.FileInfoToDirEntry(&overlaid{of: o}))
	}
	return all, err
}

// overlaid is that file, and what is known about it.
type overlaid struct {
	*strings.Reader
	of *overlay
}

func (f *overlaid) Stat() (fs.FileInfo, error) { return f, nil }
func (*overlaid) Close() error                 { return nil }
func (f *overlaid) Name() string               { return path.Base(f.of.name) }
func (f *overlaid) Size() int64                { return int64(len(f.of.text)) }
func (*overlaid) Mode() fs.FileMode            { return 0o644 }
func (*overlaid) ModTime() time.Time           { return time.Time{} }
func (*overlaid) IsDir() bool                  { return false }
func (*overlaid) Sys() any                     { return nil }

var _ fs.ReadDirFS = (*overlay)(nil)

// Package designer is a visual editor for screen files, made of widgets:
// the screen as it looks, its structure, and the properties of the selected
// widget. It edits the layout of any program that uses package screen, and
// needs neither its code nor its data.
//
//	ed, err := designer.Open("settings.screen", screen.Options{Files: os.DirFS("ui")})
//	window.SetRoot(designer.New(ed))
package designer

import (
	"errors"
	"fmt"
	"image"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/ui/geometry"
	"github.com/trogonengine/trogon/ui/offscreen"
	"github.com/trogonengine/trogon/ui/primitives"
	"github.com/trogonengine/trogon/ui/screen"
	"github.com/trogonengine/trogon/ui/widget"
)

// Editor is a screen file being edited. Every change is one step of undo,
// and is refused if the file would no longer work. Use it from one
// goroutine.
type Editor struct {
	// WriteFile changes the files of looks in the folder of the screen, such as
	// MyGold.screen, whose name is one in Options.Files. The file must hold old
	// still, or else the function changes nothing and returns an error that wraps
	// [ErrChanged]. An empty old makes a new file, an empty text removes it, and
	// a text like old only finds out whether the file can be changed.
	//
	// [Folder] does that on a disk. Without a function nothing in the editor
	// creates, changes or deletes looks.
	WriteFile func(name, old, text string) error

	name         string
	options      screen.Options
	text         string
	saved        string
	file         *screen.File
	err          error        // of the file, if it was opened with mistakes
	view         *screen.View // nil as long as err is set
	root         widget.Widget
	size         geometry.Size
	device       Device
	displayScale float32
	scope        string // the condition that changes are for, see [Editor.SetScope]
	rects        map[*screen.Node]geometry.Rect
	effects      map[string]bool // whether a type is an effect, as far as known

	selected screen.Path // nil is nothing
	problems []Problem
	message  string
	told     string // the last message that is no mistake

	undo, redo []step
	merge      string // what the last step may be merged with
	clipboard  string

	listeners []func()

	loads     int // how often forms and pictures may have changed
	trial     *trial
	onPreview []func()

	look *lookEdit // the saved look that is being changed, or nil

	// Of the editor for the file of a look.
	owner  *Editor                                  // that of the screen
	accept func(f *screen.File, hidden []int) error // may refuse a change
	hidden []int                                    // the effects that the screen goes without for now
	sample float32                                  // font size of the text that shows the look
}

// trial is a change that the canvas shows, and the file does not have.
type trial struct {
	change func(f *screen.File) *screen.Node
	built  bool
	root   widget.Widget // nil if it does not work
}

type step struct {
	text     string
	selected screen.Path
	hidden   []int
}

// step returns the state now.
func (e *Editor) step() step { return step{e.text, e.selected, e.hidden} }

// Problem is something that does not fit on the screen.
type Problem struct {
	Node *screen.Node // of [Editor.File]
	Text string
}

// Open reads a screen file to edit it. The editor shows names of the
// program's values in place of those that o.Data lacks. It also opens a
// file with mistakes, see [Editor.Err], but not one that cannot be read.
func Open(name string, o screen.Options) (*Editor, error) {
	if o.Files == nil {
		return nil, errors.New("designer: no files to open " + name + " from")
	}
	src, err := fs.ReadFile(o.Files, name)
	if err != nil {
		return nil, err
	}
	return NewEditor(name, string(src), o), nil
}

// NewEditor edits a text that is not read from a file. An empty one starts
// a new screen.
func NewEditor(name, text string, o screen.Options) *Editor {
	o.Data.Preview = true
	if o.Library == nil {
		o.Library = screen.NewLibrary()
	}
	if o.Look == nil {
		o.Look = screen.DefaultLook()
	}
	if o.Size.Width < 1 || o.Size.Height < 1 {
		o.Size = geometry.Sz(1280, 720)
	}
	e := &Editor{name: name, options: o, size: o.Size, device: Device{Pixels: o.Size}, displayScale: 1, saved: text}
	if strings.TrimSpace(text) == "" {
		text = "Column {\n    padding: 24\n    gap: 12\n}\n"
	}
	e.load(text)
	return e
}

// load shows a text, whether it works or not.
func (e *Editor) load(text string) {
	e.text = text
	e.loads++
	e.view, e.file, e.problems, e.effects = nil, nil, nil, nil
	if e.file, e.err = screen.Parse(e.name, text); e.err == nil {
		e.view, e.err = screen.Build(e.name, e.file, e.options)
	}
	if e.err == nil && e.accept != nil {
		e.err = e.accept(e.file, e.hidden)
	}
	e.shown()
}

// shown lays the view out after a change.
func (e *Editor) shown() {
	e.problems, e.root, e.rects, e.trial = nil, nil, map[*screen.Node]geometry.Rect{}, nil
	if e.file == nil || e.file.At(e.selected) == nil {
		e.selected = nil
	}
	if e.view == nil {
		return
	}
	e.root = e.laidOut(e.view)
	e.measure(e.root, geometry.Point{})
	for _, p := range widget.LayoutProblems(e.root) {
		n := e.view.NodeOf(p.Child)
		if n == nil {
			n = e.view.NodeOf(p.Widget)
		}
		text := p.String()
		if n != nil && !slices.ContainsFunc(e.problems, func(x Problem) bool { return x.Node == n && x.Text == text }) {
			e.problems = append(e.problems, Problem{n, text})
		}
	}
}

// laidOut returns what shows a view in the window.
func (e *Editor) laidOut(v *screen.View) widget.Widget {
	// An anchor places the screen, and it fills otherwise.
	root := primitives.Stack(v.Root).Width(e.size.Width).Height(e.size.Height)
	widget.LayoutChild(root, widget.NewContext(), geometry.Tight(e.size))
	return root
}

// preview shows a change on the canvas without making it, until endPreview or
// a real change. While a look is being changed, the change is one of that.
func (e *Editor) preview(change func(f *screen.File) *screen.Node) {
	if e.owner != nil {
		e.owner.preview(change)
		return
	}
	e.trial = &trial{change: change}
	call(e.onPreview)
}

func (e *Editor) endPreview() {
	if e.owner != nil {
		e.owner.endPreview()
		return
	}
	if e.trial != nil {
		e.trial = nil
		call(e.onPreview)
	}
}

// shownRoot returns what the canvas shows. It makes a preview only now, as keys
// and the pointer may pass many.
func (e *Editor) shownRoot() widget.Widget {
	t := e.trial
	if t == nil || e.root == nil {
		return e.root
	}
	if !t.built { //nolint:nestif // the steps belong together
		t.built = true
		if e.look != nil {
			if v := e.tryLook(t.change); v != nil {
				t.root = e.laidOut(v)
			}
		} else if f, err := screen.Parse(e.name, e.text); err == nil {
			t.change(f)
			if v, err := screen.Build(e.name, f, e.options); err == nil {
				t.root = e.laidOut(v)
			}
		}
	}
	if t.root == nil {
		return e.root
	}
	return t.root
}

// measure notes where the widgets of the file's nodes are.
func (e *Editor) measure(w widget.Widget, at geometry.Point) {
	b, ok := w.(interface{ Bounds() geometry.Rect })
	if !ok {
		return
	}
	r := b.Bounds().Translate(at)
	if n := e.view.NodeOf(w); n != nil && e.view.WidgetOf(n) == w {
		e.rects[n] = r
	}
	for _, c := range w.Children() {
		e.measure(c, r.Min)
	}
}

// Rect returns where the widget of a node stands on the screen. For an effect
// it is the text.
func (e *Editor) Rect(n *screen.Node) geometry.Rect {
	for e.isEffect(n) && e.file != nil {
		parent, _ := e.file.Parent(n)
		if parent == nil {
			break
		}
		n = parent
	}
	return e.rects[n]
}

// isEffect reports whether a node stands inside a Text.
func (e *Editor) isEffect(n *screen.Node) bool {
	if n == nil {
		return false
	}
	if is, known := e.effects[n.Type]; known {
		return is
	}
	if e.effects == nil {
		e.effects = map[string]bool{}
	}
	e.effects[n.Type] = false // if the form contains itself
	is := false
	if t := e.typeOf(n.Type); t != nil {
		is = t.IsEffect()
	} else if f := e.form(n.Type); f != nil {
		is = e.isEffect(f.Root)
	}
	e.effects[n.Type] = is
	return is
}

// typeOf returns a type of the library, or nil for a form. A form wins over a
// look with its name, but for the file of the form itself.
func (e *Editor) typeOf(name string) *screen.Type {
	t := e.options.Library.Type(name)
	if t == nil || !t.IsLook() || e.options.Files == nil {
		return t
	}
	file := e.fileOf(name)
	if file == path.Clean(e.name) {
		return t
	}
	if _, err := fs.Stat(e.options.Files, file); err != nil {
		return t
	}
	return nil
}

// fileOf returns the file that a form has.
func (e *Editor) fileOf(form string) string {
	return path.Join(path.Dir(e.name), form+screen.Ext)
}

// form returns the file that a type stands for, or nil.
func (e *Editor) form(name string) *screen.File {
	if e.options.Files == nil {
		return nil
	}
	file := e.fileOf(name)
	src, err := fs.ReadFile(e.options.Files, file)
	if err != nil {
		return nil
	}
	f, err := screen.Parse(file, string(src))
	if err != nil {
		return nil
	}
	return f
}

// NodeAt returns the node at a point of the screen: the front one, and the
// innermost.
func (e *Editor) NodeAt(p geometry.Point) *screen.Node { return e.nodeAtBut(nil, p) }

// nodeAtBut looks through one widget.
func (e *Editor) nodeAtBut(but *screen.Node, p geometry.Point) *screen.Node {
	if e.view == nil {
		return nil
	}
	var find func(n *screen.Node) *screen.Node
	find = func(n *screen.Node) *screen.Node {
		if n == but {
			return nil
		}
		kids := n.Kids()
		for i := len(kids) - 1; i >= 0; i-- {
			if found := find(kids[i]); found != nil {
				return found
			}
		}
		if e.rects[n].Contains(p) {
			return n
		}
		return nil
	}
	return find(e.file.Root)
}

// OnChange adds a function to call after the text, the selection, the size
// or the message has changed. The returned function removes it.
func (e *Editor) OnChange(fn func()) (remove func()) { return listen(&e.listeners, fn) }

func (e *Editor) notify() { call(e.listeners) }

func listen(to *[]func(), fn func()) (remove func()) {
	*to = append(*to, fn)
	i := len(*to) - 1
	return func() { (*to)[i] = nil }
}

func call(all []func()) {
	for _, fn := range all {
		if fn != nil {
			fn()
		}
	}
}

// Name returns the name of the file.
func (e *Editor) Name() string { return e.name }

// Options returns what screens are made with.
func (e *Editor) Options() screen.Options { return e.options }

// Text returns the file as it is now.
func (e *Editor) Text() string { return e.text }

// Dirty reports whether the text differs from what was opened or saved last, or
// a look is being changed that is not saved.
func (e *Editor) Dirty() bool { return e.text != e.saved || e.look != nil && e.look.ed.Dirty() }

// SavedText returns what was opened or saved last.
func (e *Editor) SavedText() string { return e.saved }

// Saved tells the editor that a text is now in the file.
func (e *Editor) Saved(text string) { e.saved = text; e.notify() }

// SetText replaces the file, such as after it changed outside the editor. It
// can be undone.
func (e *Editor) SetText(text string) {
	if text == e.text {
		return
	}
	e.remember("")
	e.load(text)
	e.message = ""
	e.notify()
}

// Refresh builds the screen again after a form or a picture has changed.
func (e *Editor) Refresh() {
	e.lookRefresh()
	e.load(e.text)
	e.notify()
}

// File returns the parsed file, or nil if it has a syntax error. Do not
// change it; use the methods of the editor.
func (e *Editor) File() *screen.File { return e.file }

// Err returns the mistakes in the file. While there are any, nothing is
// shown, and only [Editor.SetText] and undo can change the file.
func (e *Editor) Err() error { return e.err }

// Message returns why the last change was refused, or "".
func (e *Editor) Message() string { return e.message }

// Say shows a message in the status line until the next change.
func (e *Editor) Say(message string) { e.message = message; e.notify() }

// tell says what was done, which is no mistake.
func (e *Editor) tell(message string) { e.told = message; e.Say(message) }

// Problems returns what does not fit at the current size.
func (e *Editor) Problems() []Problem { return e.problems }

// Picture draws the screen, with scale pixels for each pixel of the layout.
// It returns nil for a file with mistakes.
func (e *Editor) Picture(scale float32) *image.RGBA {
	img, _ := e.PictureAt(scale, time.Now())
	return img
}

// PictureAt is like [Editor.Picture] for animations, which start with the
// first picture after a change. animated is whether a later one differs.
func (e *Editor) PictureAt(scale float32, now time.Time) (img *image.RGBA, animated bool) {
	return e.draw(e.root, scale, now)
}

func (e *Editor) draw(root widget.Widget, scale float32, now time.Time) (img *image.RGBA, animated bool) {
	if root == nil {
		return nil, false
	}
	background, ok := e.options.Look.Colors["background"]
	if !ok {
		background = widget.Hex(0x24282F)
	}
	r := offscreen.NewRenderer(int(e.size.Width), int(e.size.Height), offscreen.WithScale(scale), offscreen.WithBackground(background), offscreen.WithNow(now))
	r.Render(root)
	return r.Image(), r.Animated()
}

// Size returns the size of the window that the screen is shown in.
func (e *Editor) Size() geometry.Size { return e.size }

// SetSize shows the screen in a window of another size.
func (e *Editor) SetSize(s geometry.Size) {
	if s.Width < 1 || s.Height < 1 || s == e.size {
		return
	}
	e.device.Pixels = s.Scale(e.PixelRatio())
	e.resize(s)
}

func (e *Editor) resize(s geometry.Size) {
	if e.size == s {
		e.notify()
		return
	}
	e.size, e.options.Size = s, s
	if it, err := whenOf(e.scope); err != nil || !it.When.Holds(s) {
		e.scope = ""
	}
	e.load(e.text)
	e.notify()
}

// Sizes returns the size of the canvas, and others at which when blocks of the
// file change the layout, for [Editor.SetSize]. See [screen.View.Sizes].
func (e *Editor) Sizes() []geometry.Size {
	if e.view == nil {
		return []geometry.Size{e.size}
	}
	return e.view.Sizes()
}

// Selected returns the selected node of [Editor.File], or nil.
func (e *Editor) Selected() *screen.Node {
	if e.selected == nil || e.file == nil {
		return nil
	}
	return e.file.At(e.selected)
}

// Select selects a node of [Editor.File], or nothing if it is nil.
func (e *Editor) Select(n *screen.Node) {
	var p screen.Path
	if n != nil && e.file != nil {
		p, _ = e.file.PathOf(n)
	}
	if (p == nil) == (e.selected == nil) && slices.Equal(p, e.selected) {
		return
	}
	e.selected, e.merge, e.message = p, "", ""
	e.notify()
}

// SelectParent selects the widget around the selected one.
func (e *Editor) SelectParent() {
	if len(e.selected) > 0 {
		e.Select(e.file.At(e.selected[:len(e.selected)-1]))
	} else {
		e.Select(nil)
	}
}

// SelectNext selects the widget that stands by steps further in the file.
func (e *Editor) SelectNext(by int) {
	if e.file == nil {
		return
	}
	var all []*screen.Node
	e.file.Root.Walk(func(n *screen.Node) bool { all = append(all, n); return true })
	i := slices.Index(all, e.Selected())
	if i < 0 && by < 0 {
		i = 0
	}
	e.Select(all[((i+by)%len(all)+len(all))%len(all)])
}

// Change edits the file. fn gets a copy of it and returns the node to
// select, or nil to select nothing; return the same one to keep it selected.
// Steps with the same merge, unless it is "", are undone together.
//
// If the change would break the file, the editor keeps the old one and
// returns the error.
func (e *Editor) Change(merge string, fn func(f *screen.File) *screen.Node) error {
	err := e.change(merge, fn)
	e.message = ""
	if err != nil {
		e.message = mistake(err)
	}
	e.notify()
	return err
}

func (e *Editor) change(merge string, fn func(f *screen.File) *screen.Node) error {
	if e.err != nil {
		return e.err
	}
	if e.look != nil {
		return fmt.Errorf("finish the look %s first: Done keeps its changes, and Cancel drops them", e.look.name)
	}
	f, err := screen.Parse(e.name, e.text)
	if err != nil {
		return err
	}
	before := f.Root.Kids()
	var selected screen.Path
	if n := fn(f); n != nil {
		selected, _ = f.PathOf(n)
	}
	var hidden []int // the same ones, wherever they are now
	for i, n := range f.Root.Kids() {
		if slices.Contains(e.hidden, slices.Index(before, n)) {
			hidden = append(hidden, i)
		}
	}
	text := screen.Format(f)
	if text == e.text {
		e.selected = selected
		return nil
	}
	if f, err = screen.Parse(e.name, text); err != nil {
		return err
	}
	view, err := screen.Build(e.name, f, e.options)
	if err != nil {
		return err
	}
	if e.accept != nil {
		if err := e.accept(f, hidden); err != nil {
			return err
		}
	}
	e.remember(merge)
	e.text, e.file, e.view, e.selected, e.hidden = text, f, view, selected, hidden
	e.shown()
	return nil
}

// remember adds the current state to the undo history.
func (e *Editor) remember(merge string) {
	if merge == "" || merge != e.merge || len(e.undo) == 0 {
		e.undo = append(e.undo, e.step())
	}
	e.merge, e.redo = merge, nil
}

// EndMerge makes the next change a step of its own.
func (e *Editor) EndMerge() { e.merge = "" }

// CanUndo reports whether there is something to undo. While a look is being
// changed, undo and redo are for that look.
func (e *Editor) CanUndo() bool { return len(e.target().undo) > 0 }

// CanRedo reports whether there is something to redo.
func (e *Editor) CanRedo() bool { return len(e.target().redo) > 0 }

// Undo takes the last change back.
func (e *Editor) Undo() { t := e.target(); t.travel(&t.undo, &t.redo) }

// Redo makes a change again that was undone.
func (e *Editor) Redo() { t := e.target(); t.travel(&t.redo, &t.undo) }

func (e *Editor) travel(from, to *[]step) {
	if len(*from) == 0 {
		return
	}
	s := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	*to = append(*to, e.step())
	e.selected, e.hidden, e.merge, e.message = s.selected, s.hidden, "", ""
	e.load(s.text)
	e.notify()
}

// edit changes the selected node.
func (e *Editor) edit(merge string, fn func(f *screen.File, n *screen.Node) *screen.Node) error {
	if e.Selected() == nil {
		return errors.New("nothing is selected")
	}
	at := e.selected
	return e.Change(merge, func(f *screen.File) *screen.Node { return fn(f, f.At(at)) })
}

// Set sets a property of the selected widget. An empty value removes it. It is
// for the sizes that [Editor.SetScope] says.
// Setting the same property again is undone together.
func (e *Editor) Set(prop string, v screen.Value) error {
	return e.edit("set "+prop, func(_ *screen.File, n *screen.Node) *screen.Node {
		e.put(n, prop, v)
		return n
	})
}

func set(n *screen.Node, prop string, v screen.Value) {
	if v.Kind == screen.NoValue {
		n.Unset(prop)
	} else {
		n.Set(prop, v)
	}
}

// Delete removes the selected widget, and selects the one that was next to
// it, or else the one around it.
func (e *Editor) Delete() error {
	return e.edit("", func(f *screen.File, n *screen.Node) *screen.Node {
		parent, i := f.Parent(n)
		if !f.Remove(n) {
			return n // the outermost one stays
		}
		if kids := parent.Kids(); len(kids) > 0 {
			return kids[min(i, len(kids)-1)]
		}
		return parent
	})
}

// Duplicate adds a copy after the selected widget, without its ids.
func (e *Editor) Duplicate() error {
	return e.edit("", func(f *screen.File, n *screen.Node) *screen.Node {
		parent, i := f.Parent(n)
		if parent == nil {
			return n
		}
		c := withoutIDs(n.Clone())
		parent.Insert(i+1, c)
		return c
	})
}

func withoutIDs(n *screen.Node) *screen.Node {
	n.Walk(func(x *screen.Node) bool { x.Unset("id"); return true })
	return n
}

// Copy puts the selected widget on the editor's clipboard and returns it as
// text.
func (e *Editor) Copy() string {
	if n := e.Selected(); n != nil {
		e.clipboard = n.String()
	}
	return e.clipboard
}

// Cut copies the selected widget and removes it.
func (e *Editor) Cut() error { e.Copy(); return e.Delete() }

// Paste adds the widget from the clipboard like [Editor.Add].
func (e *Editor) Paste() error {
	if e.clipboard == "" {
		return nil
	}
	return e.Add(e.clipboard)
}

// Add adds a widget, written as in a screen file: inside the selected one if
// that takes several, or else after it. The new one is selected. An effect
// goes into the selected text or button, or after the selected effect.
//
// While a look is being changed, the effect goes into that look.
func (e *Editor) Add(text string) error {
	if e.look != nil {
		return e.look.ed.Add(text)
	}
	x, err := screen.Parse("", text)
	if err != nil {
		return err
	}
	if e.file == nil {
		return e.err
	}
	effect := e.isEffect(x.Root)
	if to, _ := e.place(e.file, effect); effect && to == nil {
		err := errors.New("an effect goes into a text or a button, select one first")
		e.Say(err.Error())
		return err
	}
	return e.Change("", func(f *screen.File) *screen.Node {
		parent, index := e.place(f, effect)
		if parent == nil { // such as a screen that is a single Text
			parent, index = wrap(f, "Column"), 1
		}
		added := withoutIDs(x.Root)
		// The id can stay if no other widget has it.
		if id := idOf(text); id != "" && !hasID(f, id) {
			added.Set("id", screen.NameValue(id))
		}
		parent.Insert(index, added)
		return added
	})
}

func idOf(text string) string {
	f, err := screen.Parse("", text)
	if err != nil {
		return ""
	}
	return f.Root.Get("id").Text
}

func hasID(f *screen.File, id string) bool {
	return !f.Root.Walk(func(n *screen.Node) bool { return n.Get("id").Text != id })
}

// place returns where something new would go, or nil.
func (e *Editor) place(f *screen.File, effect bool) (parent *screen.Node, index int) {
	parent = f.Root
	if e.selected != nil {
		parent = f.At(e.selected)
	}
	index = len(parent.Kids())
	for parent != nil && !e.takes(parent, effect) {
		parent, index = f.Parent(parent)
		index++
	}
	return parent, index
}

// takes reports whether a widget, or an effect, may be added to a node.
func (e *Editor) takes(n *screen.Node, effect bool) bool {
	t := e.typeOf(n.Type)
	if t == nil || effect {
		return t != nil && t.Children == screen.EffectChildren
	}
	return (t.Children == screen.ManyChildren || t.Children == screen.OneChild && len(n.Kids()) == 0)
}

// wrap puts the outermost widget into a new one.
func wrap(f *screen.File, container string) *screen.Node {
	c := &screen.Node{Type: container}
	// Declarations stay outermost.
	var keep []*screen.Item
	for _, it := range f.Root.Items {
		if it.Property {
			c.Items = append(c.Items, it)
		} else {
			keep = append(keep, it)
		}
	}
	f.Root.Items = keep
	c.Insert(0, f.Root)
	f.Root = c
	return c
}

// Wrap puts the selected widget into a new container, such as a "Row".
func (e *Editor) Wrap(container string) error {
	return e.edit("", func(f *screen.File, n *screen.Node) *screen.Node {
		parent, i := f.Parent(n)
		if parent == nil {
			return wrap(f, container)
		}
		c := &screen.Node{Type: container}
		for _, p := range append([]string{"anchor", "x", "y"}, linkNames...) { // the place is the container's now
			set(c, p, n.Get(p))
			n.Unset(p)
		}
		parent.Insert(i, c)
		f.Move(n, c, 0)
		return c
	})
}

// Unwrap replaces the selected container by what is in it.
func (e *Editor) Unwrap() error {
	return e.edit("", func(f *screen.File, n *screen.Node) *screen.Node {
		parent, i := f.Parent(n)
		kids := n.Kids()
		if parent == nil || len(kids) == 0 {
			return n
		}
		for j, kid := range kids {
			f.Move(kid, parent, i+1+j)
		}
		f.Remove(n)
		return kids[0]
	})
}

// Unfold replaces the selected look, or that of the selected text, by the
// effects it consists of, so that each can be changed. They keep the size that
// they have now.
func (e *Editor) Unfold() error {
	n := e.Selected()
	if n == nil {
		return errors.New("nothing is selected")
	}
	if e.view == nil || e.err != nil {
		return e.err
	}
	if look := e.Look(); look != nil {
		n = look
	}
	effects, err := e.unfold(n)
	if err == nil && len(effects) == 0 {
		err = fmt.Errorf("%s has no effects now", n.Type)
	}
	if err != nil {
		e.Say(err.Error())
		return err
	}
	at, _ := e.file.PathOf(n)
	return e.Change("", func(f *screen.File) *screen.Node {
		n := f.At(at)
		parent, i := f.Parent(n)
		if parent == nil { // the file is only this look
			// Its settings are in the effects now.
			n.Items = slices.DeleteFunc(n.Items, func(it *screen.Item) bool { return !it.Property })
			f.Root = &screen.Node{Type: "Effects", Items: n.Items, End: n.End} //nolint:goconst // the name of a type
			parent, i = f.Root, 0
			parent.Insert(0, n)
		}
		for _, it := range parent.Items {
			if it.Child == n {
				it.Child = effects[0] // with the comments of the look
			}
		}
		for j, fx := range effects[1:] {
			parent.Insert(i+1+j, fx)
		}
		return effects[0]
	})
}

// unfold returns the effects of a look on the text that shows it.
func (e *Editor) unfold(look *screen.Node) ([]*screen.Node, error) {
	if e.sample == 0 {
		return e.view.Unfold(look)
	}
	// The file of a look has no text. This one is like that of the screen.
	text := &screen.Node{Type: "Text"} //nolint:goconst // the name of a type
	for _, it := range e.file.Root.Items {
		if it.Property {
			text.Items = append(text.Items, it)
		}
	}
	text.Set("text", screen.StringValue("Text"))
	text.Set("size", screen.NumberValue(float64(e.sample)))
	look = look.Clone()
	text.Insert(0, look)
	v, err := screen.Build(e.name, &screen.File{Root: text}, e.options)
	if err != nil {
		return nil, err
	}
	return v.Unfold(look)
}

// Move moves a widget before the child of to with the given index. Both are
// nodes of [Editor.File].
func (e *Editor) Move(n, to *screen.Node, index int) error {
	if e.file == nil {
		return e.err
	}
	from, ok := e.file.PathOf(n)
	dest, ok2 := e.file.PathOf(to)
	if !ok || !ok2 {
		return errors.New("the widget is not in the file")
	}
	stays := anchors(to.Type) || e.isEffect(n)
	old, _ := e.file.Parent(n)
	return e.Change("", func(f *screen.File) *screen.Node {
		n := f.At(from)
		if !f.Move(n, f.At(dest), index) || old == to {
			return n
		}
		clearLinks(n)
		if !stays {
			n.Unset("anchor") // means nothing there
			n.Unset("x")
			n.Unset("y")
		}
		return n
	})
}

// Shift moves the selected widget among its siblings.
func (e *Editor) Shift(by int) error {
	n := e.Selected()
	if n == nil {
		return errors.New("nothing is selected")
	}
	parent, i := e.file.Parent(n)
	if parent == nil || i+by < 0 || i+by >= len(parent.Kids()) {
		return nil
	}
	if by > 0 {
		by++
	}
	return e.Move(n, parent, i+by)
}

// Item is something that can be added to a screen.
type Item struct {
	Name, Doc string
	Text      string // as in a screen file
	Form      bool   // whether it is a file of the same folder
	Effect    bool   // whether it goes into a text
	Look      bool   // whether it is a ready-made list of effects
	Group     string // of similar looks or widgets
	Tags      string // more words to find it by
}

// Items returns what can be added: the widgets of the library and the forms
// in the folder of the file.
func (e *Editor) Items() []Item {
	var items []Item
	for _, t := range e.options.Library.Types() {
		if e.typeOf(t.Name) == nil {
			continue // a form takes its place
		}
		text := t.Example
		if text == "" {
			text = t.Name + " {}"
		}
		if t.Name == imageType {
			text = e.imageExample()
			if text == "" {
				continue
			}
		}
		it := Item{Name: t.Name, Doc: t.Doc, Text: text, Effect: t.IsEffect(), Look: t.IsLook(), Group: t.Group}
		if k := t.TextLook(); k != nil {
			it.Group, it.Tags = k.Group, strings.Join(k.Tags, " ")
		}
		items = append(items, it)
	}
	for _, name := range e.forms() {
		form := strings.TrimSuffix(path.Base(name), screen.Ext)
		src, err := fs.ReadFile(e.options.Files, name)
		if err != nil || form[0] < 'A' || form[0] > 'Z' || path.Clean(name) == path.Clean(e.name) {
			continue
		}
		f, err := screen.Parse(name, string(src))
		if err != nil {
			continue
		}
		n := &screen.Node{Type: form, OneLine: true}
		for _, it := range f.Root.Items {
			if it.Property && it.Value.Kind == screen.NoValue {
				n.Set(it.Name, screen.NameValue(it.Name))
			}
		}
		it := Item{Name: form, Doc: "The form in " + path.Base(name) + ".", Text: n.String(), Form: true, Effect: e.isEffect(n)}
		if it.Effect {
			it.Group = formGroup
		}
		items = append(items, it)
	}
	return items
}

// forms returns the screen files in the folder of the file.
func (e *Editor) forms() []string {
	if e.options.Files == nil {
		return nil
	}
	files, _ := fs.Glob(e.options.Files, path.Join(path.Dir(e.name), "*"+screen.Ext))
	return files
}

func (e *Editor) imageExample() string {
	if e.options.Files == nil {
		return ""
	}
	dir := path.Dir(e.name)
	for _, in := range []string{"", "images", "img", "icons", "assets"} {
		for _, ext := range []string{"*.png", "*.jpg"} {
			if all, _ := fs.Glob(e.options.Files, path.Join(dir, in, ext)); len(all) > 0 {
				return "Image { source: " + screen.StringValue(path.Join(in, path.Base(all[0]))).String() + " }"
			}
		}
	}
	return ""
}

// Props returns the properties that a node can have, its own first.
func (e *Editor) Props(n *screen.Node) (own, common []screen.Prop) {
	if !e.isEffect(n) {
		common = screen.Common()
	}
	if t := e.typeOf(n.Type); t != nil {
		return t.Props, common
	}
	if f := e.form(n.Type); f != nil {
		own = e.optionsOf(f)
	}
	return own, common
}

// optionsOf returns what a form takes. It does not say what that is, and so it
// is like the first property that uses it.
func (e *Editor) optionsOf(f *screen.File) (all []screen.Prop) {
	for _, it := range f.Root.Items {
		if !it.Property {
			continue
		}
		p := screen.Prop{Kind: screen.KindAny}
		f.Root.Walk(func(n *screen.Node) bool {
			t := e.typeOf(n.Type)
			if t == nil {
				return true
			}
			i := slices.IndexFunc(t.Props, func(p screen.Prop) bool { v := n.Get(p.Name); return v.Kind == screen.Name && v.Text == it.Name })
			if i >= 0 {
				p = t.Props[i]
			}
			return i < 0
		})
		p.Name = it.Name
		if doc := strings.TrimLeft(strings.Join(it.Before, " "), "/ "); doc != "" || p.Kind == screen.KindAny {
			p.Doc = doc
		}
		all = append(all, p)
	}
	return all
}

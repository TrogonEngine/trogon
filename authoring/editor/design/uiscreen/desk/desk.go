// Package desk is the UI Design view of Studio as one widget. It arranges the
// parts of presentation/ui/screen/designer, and adds what people expect of a visual editor:
// dragging from the Add list, landing marks, guides, several selected widgets,
// text edited in place, a menu for the right button and ready-made menus.
//
// Every edit goes through designer.Editor, which keeps the comments of the
// file, checks the result and makes one step of undo.
package desk

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Command is a row of a menu.
type Command struct {
	Label, Icon, Key string
	Off              bool
	Do               func()
}

// Config connects a desk to its program.
type Config struct {
	Look *screen.Look // of the panels
	// Say puts a text of the desk into the language of its program. Names that
	// the user gave are not passed to it.
	Say  func(string) string
	Save func()
	// Menu shows commands at a point of the desk's window.
	Menu func(title string, at geometry.Point, items []Command)
	// Clip holds what was copied, as text of a screen file. Desks that share
	// it can copy from one screen to another.
	Clip *[]string
	// Catalogue is the file that translated texts come from now.
	Catalogue func() string
	// Message reads a text of such a file, and SetMessage changes it, shows
	// the new one and says what was done, see uiscreen.WriteMessage. Without them translated texts
	// cannot be edited.
	Message    func(file, key string) (uiscreen.Message, error)
	SetMessage func(done, file, key string, was, now uiscreen.Message) error
	// Pick shows what a property can be at a point of the desk's window.
	Pick func(p Pick, at geometry.Point)
	// Theme shows the project's own colours and text styles.
	Theme func(at geometry.Point)
	// Part asks for the name of a reusable part and gives it to Desk.MakePart.
	Part func()
	// Over plays the running scene with this screen over it.
	Over func()
}

// Desk is the whole view. Make one with New.
type Desk struct {
	*designer.Designer
	ed  *designer.Editor
	cfg Config
	s   style

	stage     *stage
	palette   *palette
	inspector *inspector
	compare   *compare
	structure *structure
	middle    *primitives.BoxWidget
	left      widget.Widget
	right     widget.Widget

	main  screen.Path   // the editor's own selection, as last seen
	also  []screen.Path // the other selected widgets
	file  *screen.File
	busy  bool // while the desk itself edits
	stale bool // the panels wait for the next frame

	effectForms map[string]bool
	notes       []string               // comments for the next new widget
	steps       int                    // names steps of undo that belong together
	marks       map[string]translation // see mark
}

// New makes the view of an editor.
func New(ed *designer.Editor, cfg Config) *Desk {
	if cfg.Clip == nil {
		cfg.Clip = new([]string)
	}
	look := designer.Style{Look: cfg.Look}
	d := &Desk{Designer: designer.New(ed, look, nil), ed: ed, cfg: cfg, s: style{cfg.Look, cfg.Say}, effectForms: map[string]bool{}}
	d.Canvas().OnSave = cfg.Save
	d.stage = newStage(d)
	d.palette = newPalette(d, look)
	d.inspector = newInspector(d, look)
	d.compare = newCompare(d)
	d.structure = newStructure(d, look)

	surface := d.s.color("surface")
	side := func(width float32, parts ...widget.Widget) widget.Widget {
		return primitives.Sized(primitives.VBox(parts...).Background(surface).CrossAlign(primitives.CrossAxisStretch), primitives.Fixed(width), primitives.Fill())
	}
	bar := func(w widget.Widget) widget.Widget {
		return primitives.Sized(primitives.Box(w).Background(surface).CrossAlign(primitives.CrossAxisStretch), primitives.Fill(), primitives.Hug())
	}
	d.left = side(260, d.s.heading("Add"), primitives.Sized(d.palette, primitives.Fill(), primitives.Fill().Weight(1)),
		primitives.Sized(d.structure, primitives.Fill(), primitives.Fill().Weight(1)))
	d.right = side(300, d.s.heading("Inspector"), primitives.Sized(d.inspector.root, primitives.Fill(), primitives.Fill()))
	d.middle = primitives.HBox().Gap(1)
	d.arrange()

	d.ClearChildren()
	d.AddChild(bar(newToolbar(d, look)))
	d.AddChild(primitives.Expanded(d.middle))
	d.AddChild(bar(newSpoken(d.s, designer.NewStatus(ed, look), "")))
	d.SetSelf(d)

	d.file, d.main, d.stale = ed.File(), d.selectedPath(), true
	ed.OnChange(d.changed)
	return d
}

// arrange puts the canvas or the three previews between the panels. The
// previews need the width, so the Add list steps aside for them.
func (d *Desk) arrange() {
	d.middle.ClearChildren()
	if d.compare.on {
		d.middle.AddChild(primitives.Expanded(d.compare))
	} else {
		d.middle.AddChild(d.left)
		d.middle.AddChild(primitives.Expanded(d.stage))
	}
	d.middle.AddChild(d.right)
}

func (d *Desk) selectedPath() screen.Path {
	n := d.ed.Selected()
	if n == nil {
		return nil
	}
	p, _ := d.ed.File().PathOf(n)
	if p == nil {
		p = screen.Path{}
	}
	return p
}

// changed follows the editor. Somebody else's selection or edit ends that of
// several widgets.
func (d *Desk) changed() {
	d.stale = true
	d.SetNeedsRedraw(true)
	d.stage.SetNeedsRedraw(true)
	d.compare.SetNeedsRedraw(true)
	if d.busy {
		return
	}
	now := d.selectedPath()
	if f := d.ed.File(); f != d.file || (now == nil) != (d.main == nil) || !slices.Equal(now, d.main) {
		if f != d.file {
			d.stage.edit = nil // its widget may be another one now
		}
		d.also = nil
	}
	d.file, d.main = d.ed.File(), now
}

// TickAnimation brings the panels up to date before a frame is laid out, once
// for all changes since the last one.
func (d *Desk) TickAnimation(ctx widget.Context) {
	d.Designer.TickAnimation(ctx)
	d.stage.tick(ctx)
	if d.stale {
		d.stale = false
		d.palette.refresh()
		d.inspector.refresh()
	}
}

// Event gives keys that no control wants to the canvas.
func (d *Desk) Event(ctx widget.Context, e event.Event) bool {
	k, key := e.(*event.KeyEvent)
	if key && k.Key == event.KeyEscape && k.KeyType == event.KeyPress && d.stage.cancel(ctx) {
		return true
	}
	if d.BoxWidget.Event(ctx, e) {
		return true
	}
	return key && k.KeyType != event.KeyRelease && d.stage.key(ctx, k)
}

// Paths are the selected widgets in the order of the file. A widget inside
// another selected one goes along with that.
func (d *Desk) Paths() []screen.Path {
	if d.main == nil {
		return nil
	}
	all := append([]screen.Path{d.main}, d.also...)
	slices.SortFunc(all, comparePaths)
	var out []screen.Path
	for _, p := range all {
		if len(out) == 0 || !within(p, out[len(out)-1]) {
			out = append(out, p)
		}
	}
	return out
}

// Select selects widgets. The first is the one the canvas has handles for.
func (d *Desk) Select(paths ...screen.Path) {
	d.busy = true
	defer func() { d.busy = false }()
	f := d.ed.File()
	if f == nil {
		return
	}
	d.main, d.also = nil, nil
	if len(paths) > 0 {
		d.main = slices.Clone(paths[0])
		for _, p := range paths[1:] {
			d.also = append(d.also, slices.Clone(p))
		}
		d.ed.Select(f.At(d.main))
	} else {
		d.ed.Select(nil)
	}
	d.ed.EndMerge()
	d.changed()
}

// toggle adds a widget to the selection, or takes it out.
func (d *Desk) toggle(p screen.Path) {
	all := d.Paths()
	if i := slices.IndexFunc(all, func(q screen.Path) bool { return slices.Equal(p, q) }); i >= 0 {
		d.Select(slices.Delete(all, i, i+1)...)
		return
	}
	// A container and what is in it cannot both be chosen.
	all = slices.DeleteFunc(all, func(q screen.Path) bool { return within(p, q) || within(q, p) })
	d.Select(append([]screen.Path{p}, all...)...)
}

// change edits the file in one step of undo, together with others that have
// the same merge. fn returns the widgets to select.
func (d *Desk) change(merge string, fn func(f *screen.File) []*screen.Node) error {
	d.busy = true
	defer func() { d.busy = false }()
	var also []screen.Path
	err := d.ed.Change(merge, func(f *screen.File) *screen.Node {
		all := fn(f)
		if len(all) == 0 {
			return nil
		}
		for _, n := range all[1:] {
			if p, ok := f.PathOf(n); ok {
				also = append(also, p)
			}
		}
		return all[0]
	})
	if err == nil {
		d.also = also
	}
	d.file, d.main = d.ed.File(), d.selectedPath()
	d.changed()
	return err
}

// edit changes the selected widgets and keeps them selected.
func (d *Desk) edit(merge string, fn func(f *screen.File, all []*screen.Node) []*screen.Node) error {
	paths := d.Paths()
	if len(paths) == 0 {
		return errors.New("nothing is selected")
	}
	return d.change(merge, func(f *screen.File) []*screen.Node {
		all := make([]*screen.Node, len(paths))
		for i, p := range paths {
			all[i] = f.At(p)
		}
		return fn(f, all)
	})
}

// editAt changes one widget and keeps what is selected.
func (d *Desk) editAt(p screen.Path, merge string, fn func(f *screen.File, n *screen.Node)) error {
	selected := d.selection()
	return d.change(merge, func(f *screen.File) []*screen.Node {
		if n := f.At(p); n != nil {
			fn(f, n)
		}
		return pick(f, selected)
	})
}

// step names a new step of undo.
func (d *Desk) step(what string) string {
	d.steps++
	return fmt.Sprint(what, " ", d.steps)
}

func (d *Desk) nodes() []*screen.Node {
	f := d.ed.File()
	if f == nil {
		return nil
	}
	var all []*screen.Node
	for _, p := range d.Paths() {
		if n := f.At(p); n != nil {
			all = append(all, n)
		}
	}
	return all
}

var (
	_ widget.Lifecycle       = (*Desk)(nil)
	_ widget.AnimationTicker = (*Desk)(nil)
)

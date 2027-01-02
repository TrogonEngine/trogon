package designer

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/core/treeview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// follower is a box that does something when the editor changes, while it
// is in a window.
type follower struct {
	*primitives.BoxWidget
	ed     *Editor
	update func()
	remove func()

	focused func(r geometry.Rect) // a widget in it has got the focus; nil is fine
	focus   widget.Widget
}

func follow(ed *Editor, box *primitives.BoxWidget, update func()) *follower {
	f := &follower{BoxWidget: box, ed: ed, update: update}
	f.SetSelf(f)
	update()
	return f
}

func (f *follower) Mount(ctx widget.Context) {
	f.BoxWidget.Mount(ctx)
	f.update()
	f.remove = f.ed.OnChange(f.update)
}

// TickAnimation looks for a new focus before a frame.
func (f *follower) TickAnimation(widget.Context) {
	if f.focused == nil {
		return
	}
	w, r := focusIn(f.BoxWidget, geometry.Point{})
	if w != f.focus {
		if f.focus = w; w != nil {
			f.focused(r)
		}
	}
}

// focusIn returns the widget that has the focus, and where it is.
func focusIn(w widget.Widget, at geometry.Point) (widget.Widget, geometry.Rect) {
	b, ok := w.(interface{ Bounds() geometry.Rect })
	if !ok {
		return nil, geometry.Rect{}
	}
	r := b.Bounds().Translate(at)
	if x, ok := w.(interface{ IsFocused() bool }); ok && x.IsFocused() {
		return w, r
	}
	for _, c := range w.Children() {
		if found, r := focusIn(c, r.Min); found != nil {
			return found, r
		}
	}
	return nil, geometry.Rect{}
}

func (f *follower) Unmount() {
	if f.remove != nil {
		f.remove()
		f.remove = nil
	}
	f.BoxWidget.Unmount()
}

// NewOutline makes the tree of widgets in the file.
func NewOutline(ed *Editor, s Style) widget.Widget {
	s = s.withDefaults()
	root, selected := state.NewSignal[*treeview.TreeNode](nil), state.NewSignal("")
	o := []treeview.Option{
		treeview.RootSignal(root), treeview.SelectedNodeReadonlySignal(selected), treeview.SelectionModeOpt(treeview.SelectionSingle),
		treeview.PainterOpt(s.Tree), treeview.PaintIcon(iconSize+6, func(canvas widget.Canvas, at geometry.Rect, st treeview.RowPaintState) {
			p, ok := st.Node.Data.(screen.Path)
			if !ok || ed.File() == nil {
				return
			}
			if n := ed.File().At(p); n != nil {
				at.Max.X -= 6
				on := s.color("onSurface")
				ed.icon(n.Type).paint(canvas, at, iconSize, on.WithAlpha(.75), s.accent())
			}
		}), treeview.ItemHeight(rowHeight), treeview.IndentWidth(16), treeview.ShowLines(true), treeview.A11yLabel("Structure"),
		treeview.OnSelect(func(n *treeview.TreeNode) {
			if p, ok := n.Data.(screen.Path); ok && ed.File() != nil {
				ed.Select(ed.File().At(p))
			}
		}),
	}
	tree := treeview.New(o...)
	closed := map[string]bool{}
	var text string
	count := state.NewSignal("")
	body := primitives.Box(primitives.Expanded(tree)).PaddingXY(10, 8).CrossAlign(primitives.CrossAxisStretch)
	panel := primitives.VBox(s.structureBar(tree, root, count), primitives.Expanded(body)).CrossAlign(primitives.CrossAxisStretch)
	return follow(ed, panel, func() {
		if root.Get() != nil && text == ed.Text() {
			if id := pathID(ed.selected); id != selected.Get() {
				selected.Set(id)
				reveal(tree, root.Get(), ed.selected)
			}
			return
		}
		text = ed.Text()
		// What was closed stays so.
		var note func(n *treeview.TreeNode)
		note = func(n *treeview.TreeNode) {
			closed[n.ID] = !n.Expanded
			for _, c := range n.Children {
				note(c)
			}
		}
		if r := root.Get(); r != nil {
			note(r)
		}
		num := 0
		var build func(n *screen.Node, p screen.Path) *treeview.TreeNode
		build = func(n *screen.Node, p screen.Path) *treeview.TreeNode {
			num++
			id := pathID(p)
			t := &treeview.TreeNode{ID: id, Label: structureLabel(n), Expanded: !closed[id], Data: slices.Clone(p)}
			kids := n.Kids()
			for i, kid := range kids {
				child := build(kid, append(p, i))
				if _, known := closed[child.ID]; !known && n.Type == "AutoGrid" && len(kids) > 6 {
					child.Expanded = false
				}
				t.Children = append(t.Children, child)
			}
			return t
		}
		if f := ed.File(); f != nil {
			root.Set(build(f.Root, screen.Path{}))
		} else {
			root.Set(&treeview.TreeNode{Label: "(mistakes in the file)"})
		}
		count.Set(strconv.Itoa(num))
		selected.Set(pathID(ed.selected))
		reveal(tree, root.Get(), ed.selected)
	})
}

func pathID(p screen.Path) string {
	if p == nil {
		return ""
	}
	id := "/"
	for _, i := range p {
		id += strconv.Itoa(i) + "/"
	}
	return id
}

// caption tells widgets of the same type apart.
func caption(n *screen.Node) string {
	if id := n.Get("id").Text; id != "" {
		return n.Type + "  " + id
	}
	for _, p := range []string{"text", "textKey", "source", "name", "value"} {
		if v := n.Get(p); v.Kind != screen.NoValue {
			s := []rune(showValue(screen.KindText, v))
			if len(s) > 20 {
				s = append(s[:19], '…')
			}
			return n.Type + "  " + string(s)
		}
	}
	for _, p := range []string{"motion", "entrance", "figure", "color", "colors"} {
		if v := n.Get(p); v.Kind != screen.NoValue {
			return n.Type + "  " + showValue(screen.KindColors, v)
		}
	}
	return n.Type
}

// NewInspector makes the list of the selected widget's properties. A text, a
// button and a look in them also get the section "Look", in which the user
// picks a look and changes its options. While a saved look is being changed, its
// effects are here instead.
func NewInspector(ed *Editor, s Style) widget.Widget { //nolint:gocognit // a panel with its callbacks
	s = s.withDefaults()
	var rows []row
	of := "-" // what the rows are for
	var overview overviewKey
	scope, updateScope := s.scopeMenu(ed)
	scopePart := whole(scope).Show(false)
	title, body := primitives.VBox(), primitives.VBox().Gap(fieldGap).CrossAlign(primitives.CrossAxisStretch)
	look := newLookPanel(ed, s)
	lookPart := whole(look)
	all := whole(primitives.VBox(title, lookPart, scopePart, body).Gap(4).PaddingXY(panelInset, 12).CrossAlign(primitives.CrossAxisStretch))
	top, change := lines(0), lines(0)
	topPart, changePart := whole(top).Show(false), whole(change).Show(false)
	var session *lookEdit
	var edit *editPanel
	content := s.scrollToFocus(follow(ed, lines(0, all, changePart), func() {
		if ed.look != session { //nolint:nestif // the steps belong together
			if edit != nil {
				edit.look.dropMenu()
			}
			session, edit = ed.look, nil
			top.ClearChildren()
			change.ClearChildren()
			if session != nil {
				edit = newEditPanel(ed, s)
				top.AddChild(edit.head)
				change.AddChild(edit)
			}
			all.Show(edit == nil)
			topPart.Show(edit != nil)
			changePart.Show(edit != nil)
			if edit != nil {
				look.focus(edit.list)
			} else {
				look.focus(look.card)
			}
		}
		lookPart.Show(look.update())
		if edit != nil {
			edit.update()
			return
		}
		n := ed.Selected()
		scopePart.Show(n != nil)
		updateScope()
		now, groups := ed.inspectorGroups(n)
		key := overviewKey{ed.File(), ed.Size()}
		if now != of || n == nil && overview != key {
			overview = key
			of, rows = now, nil
			title.ClearChildren()
			body.ClearChildren()
			if n == nil {
				title.AddChild(s.overview(ed))
				return
			}
			title.AddChild(primitives.HBox(s.picture(ed.icon(n.Type), 20), s.text(n.Type, 15).Bold()).Gap(8).CrossAlign(primitives.CrossAxisCenter))
			for i, group := range groups {
				if len(group) == 0 {
					continue
				}
				body.AddChild(s.section([]string{"Relative placement", "Properties", "Spacing", "Size and place"}[i]))
				for _, p := range group {
					r := s.row(ed, p, ed.defaultOf(n, p.Name), func(v screen.Value) error { return ed.Set(p.Name, v) })
					rows = append(rows, r)
					body.AddChild(r.widget)
				}
			}
		}
		for _, r := range rows {
			r.show(ed.PropertyValue(n, r.prop.Name))
			r.mark(ed.PropertyBlock(n, r.prop.Name) != nil)
		}
	}))
	return primitives.VBox(topPart, primitives.Expanded(content)).CrossAlign(primitives.CrossAxisStretch)
}

// inspectorGroups separates placement and spacing from widget-specific
// properties. The key changes if sibling ids change the available choices.
func (e *Editor) inspectorGroups(n *screen.Node) (string, [][]screen.Prop) {
	if n == nil {
		return "", nil
	}
	own, props := e.Props(n)
	if n == e.Look() {
		own = nil
	}
	key := pathID(e.selected) + n.Type
	links := e.linkProps(n)
	for _, p := range links {
		key += p.Name + strings.Join(p.Choices, "/")
	}
	var spacing, common []screen.Prop
	for _, p := range props {
		switch {
		case linkProp(p.Name), p.Name == "margin" && n.Type == "SafeArea":
			continue
		case p.Kind == screen.KindSides:
			spacing = append(spacing, p)
		case e.applies(n, p.Name):
			key += " " + p.Name
			common = append(common, p)
		}
	}
	return key, [][]screen.Prop{links, own, spacing, common}
}

// applies reports whether a property means something for a node, so that the
// inspector offers only those and what is set anyway.
func (e *Editor) applies(n *screen.Node, prop string) bool {
	if e.PropertyValue(n, prop).Kind != screen.NoValue {
		return true
	}
	parent, _ := e.file.Parent(n)
	placed := parent == nil || anchors(parent.Type)
	switch prop {
	case "anchor":
		return placed
	case "x", "y":
		return placed && (parent != nil || e.PropertyValue(n, "anchor").Kind != screen.NoValue)
	case "weight":
		return e.PropertyValue(n, "width").Text == "fill" || e.PropertyValue(n, "height").Text == "fill"
	}
	return true
}

// row is a property in the inspector.
type row struct {
	prop   screen.Prop
	widget widget.Widget
	show   func(v screen.Value)
	mark   func(some bool) // whether the value is for some sizes only
}

const unset = "default"

// row makes the controls of a property, which set it with change. def is what it
// is without a setting, if that is known.
func (s Style) row(ed *Editor, p screen.Prop, def screen.Value, change func(v screen.Value) error) row {
	r := row{prop: p}
	name := s.text(p.Name, rowFont).MaxLines(1).Ellipsis()
	label := s.named(name)
	r.mark = func(some bool) {
		if some {
			name.Color(s.accent())
		} else {
			name.Color(s.color("onSurface"))
		}
	}
	var choices []string
	names := func(styles []string) []string { slices.Sort(styles); return styles }
	switch {
	case p.Kind == screen.KindChoice:
		choices = p.Choices
	case p.Kind == screen.KindBool && !p.Live:
		choices = []string{"true", "false"} //nolint:goconst // how a file writes it
	case p.Kind == screen.KindTextStyle:
		choices = names(keys(ed.options.Look.Text))
	case p.Kind == screen.KindBoxStyle:
		choices = names(keys(ed.options.Look.Box))
	}
	var control widget.Widget
	if choices != nil {
		control, r.show = s.choice(append([]string{unset}, choices...), change, func(choice string) *glyph { return named(p.Name + "-" + choice) })
	} else {
		hint := placeholder(p)
		if p.Kind == screen.KindSides {
			hint = "Left, top, right, bottom"
		}
		if def.Kind != screen.NoValue {
			hint = showValue(p.Kind, def)
		}
		control, r.show = s.field(ed, p, hint, change)
	}
	parts := []widget.Widget{label, primitives.Expanded(control)}
	if p.Kind == screen.KindColor || p.Kind == screen.KindColors {
		swatch, colors := s.swatch(ed)
		show := r.show
		r.show = func(v screen.Value) { show(v); colors(v) }
		parts = slices.Insert(parts, 1, swatch)
	}
	r.widget = primitives.HBox(parts...).Gap(8).CrossAlign(primitives.CrossAxisCenter)
	return r
}

func keys[V any](m map[string]V) []string {
	all := make([]string, 0, len(m))
	for k := range m {
		all = append(all, k)
	}
	return all
}

func (s Style) label(text string) widget.Widget {
	return s.named(s.text(text, rowFont).MaxLines(1).Ellipsis())
}

func (s Style) named(text *primitives.TextWidget) widget.Widget {
	return primitives.Sized(text, primitives.Fixed(labelWidth), primitives.Hug())
}

// labelWidth is the width of the names before the controls.
const labelWidth = 78

// swatch shows the colors of a value, or an empty frame without one.
func (s Style) swatch(ed *Editor) (widget.Widget, func(v screen.Value)) {
	w := &colors{frame: s.color("onSurface")}
	w.SetVisible(true)
	return primitives.Sized(w, primitives.Fixed(16), primitives.Fixed(16)), func(v screen.Value) {
		all := v.List
		if v.Kind != screen.List {
			all = []screen.Value{v}
		}
		w.all = w.all[:0]
		for _, e := range all {
			if c, ok := ed.options.Look.Color(e); ok {
				w.all = append(w.all, c)
			}
		}
		w.SetNeedsRedraw(true)
	}
}

// colors draws a few colors side by side.
type colors struct {
	widget.WidgetBase
	all   []widget.Color
	frame widget.Color
}

func (*colors) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(16, 16))
}

func (w *colors) Draw(_ widget.Context, canvas widget.Canvas) {
	b := w.Bounds()
	if len(w.all) == 0 { // a line across says none
		canvas.DrawLine(geometry.Pt(b.Min.X+3, b.Max.Y-3), geometry.Pt(b.Max.X-3, b.Min.Y+3), w.frame.WithAlpha(.3), 1)
	}
	n := float32(len(w.all))
	for i, c := range w.all {
		if n == 1 {
			canvas.DrawRoundRect(b, c, 4)
			break
		}
		canvas.DrawRect(geometry.NewRect(b.Min.X+b.Width()*float32(i)/n, b.Min.Y, b.Width()/n, b.Height()), c)
	}
	canvas.StrokeRoundRect(b.Expand(-.5), w.frame.WithAlpha(.25), 3.5, 1)
}

func (*colors) Event(widget.Context, event.Event) bool { return false }
func (*colors) Children() []widget.Widget              { return nil }

// choice makes a menu of words. One that is [unset] takes the property away.
// icon returns that of a word, or nil.
func (s Style) choice(items []string, change func(v screen.Value) error, icon func(choice string) *glyph) (widget.Widget, func(screen.Value)) {
	index := state.NewSignal(0)
	control := s.menu(primitives.Fill(), index, items, icon, func(_ int, word string) {
		v := screen.NameValue(word)
		if word == unset {
			v = screen.Value{}
		}
		_ = change(v) // Message has the error
	})
	return control, func(v screen.Value) {
		index.Set(max(0, slices.Index(items, v.Text)))
	}
}

// field makes a text field for a value. It applies as the user types, as
// far as what stands there is valid.
func (s Style) field(ed *Editor, p screen.Prop, hint string, change func(v screen.Value) error) (widget.Widget, func(screen.Value)) {
	value := state.NewSignal("")
	field := textfield.New(
		textfield.PainterOpt(fieldPainter{style: s}), textfield.ValueSignal(value), textfield.Placeholder(hint), textfield.A11yLabel(p.Name+". "+p.Doc),
		textfield.OnChange(func(text string) {
			v, err := readValue(p.Kind, text)
			if err != nil {
				ed.Say(err.Error())
				return
			}
			_ = change(v) // Message has the error
		}),
	)
	var shown string
	return primitives.Sized(field, primitives.Fill(), primitives.Fixed(rowHeight)), func(v screen.Value) {
		// While the user types "0.", the value is 0, and the point stays. So
		// does "#ff", which is no color yet, and leaves the file as it is.
		was := shown
		shown = v.String()
		if now, err := readValue(p.Kind, value.Get()); field.IsFocused() && (err != nil || now.String() == shown || was == shown) {
			return
		}
		if text := showValue(p.Kind, v); text != value.Get() {
			value.Set(text)
		}
	}
}

func placeholder(p screen.Prop) string {
	switch p.Kind {
	case screen.KindSize:
		return "fill, hug or 120"
	case screen.KindColor:
		return "primary, #f80"
	case screen.KindSides:
		return "8 or 8, 16"
	case screen.KindNumbers:
		return "0, 0.5, 1"
	case screen.KindColors:
		return "#fff, #f80"
	case screen.KindTexts:
		return "One, Two"
	case screen.KindAction:
		return "app.save"
	case screen.KindText:
		if p.Live {
			return "text or {value}"
		}
		return ""
	case screen.KindNumber, screen.KindBool, screen.KindAny:
		if p.Live {
			return "value"
		}
	}
	return ""
}

// NewStatus makes the line that says what is wrong: why the last change was
// refused, the mistakes in the file, or what does not fit.
func NewStatus(ed *Editor, s Style) widget.Widget {
	s = s.withDefaults()
	line := state.NewSignal("")
	text := s.text("", 12).MaxLines(2).Ellipsis().ContentSignal(line)
	return follow(ed, primitives.Box(text).PaddingXY(panelInset, 8), func() {
		said, fine := "", false
		switch problems := ed.Problems(); {
		case ed.Message() != "":
			said, fine = ed.Message(), ed.Message() == ed.told
		case ed.Err() != nil:
			said = ed.Err().Error()
		case len(problems) > 0:
			said = caption(problems[0].Node) + " " + problems[0].Text
			if len(problems) > 1 {
				said += fmt.Sprintf(", and %d more", len(problems)-1)
			}
		default:
			said, fine = "Everything fits", true
		}
		line.Set(strings.ReplaceAll(said, "\n", "   "))
		if fine {
			text.Color(s.color("onSurface"))
		} else {
			text.Color(warn)
		}
	})
}

// Sizes are the windows that the toolbar offers.
var Sizes = []struct {
	Name string
	Size geometry.Size
}{
	{"1280 × 720", geometry.Sz(1280, 720)}, {"1920 × 1080", geometry.Sz(1920, 1080)}, {"2560 × 1080 wide", geometry.Sz(2560, 1080)},
	{"3840 × 2160 4K", geometry.Sz(3840, 2160)}, {"1280 × 800 handheld", geometry.Sz(1280, 800)}, {"1024 × 768", geometry.Sz(1024, 768)}, {"800 × 600", geometry.Sz(800, 600)},
	{"1080 × 2340 phone", geometry.Sz(1080, 2340)}, {"480 × 640 panel", geometry.Sz(480, 640)}, {"390 × 844 phone", geometry.Sz(390, 844)}, {"844 × 390 phone", geometry.Sz(844, 390)},
}

// NewToolbar makes the row of commands. save is nil if the program has its
// own buttons for Save, Undo and Redo.
func NewToolbar(ed *Editor, canvas *Canvas, s Style, save func()) widget.Widget {
	s = s.withDefaults()
	var all []*primitives.BoxWidget
	group := func(w ...widget.Widget) {
		all = append(all, primitives.HBox(w...).Gap(6).CrossAlign(primitives.CrossAxisCenter))
	}
	tool := func(icon, name string, do func(), can func() bool) widget.Widget {
		_, w := s.tool(icon, name, do, can)
		return w
	}
	run := func(do func() error) func() { return func() { _ = do() } } // Message has the error
	// where returns the container of the selected widget, and its place there.
	where := func() (n, parent *screen.Node, i int) {
		if n = ed.Selected(); ed.look != nil {
			return nil, nil, 0 // the screen waits
		} else if n != nil {
			parent, i = ed.File().Parent(n)
		}
		return n, parent, i
	}
	some := func() bool { n, _, _ := where(); return n != nil }
	inside := func() bool { _, parent, _ := where(); return parent != nil }
	if save != nil {
		group(s.button("Save", button.Tonal, save))
		group(tool("ui-undo", "Undo", ed.Undo, ed.CanUndo), tool("ui-redo", "Redo", ed.Redo, ed.CanRedo))
	}
	group(tool("ui-up", "Move up", run(func() error { return ed.Shift(-1) }), func() bool { _, parent, i := where(); return parent != nil && i > 0 }), tool("ui-down", "Move down", run(func() error { return ed.Shift(1) }),
		func() bool { _, parent, i := where(); return parent != nil && i+1 < len(parent.Kids()) }))
	group(tool("ui-row", "Put in a row", run(func() error { return ed.Wrap("Row") }), some),
		tool("ui-column", "Put in a column", run(func() error { return ed.Wrap("Column") }), some),
		tool("ui-unwrap", "Unwrap what is in it", run(ed.Unwrap), func() bool { n, parent, _ := where(); return parent != nil && len(n.Kids()) > 0 }))
	group(tool("ui-duplicate", "Duplicate", run(ed.Duplicate), inside), tool("ui-delete", "Delete", run(ed.Delete), inside))

	size, dpi, zoom := state.NewSignal(0), state.NewSignal(0), state.NewSignal(0)
	ratios := []float32{0, 1, 1.25, 1.5, 1.75, 2, 2.5, 3}
	densities := []string{"Auto DPI", "100% DPI", "125% DPI", "150% DPI", "175% DPI", "200% DPI", "250% DPI", "300% DPI"}
	names := make([]string, len(Sizes))
	for i, x := range Sizes {
		names[i] = x.Name
	}
	scales := []float32{0, .5, 1, 2}
	group(s.menu(primitives.Fixed(160), size, names, nil, func(i int, _ string) {
		ed.SetDevice(Device{Pixels: Sizes[i].Size, Scale: ed.Device().Scale})
	}),
		s.menu(primitives.Fixed(112), dpi, densities, nil, func(i int, _ string) {
			ed.SetDevice(Device{Pixels: ed.Device().Pixels, Scale: ratios[i]})
		}),
		s.menu(primitives.Fixed(80), zoom, []string{"Fit", "50%", "100%", "200%"}, nil, func(i int, _ string) { canvas.SetZoom(scales[i]) }))

	parts := make([]widget.Widget, len(all))
	for i := range all {
		parts[i] = all[i]
	}
	bar := primitives.HBox(parts...).Gap(16).PaddingXY(panelInset, 8).CrossAlign(primitives.CrossAxisCenter).Wrap(true)
	return follow(ed, bar, func() {
		bar.SetNeedsRedraw(true) // for what can be done now
		dpi.Set(slices.Index(ratios, ed.Device().Scale))
		size.Set(slices.IndexFunc(Sizes, func(x struct {
			Name string
			Size geometry.Size
		}) bool {
			return x.Size == ed.Device().Pixels
		}))
	})
}

// New puts the whole editor together. save may be nil, see [NewToolbar].
// Programs with panels of their own can place the parts themselves.
func New(ed *Editor, s Style, save func()) *Designer {
	s = s.withDefaults()
	canvas := NewCanvas(ed)
	if ink := s.color("onPrimary"); !ink.IsTransparent() {
		canvas.highlight, canvas.labelInk = s.accent(), ink
	}
	canvas.OnSave = save
	surface := s.color("surface")
	side := func(width float32, parts ...widget.Widget) widget.Widget {
		return primitives.Sized(primitives.VBox(parts...).Background(surface).CrossAlign(primitives.CrossAxisStretch), primitives.Fixed(width), primitives.Fill())
	}
	bar := func(w widget.Widget) widget.Widget {
		return primitives.Sized(primitives.Box(w).Background(surface).CrossAlign(primitives.CrossAxisStretch), primitives.Fill(), primitives.Hug())
	}
	d := &Designer{ed: ed, canvas: canvas, BoxWidget: primitives.VBox(
		bar(NewToolbar(ed, canvas, s, save)),
		primitives.Expanded(primitives.HBox(
			side(260,
				s.heading("Add"), primitives.Sized(NewPalette(ed, s), primitives.Fill(), primitives.Fill().Weight(2)),
				primitives.Sized(NewOutline(ed, s), primitives.Fill(), primitives.Fill().Weight(3))),
			primitives.Expanded(canvas),
			side(300, s.heading("Inspector"), primitives.Sized(NewInspector(ed, s), primitives.Fill(), primitives.Fill())),
		).Gap(1)),
		bar(NewStatus(ed, s)),
	).Gap(1).Background(s.color("surfaceVariant"))}
	d.SetSelf(d)
	return d
}

package desk

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// inspector shows the properties of the selected widgets. The stock inspector
// still has the title, the looks and the choice of sizes, which have no parts
// of their own to place; its rows give way to these.
type inspector struct {
	d    *Desk
	root widget.Widget

	all    box // of the stock inspector: title, look, sizes and rows
	parts  []widget.Widget
	change box // has something in it while a look is being changed
	many   bool

	rows   *primitives.BoxWidget
	key    string
	fields []row
	more   bool // whether everything shows, also for the next widget
}

// row is one property.
type row struct {
	prop screen.Prop
	show func(v screen.Value, mixed, some bool)
}

func newInspector(d *Desk, look designer.Style) *inspector {
	i := &inspector{d: d, root: designer.NewInspector(d.ed, look)}
	i.rows = primitives.VBox().Gap(6).CrossAlign(primitives.CrossAxisStretch)
	// panel > scroll area > list > the normal part, and that for a look
	list := inside(i.root, 1, 0, 0)
	all, ok := inside(list, 0, 0).(box)
	change, ok2 := inside(list, 1, 0).(box)
	if !ok || !ok2 || len(all.Children()) != 4 {
		return i // another designer than this was written for: its own rows work
	}
	i.all, i.change, i.parts = all, change, slices.Clone(all.Children())
	i.place(false)
	return i
}

// inside follows the children of a widget, or returns nil.
func inside(w widget.Widget, path ...int) widget.Widget {
	for _, i := range path {
		if w == nil || i >= len(w.Children()) {
			return nil
		}
		w = w.Children()[i]
	}
	return w
}

// place puts the rows below what the stock inspector has above its own. Its
// look and sizes are for one widget only.
func (i *inspector) place(many bool) {
	i.many = many
	i.all.ClearChildren()
	if !many { // several have a title of their own
		i.all.AddChild(i.parts[0])
		i.all.AddChild(i.parts[1])
	}
	i.all.AddChild(i.parts[2])
	i.all.AddChild(i.rows)
}

// inLook reports whether a saved look is being changed, during which the
// screen itself waits.
func (d *Desk) inLook() bool {
	i := d.inspector
	return i != nil && i.change != nil && len(i.change.Children()) > 0
}

type group struct {
	name  string
	props []screen.Prop
}

// Localize the overview's section labels before wrapping the text. The
// file name and buttons for user-named widgets are deliberately untouched.
func (i *inspector) translateOverview() {
	overview := inside(i.parts[0], 0)
	if overview == nil || i.d.s.say == nil {
		return
	}
	for _, row := range overview.Children() {
		text, ok := inside(row, 0).(*primitives.TextWidget)
		if !ok {
			continue
		}
		switch name := text.Content(); name {
		case "Root", "Named widgets", "Select a widget on the canvas or in Structure to edit its properties.":
			if local := i.d.s.t(name); local != name {
				text.ContentSignal(state.NewSignal(local))
			}
		}
	}
}

func (i *inspector) refresh() {
	if i.all == nil {
		return
	}
	nodes := i.d.nodes()
	if many := len(nodes) > 1; many != i.many {
		i.place(many)
	}
	if len(nodes) == 0 {
		i.translateOverview()
	}
	if len(nodes) == 0 || i.d.inLook() {
		if i.key != "" {
			i.key, i.fields = "", nil
			i.rows.ClearChildren()
		}
		return
	}
	groups, hidden := i.groups(nodes)
	key := fmt.Sprint(i.d.selection(), nodes[0].Type, i.more, hidden, i.d.translated(nodes[0]))
	for _, g := range groups {
		for _, p := range g.props {
			key += " " + p.Name + strings.Join(p.Choices, "/")
		}
	}
	if key != i.key {
		i.key = key
		i.build(nodes, groups, hidden)
	}
	for _, r := range i.fields {
		v := i.d.ed.PropertyValue(nodes[0], r.prop.Name)
		mixed, some := false, false
		for _, n := range nodes {
			mixed = mixed || i.d.ed.PropertyValue(n, r.prop.Name).String() != v.String()
			some = some || i.d.ed.PropertyBlock(n, r.prop.Name) != nil
		}
		r.show(v, mixed, some)
	}
}

// groups returns the properties that all nodes have, and how many of them
// wait behind Show more.
func (i *inspector) groups(nodes []*screen.Node) (shown []group, hidden int) {
	d := i.d
	n := nodes[0]
	own, common := d.ed.Props(n)
	if n == d.ed.Look() {
		own = nil // the look above has them
	}
	links := d.links(n)
	for _, m := range nodes[1:] {
		a, b := d.ed.Props(m)
		has := func(all []screen.Prop) func(screen.Prop) bool {
			return func(p screen.Prop) bool {
				return p.Name == "id" || !slices.ContainsFunc(all, func(q screen.Prop) bool {
					return p.Name == q.Name && p.Kind == q.Kind && slices.Equal(p.Choices, q.Choices)
				})
			}
		}
		own, common = slices.DeleteFunc(slices.Clone(own), has(a)), slices.DeleteFunc(slices.Clone(common), has(b))
		links = nil
	}
	var place, spacing []screen.Prop
	for _, p := range common {
		switch {
		case slices.Contains(linkNames, p.Name), p.Name == "margin" && n.Type == "SafeArea":
		case p.Kind == screen.KindSides:
			spacing = append(spacing, p)
		case d.applies(n, p.Name):
			place = append(place, p)
		}
	}
	for _, g := range []group{{"Position beside others", links}, {"Properties", own}, {"Spacing", spacing}, {"Size and place", place}} {
		all := g.props
		if !i.more {
			g.props = slices.DeleteFunc(slices.Clone(all), func(p screen.Prop) bool {
				return !d.isUsual(n, p.Name) && !slices.ContainsFunc(nodes, func(n *screen.Node) bool { return d.ed.PropertyValue(n, p.Name).Kind != screen.NoValue })
			})
		} else {
			for _, p := range all {
				if !d.isUsual(n, p.Name) {
					hidden++
				}
			}
		}
		if !i.more {
			hidden += len(all) - len(g.props)
		}
		if len(g.props) > 0 {
			shown = append(shown, g)
		}
	}
	return shown, hidden
}

func (d *Desk) isUsual(n *screen.Node, prop string) bool {
	switch prop {
	case "id", "width", "height", "anchor", "x", "y", "xTarget", "yTarget":
		return true
	case "padding":
		t := d.typeOf(n)
		return t != nil && t.Children == screen.ManyChildren
	}
	if all, ok := usual[n.Type]; ok {
		return slices.Contains(all, prop)
	}
	if d.typeOf(n) == nil {
		return !slices.ContainsFunc(screen.Common(), func(p screen.Prop) bool { return p.Name == prop }) // what a form asks for
	}
	own, _ := d.ed.Props(n)
	return slices.IndexFunc(own, func(p screen.Prop) bool { return p.Name == prop }) >= 0 && slices.IndexFunc(own, func(p screen.Prop) bool { return p.Name == prop }) < 5
}

// applies reports whether a property means something where a widget stands.
func (d *Desk) applies(n *screen.Node, prop string) bool {
	if d.ed.PropertyValue(n, prop).Kind != screen.NoValue {
		return true
	}
	parent, _ := d.ed.File().Parent(n)
	placed := parent == nil || freeIn(parent.Type) || parent.Type == "Hud"
	switch prop {
	case "anchor":
		return placed
	case "x", "y":
		return placed && (parent != nil || d.ed.PropertyValue(n, "anchor").Kind != screen.NoValue)
	case "weight":
		return d.ed.PropertyValue(n, "width").Text == "fill" || d.ed.PropertyValue(n, "height").Text == "fill"
	}
	return true
}

// links returns the properties that place a widget beside a named sibling.
func (d *Desk) links(n *screen.Node) []screen.Prop {
	parent, _ := d.ed.File().Parent(n)
	if parent == nil || parent.Type != "Relative" {
		return nil
	}
	siblings := []string{}
	for _, kid := range parent.Kids() {
		if id := d.ed.PropertyValue(kid, "id").Text; kid != n && id != "" {
			siblings = append(siblings, id)
		}
	}
	var all []screen.Prop
	for _, p := range screen.Common() {
		if !slices.Contains(linkNames, p.Name) {
			continue
		}
		if p.Kind == screen.KindID {
			p.Kind, p.Choices = screen.KindChoice, siblings
		}
		all = append(all, p)
	}
	return all
}

func (i *inspector) build(nodes []*screen.Node, groups []group, hidden int) {
	d, s := i.d, i.d.s
	i.fields = nil
	i.rows.ClearChildren()
	if len(nodes) > 1 {
		i.rows.AddChild(s.text(count(len(nodes)), 15).Bold())
		i.rows.AddChild(s.text("A change here goes to all of them.", rowFont).Color(s.color("onSurface").WithAlpha(.75)))
	}
	if d.cfg.Menu != nil {
		i.rows.AddChild(d.protectButton())
	}
	for _, g := range groups {
		i.rows.AddChild(s.section(g.name))
		for _, p := range g.props {
			var def screen.Value
			if t := d.typeOf(nodes[0]); t != nil {
				def = t.DefaultOf(p.Name)
			}
			w, show := s.row(d, p, def)
			i.fields = append(i.fields, row{p, show})
			i.rows.AddChild(w)
			if label := d.translated(nodes[0]); p.Name == "textKey" && label != "" && len(nodes) == 1 {
				i.rows.AddChild(d.translateButton(label))
			}
		}
	}
	if len(nodes) == 1 && nodes[0].Type == "Button" {
		i.rows.AddChild(s.section("How it looks"))
		i.rows.AddChild(newLooks(d))
	}
	if hidden == 0 {
		return
	}
	label := fmt.Sprintf("Show %d more", hidden)
	if i.more {
		label = "Show less"
	}
	i.rows.AddChild(primitives.Box(button.New(button.Text(label), button.PainterOpt(buttonPainter{s: s}), button.OnClick(func() {
		i.more = !i.more
		d.stale = true
		d.SetNeedsRedraw(true)
	}))).PaddingTop(8).CrossAlign(primitives.CrossAxisStretch))
}

func count(n int) string { return fmt.Sprintf("%d widgets selected", n) }

const nameWidth = 98

// row makes the name and the control of a property.
func (s style) row(d *Desk, p screen.Prop, def screen.Value) (widget.Widget, func(v screen.Value, mixed, some bool)) {
	name := s.text(nameOf(p.Name), rowFont).MaxLines(1).Ellipsis()
	about := strings.TrimSpace(s.t(p.Doc) + " " + s.t("In the file: "+p.Name+"."))
	label := primitives.Sized(s.tip(name, about, popover.Bottom), primitives.Fixed(nameWidth), primitives.Hug())
	var words []string
	look := d.ed.Options().Look
	switch {
	case p.Kind == screen.KindChoice:
		words = p.Choices
	case p.Kind == screen.KindBool && !p.Live:
		words = []string{"true", "false"}
	case p.Kind == screen.KindTextStyle:
		words = slices.Sorted(maps.Keys(look.Text))
	case p.Kind == screen.KindBoxStyle:
		words = slices.Sorted(maps.Keys(look.Box))
	}
	var control widget.Widget
	var showValue func(screen.Value, bool)
	if words != nil {
		control, showValue = s.choice(d, p, words)
	} else {
		control, showValue = s.field(d, p, def)
	}
	parts := []widget.Widget{label, primitives.Expanded(control)}
	if kind := pickKind(p); kind != 0 && d.cfg.Pick != nil {
		parts = append(parts, s.pickButton(d, p, kind))
	}
	var paint func(screen.Value)
	if p.Kind == screen.KindColor || p.Kind == screen.KindColors {
		w := &swatch{frame: s.color("onSurface")}
		w.SetVisible(true)
		parts = slices.Insert(parts, 1, widget.Widget(primitives.Sized(w, primitives.Fixed(16), primitives.Fixed(16))))
		paint = func(v screen.Value) { w.set(look, v) }
	}
	return primitives.HBox(parts...).Gap(8).CrossAlign(primitives.CrossAxisCenter), func(v screen.Value, mixed, some bool) {
		if some { // the value is for some sizes only
			name.Color(s.accent())
		} else {
			name.Color(s.color("onSurface"))
		}
		showValue(v, mixed)
		if paint != nil {
			if mixed {
				v = screen.Value{}
			}
			paint(v)
		}
	}
}

func (s style) choice(d *Desk, p screen.Prop, words []string) (widget.Widget, func(screen.Value, bool)) {
	items := []dropdown.ItemDef{{Value: unset, Label: s.t(unset)}}
	for _, w := range words {
		label := s.t(choiceOf(p.Name, w))
		if p.Name == "xTarget" || p.Name == "yTarget" {
			label = w // a name that the user gave
		}
		items = append(items, dropdown.ItemDef{Value: w, Label: label})
	}
	index := state.NewSignal(0)
	menu := dropdown.New(dropdown.ItemDefs(items), dropdown.SelectedSignal(index), dropdown.Placeholder(mixed), dropdown.MaxVisibleItems(12),
		dropdown.A11yHint(nameOf(p.Name)), dropdown.PainterOpt(choicePainter{s}), dropdown.OnChange(func(i int, _ string) {
			v := screen.Value{}
			if i > 0 {
				v = screen.NameValue(words[i-1])
			}
			_ = d.Set(p.Name, v) // Message has the error
		}))
	return primitives.Sized(menu, primitives.Fill(), primitives.Fixed(rowHeight)), func(v screen.Value, mixed bool) {
		at := slices.Index(words, v.Text) + 1
		if v.Kind == screen.NoValue {
			at = 0
		}
		if mixed {
			at = -1
		}
		index.Set(at)
	}
}

func (s style) field(d *Desk, p screen.Prop, def screen.Value) (widget.Widget, func(screen.Value, bool)) {
	value, paint := state.NewSignal(""), &fieldPainter{s: s}
	empty := hint(p)
	if def.Kind != screen.NoValue {
		empty = show(p.Kind, def)
	}
	field := textfield.New(textfield.PainterOpt(paint), textfield.ValueSignal(value), textfield.Placeholder(empty), textfield.A11yLabel(nameOf(p.Name)+". "+p.Doc),
		textfield.OnChange(func(text string) {
			v, err := read(p.Kind, text)
			if err != nil {
				d.ed.Say(err.Error())
				return
			}
			_ = d.Set(p.Name, v) // Message has the error
		}))
	var shown string
	return primitives.Sized(field, primitives.Fill(), primitives.Fixed(rowHeight)), func(v screen.Value, mixed bool) {
		paint.mixed = mixed
		if mixed {
			v = screen.Value{}
		}
		// While the user types "0.", the value is 0, and the point stays. So
		// does "#ff", which is no color yet, and leaves the file as it is.
		was := shown
		shown = v.String()
		if now, err := read(p.Kind, value.Get()); field.IsFocused() && (err != nil || now.String() == shown || was == shown) {
			return
		}
		if text := show(p.Kind, v); text != value.Get() {
			value.Set(text)
		}
	}
}

// swatch shows the colors of a value, or a line across without one.
type swatch struct {
	widget.WidgetBase
	all   []widget.Color
	frame widget.Color
}

func (w *swatch) set(look *screen.Look, v screen.Value) {
	list := v.List
	if v.Kind != screen.List {
		list = []screen.Value{v}
	}
	w.all = w.all[:0]
	for _, e := range list {
		if c, ok := look.Color(e); ok {
			w.all = append(w.all, c)
		}
	}
	w.SetNeedsRedraw(true)
}

func (*swatch) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(16, 16))
}

func (w *swatch) Draw(_ widget.Context, canvas widget.Canvas) {
	b := w.Bounds()
	if len(w.all) == 0 {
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

func (*swatch) Event(widget.Context, event.Event) bool { return false }
func (*swatch) Children() []widget.Widget              { return nil }

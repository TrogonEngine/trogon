package designer

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// editPanel takes the place of the inspector while a look is being changed: its
// effects, the properties of the selected one, and the options of the look.
type editPanel struct {
	*primitives.BoxWidget

	head widget.Widget // with Done and Cancel, which stay in view
	ed   *Editor       // of the screen
	sub  *Editor       // of the look
	s    Style

	used   state.Signal[string] // where the look is used
	usedOf string

	list     *effectList
	look     *lookPanel // for an effect that is a look itself
	lookPart *primitives.SizedWidget
	props    *primitives.BoxWidget
	rows     []row
	propsOf  string

	options   *primitives.BoxWidget
	optionRow []row
	optionsOf string
}

func newEditPanel(ed *Editor, s Style) *editPanel {
	l := ed.look
	p := &editPanel{ed: ed, sub: l.ed, s: s, used: state.NewSignal(""), list: newEffectList(l.ed, s),
		props: lines(2), options: lines(2)}
	quiet := s.color("onSurface").WithAlpha(.65)

	p.head = primitives.VBox(
		primitives.HBox(s.picture(named("ui-edit"), 16), primitives.Expanded(s.text(l.name, 15).Bold().MaxLines(1).Ellipsis()),
			s.button("Cancel", button.TextOnly, func() { _ = ed.CancelLook() }), // Message has the error
			s.button("Done", button.Filled, func() { _ = ed.DoneLook() })).Gap(6).CrossAlign(primitives.CrossAxisCenter),
		s.text("", 11).Color(quiet).MaxLines(3).ContentSignal(p.used),
	).Gap(fieldGap).PaddingXY(panelInset, 12).CrossAlign(primitives.CrossAxisStretch)

	some := func() bool { return p.list.selected() >= 0 }
	tool := func(icon, name string, do func() error, can func() bool) widget.Widget {
		_, w := s.tool(icon, name, func() { _ = do() }, can) // Message has the error
		return w
	}
	tools := primitives.HBox(primitives.Expanded(s.text("Effects", rowFont).Bold().Color(s.color("onSurface").WithAlpha(.7))),
		tool("ui-up", "Further back", func() error { return p.sub.Shift(-1) }, func() bool { return p.list.selected() > 0 }),
		tool("ui-down", "Further forward", func() error { return p.sub.Shift(1) }, func() bool { i := p.list.selected(); return i >= 0 && i+1 < len(p.list.effects()) }),
		tool("ui-duplicate", "Duplicate", p.sub.Duplicate, some), tool("ui-delete", "Remove", p.sub.Delete, some)).CrossAlign(primitives.CrossAxisCenter)

	p.look = newLookPanel(p.sub, s)
	p.lookPart = whole(p.look).Show(false)
	p.BoxWidget = lines(8, tools, p.list, p.adder(), p.lookPart, p.props, p.options).PaddingXY(panelInset, 12)
	p.SetSelf(p)
	return p
}

// adder makes the menu of what the look can have more.
func (p *editPanel) adder() widget.Widget {
	s := p.s
	all := slices.DeleteFunc(p.sub.Items(), func(it Item) bool { return !it.Effect || it.Name == "Effects" }) //nolint:goconst // the name of a type
	group := func(it Item) string {
		switch {
		case it.Look:
			return "Looks" //nolint:goconst // a label
		case it.Form:
			return formGroup
		}
		return effectGroup
	}
	order := []string{effectGroup, formGroup, "Looks"}
	slices.SortStableFunc(all, func(a, b Item) int { return slices.Index(order, group(a)) - slices.Index(order, group(b)) })
	defs := make([]dropdown.ItemDef, len(all))
	for i, it := range all {
		defs[i] = dropdown.ItemDef{Value: it.Name, Group: group(it), Keywords: []string{it.Doc, it.Tags, it.Group}}
	}
	index := state.NewSignal(-1)
	return primitives.Sized(dropdown.New(dropdown.ItemDefs(defs), dropdown.Searchable(true), dropdown.SearchPlaceholder("Search effects"), dropdown.NoMatches("Nothing is called so."),
		dropdown.Placeholder("Add an effect"), dropdown.SelectedSignal(index), dropdown.MaxVisibleItems(11), dropdown.PainterOpt(addPainter{menuPainter{style: s}}),
		dropdown.PaintItem(rowHeight, func(_ widget.Context, canvas widget.Canvas, st *dropdown.ItemPaintState) {
			s.iconText(canvas, st.Bounds.Inset(geometry.Insets{Left: 6}), p.sub.icon(st.Item.Value), st.Item.Value, st.Style.Colors.TextColor)
		}),
		dropdown.OnChange(func(i int, _ string) {
			index.Set(-1)
			if p.sub.Add(all[i].Text) == nil { // Message has the error
				p.focus(p.list)
			}
		})), primitives.Fill(), primitives.Fixed(rowHeight+2))
}

// addPainter draws the closed menu as a button that adds something.
type addPainter struct{ menuPainter }

func (p addPainter) PaintTrigger(canvas widget.Canvas, st *dropdown.TriggerPaintState) {
	b, accent := st.Bounds, p.style.accent()
	back := accent.WithAlpha(.14)
	if st.Hovered || st.Open {
		back = accent.WithAlpha(.24)
	}
	canvas.DrawRoundRect(b, back, 5)
	if st.Focused {
		canvas.StrokeRoundRect(b.Expand(-.75), accent, 5, 1.5)
	}
	named("ui-plus").paint(canvas, geometry.NewRect(b.Min.X+9, b.Min.Y, 14, b.Height()), 14, accent, accent)
	canvas.DrawText("Add an effect", geometry.Rect{Min: geometry.Pt(b.Min.X+31, b.Min.Y), Max: b.Max}, rowFont, accent, false, widget.TextAlignLeft)
}

func (p *editPanel) focus(w widget.Widget) {
	if p.list.ctx != nil {
		p.list.ctx.RequestFocus(w)
	}
}

// update shows the look as it is now.
func (p *editPanel) update() {
	if of := fmt.Sprint(p.ed.loads, p.ed.text); of != p.usedOf {
		p.usedOf = of
		p.used.Set(p.ed.whereUsed(p.ed.look.name))
	}
	p.list.update()
	n := p.sub.Selected()
	if p.list.selected() < 0 {
		n = nil
	}
	isLook := n != nil && p.sub.isLook(n)
	p.lookPart.Show(isLook)
	if isLook {
		p.look.update()
	} else {
		p.look.dropMenu()
		if p.look.card.IsFocused() { // it was split into effects
			p.focus(p.list)
		}
	}
	p.showProps(n, isLook)
	p.showOptions()
	p.SetNeedsRedraw(true)
}

// showProps makes a row for each property of an effect, and shows the values. A
// look has them in a section of its own.
func (p *editPanel) showProps(n *screen.Node, isLook bool) {
	of := ""
	if n != nil && !isLook {
		of = pathID(p.sub.selected) + n.Type
	}
	if of != p.propsOf {
		p.propsOf, p.rows = of, nil
		p.props.ClearChildren()
		if of != "" {
			p.props.AddChild(primitives.Box(primitives.HBox(p.s.picture(p.sub.icon(n.Type), 18), p.s.text(n.Type, 13).Bold()).Gap(8).CrossAlign(primitives.CrossAxisCenter)).PaddingTop(6).PaddingBottom(4))
			own, _ := p.sub.Props(n)
			for _, prop := range own {
				r := p.s.row(p.sub, prop, p.sub.defaultOf(n, prop.Name), func(v screen.Value) error { return p.sub.Set(prop.Name, v) })
				r.widget = p.s.tip(r.widget, prop.Doc, popover.Left)
				r = p.s.optional(p.sub, r, p.focus)
				p.rows = append(p.rows, r)
				p.props.AddChild(r.widget)
			}
		}
	}
	for _, r := range p.rows {
		r.show(n.Get(r.prop.Name))
	}
}

// showOptions lists what each text can set of the look.
func (p *editPanel) showOptions() {
	all := p.sub.optionsOf(p.sub.file)
	of := "."
	for _, o := range all {
		of += fmt.Sprint(" ", o.Name, o.Kind, o.Choices)
	}
	if of != p.optionsOf {
		p.optionsOf, p.optionRow = of, nil
		p.options.ClearChildren()
		p.options.AddChild(p.s.section("Options of the look"))
		said := "Each text can set these for itself. Without that it has the value here."
		if len(all) == 0 {
			said = "None yet. The button after a property makes it one, so that each text can set it for itself."
		}
		p.options.AddChild(primitives.Box(p.s.text(said, 11).Color(p.s.color("onSurface").WithAlpha(.6))).PaddingBottom(4))
		for _, o := range all {
			r := p.s.row(p.sub, o, screen.Value{}, func(v screen.Value) error { return p.sub.setOptionValue(o.Name, v) })
			drop := button.New(button.Text("Remove the option "+o.Name), button.PainterOpt(resetPainter{toolPainter{style: p.s, icon: named("ui-delete")}}),
				button.OnClick(func() { _ = p.ed.dropLookOption(o.Name) })) // Message has the error
			r.widget = primitives.HBox(primitives.Expanded(r.widget), primitives.Sized(p.s.tip(drop, "Remove the option. The effects keep its value.", popover.Bottom),
				primitives.Fixed(resetWidth), primitives.Fixed(rowHeight))).Gap(4).CrossAlign(primitives.CrossAxisCenter)
			p.optionRow = append(p.optionRow, r)
			p.options.AddChild(r.widget)
		}
	}
	for _, r := range p.optionRow {
		r.show(p.sub.optionValueOf(r.prop.Name))
	}
}

// whereUsed says which texts change with a look.
func (e *Editor) whereUsed(name string) string {
	var here string
	var others []string
	for _, u := range e.lookUses(name) {
		if u.file != path.Base(e.name) {
			others = append(others, u.file)
			continue
		}
		switch n := len(u.nodes); n {
		case 1:
			here = "One place in " + u.file + " uses it."
		default:
			here = fmt.Sprintf("%d places in %s use it, and all of them change.", n, u.file)
		}
	}
	if here == "" {
		here = "Nothing in " + path.Base(e.name) + " uses it."
	}
	if n := len(others); n > 0 {
		if n > 3 {
			others = append(others[:2], fmt.Sprintf("%d more files", n-2))
		}
		also := " It is also in "
		if n == 1 {
			return here + also + others[0] + "."
		}
		return here + also + strings.Join(others[:len(others)-1], ", ") + " and " + others[len(others)-1] + "."
	}
	return here
}

// optional adds a button to the row of a property in the file of a look, which
// makes it an option of the look, or a plain value again.
func (s Style) optional(ed *Editor, r row, focus func(w widget.Widget)) row {
	if ed.owner == nil {
		return r
	}
	prop, show := r.prop, r.show
	bound := "" // the name of the option that it has
	ask := lines(4)
	asked := whole(primitives.Box(ask).PaddingXY(10, 8).Background(s.color("onSurface").WithAlpha(.06)).Rounded(6)).Show(false)
	open := func(on bool) {
		ask.ClearChildren()
		asked.Show(on)
		if !on {
			return
		}
		n := ed.Selected()
		def := n.Get(prop.Name)
		if def.Kind == screen.NoValue {
			def = ed.defaultOf(n, prop.Name)
		}
		name, value, why := state.NewSignal(ed.optionName(n, prop.Name)), state.NewSignal(showValue(prop.Kind, def)), state.NewSignal("")
		add := func() {
			v, err := readValue(prop.Kind, value.Get())
			if err == nil {
				err = ed.asOption(prop.Name, name.Get(), v)
			}
			if err != nil {
				why.Set(mistake(err))
				return
			}
			ask.ClearChildren()
			asked.Show(false)
		}
		field := func(label string, to state.Signal[string], hint string) (*textfield.Widget, widget.Widget) {
			f := textfield.New(textfield.PainterOpt(fieldPainter{style: s}), textfield.ValueSignal(to), textfield.Placeholder(hint), textfield.A11yLabel(label),
				textfield.OnSubmit(func(string) { add() }), textfield.OnChange(func(string) { why.Set("") }))
			return f, primitives.HBox(s.label(label), primitives.Expanded(primitives.Sized(f, primitives.Fill(), primitives.Fixed(rowHeight)))).Gap(6).CrossAlign(primitives.CrossAxisCenter)
		}
		first, nameRow := field("Option", name, "edgeColor")
		_, valueRow := field("Default", value, placeholder(prop))
		ask.AddChild(nameRow)
		ask.AddChild(valueRow)
		ask.AddChild(s.text("", 11).Color(warn).ContentSignal(why))
		ask.AddChild(primitives.HBox(s.button("Add option", button.Tonal, add), s.button("Cancel", button.TextOnly, func() {
			ask.ClearChildren()
			asked.Show(false)
		})).Gap(4))
		focus(first)
	}
	b := button.New(button.TextFn(func() string {
		if bound != "" {
			return "Make " + prop.Name + " a plain value"
		}
		return "Make " + prop.Name + " an option of the look"
	}), button.PainterOpt(optionPainter{resetPainter{toolPainter{style: s, icon: named("ui-option")}}, &bound}), button.OnClick(func() {
		if bound == "" {
			open(ask.ChildCount() == 0)
			return
		}
		ed.unbind(prop.Name, bound)
	}))
	r.widget = primitives.VBox(primitives.HBox(primitives.Expanded(r.widget), primitives.Sized(s.tip(b, "Whether each text can set "+prop.Name+" for itself", popover.Bottom),
		primitives.Fixed(resetWidth), primitives.Fixed(rowHeight))).Gap(4).CrossAlign(primitives.CrossAxisCenter), asked).CrossAlign(primitives.CrossAxisStretch)
	r.show = func(v screen.Value) {
		bound = ""
		if v.Kind == screen.Name && ed.optionValueOf(v.Text).Kind != screen.NoValue {
			bound = v.Text
		}
		b.SetNeedsRedraw(true)
		show(v)
	}
	return r
}

// unbind gives a property the value that its option has. The option goes if
// nothing else uses it.
func (e *Editor) unbind(prop, option string) {
	uses := 0
	e.file.Root.Walk(func(n *screen.Node) bool {
		for _, it := range n.Items {
			if it.Child == nil && !it.Property && strings.Contains(it.Value.String(), option) {
				uses++
			}
		}
		return true
	})
	if uses == 1 && e.owner.dropLookOption(option) == nil {
		return
	}
	_ = e.Set(prop, e.optionValueOf(option)) // Message has the error
}

// optionPainter draws the small button after a property, in the accent if it is
// an option.
type optionPainter struct {
	resetPainter
	bound *string
}

func (p optionPainter) PaintButton(canvas widget.Canvas, st button.PaintState) {
	if *p.bound == "" {
		p.resetPainter.PaintButton(canvas, st)
		return
	}
	p.style.back(canvas, st)
	p.icon.paint(canvas, st.Bounds, 12, p.style.accent(), p.style.accent())
}

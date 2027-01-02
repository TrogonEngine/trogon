package designer

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// lookPanel is the section "Look" of the inspector: the look to choose, and the
// presets and options of the chosen one.
type lookPanel struct {
	*primitives.BoxWidget

	ed       *Editor
	s        Style
	previews previews

	items  []Item // that the picker offers
	picked state.Signal[int]
	recent []string // the looks that were picked last, the latest first
	card   *lookCard
	menu   *lookMenu // nil while it is closed

	look     *looks.Look // of the toolkit or the program, nil for a form
	preset   int
	swatches []*presetSwatch
	said     state.Signal[string] // the name of a preset

	// What the parts are made for. They stay while it is the same, so that they
	// keep the focus.
	itemsOf, presetsOf, optionsOf string

	presets, options, save *primitives.BoxWidget
	// These hide what is empty.
	presetPart, optionPart, savePart           *primitives.SizedWidget
	resetPart, savedPart, splitPart            *primitives.SizedWidget
	editPart, customPart, copyPart             *primitives.SizedWidget
	resetTool, savedTool, editTool, customTool *button.Widget
	rows                                       []row

	naming *naming // what a name is asked for, or nil
	why    state.Signal[string]
}

// naming is a question for the name of a new look.
type naming struct {
	title, do string // the question and the button
	name      string // to begin with
	run       func(name string) error
	of        string // what was selected
}

// lines is a column of rows that are as wide as the panel.
func lines(gap float32, w ...widget.Widget) *primitives.BoxWidget {
	return primitives.VBox(w...).Gap(gap).CrossAlign(primitives.CrossAxisStretch)
}

func whole(w widget.Widget) *primitives.SizedWidget {
	return primitives.Sized(w, primitives.Fill(), primitives.Hug())
}

func newLookPanel(ed *Editor, s Style) *lookPanel {
	p := &lookPanel{ed: ed, s: s, previews: previews{ed: ed}, picked: state.NewSignal(-1), said: state.NewSignal(""), why: state.NewSignal(""),
		presets: lines(4), options: lines(2), save: lines(4)}
	p.card = newLookCard(p)
	p.presetPart, p.savePart, p.optionPart = whole(p.presets).Show(false), whole(p.save).Show(false), whole(p.options).Show(false)

	tool := func(icon, name string, do func(), can func() bool) (*button.Widget, *primitives.SizedWidget) {
		b, w := s.tool(icon, name, do, can)
		return b, primitives.Sized(w, primitives.Hug(), primitives.Hug())
	}
	p.resetTool, p.resetPart = tool("ui-reset", "Reset all options", func() {
		p.focus(p.card) // as this button does nothing now
		// Message has the error.
		_ = p.ed.changeLook("", func(n *screen.Node) { usePreset(p.look, n, n.Get("preset").Text) })
	}, p.changed)
	p.editTool, p.editPart = tool("ui-edit", "Edit the look", func() { _ = p.ed.EditLook(p.ed.Look().Type) }, nil) // Message has the error
	p.customTool, p.customPart = tool("ui-edit", "Customize", func() { p.askCopy(p.ed.Look().Type) }, nil)
	_, p.copyPart = tool("ui-duplicate", "Duplicate the look", func() { p.askCopy(p.ed.Look().Type) }, nil)
	p.savedTool, p.savedPart = tool("ui-bookmark", "Save as a look", func() {
		name := "MyLook"
		if look := p.ed.Look(); look != nil {
			name = "My" + look.Type
		}
		p.ask(&naming{title: "Name of the new look", do: "Save", name: p.ed.freeName(name), run: p.ed.SaveLook})
	}, func() bool { return p.naming == nil })
	_, p.splitPart = tool("ui-split", "Split into effects", func() {
		p.focus(p.card)
		_ = p.ed.Unfold() // Message has the error
	}, nil)
	head := primitives.HBox(primitives.Expanded(s.text("Look", rowFont).Bold().Color(s.color("onSurface").WithAlpha(.7))),
		p.resetPart, p.editPart, p.customPart, p.copyPart, p.savedPart, p.splitPart).CrossAlign(primitives.CrossAxisCenter)
	p.BoxWidget = lines(8, primitives.Sized(head, primitives.Fill(), primitives.Fixed(toolSize)), p.card.withSteps(), p.savePart, p.presetPart, p.optionPart).PaddingTop(4)
	p.SetSelf(p)
	return p
}

// changed reports whether the look has options of its own.
func (p *lookPanel) changed() bool {
	look := p.ed.Look()
	return p.look != nil && look != nil && slices.ContainsFunc(p.look.Options, func(o looks.Option) bool { return look.Get(o.Name).Kind != screen.NoValue })
}

// focus gives the focus to a control, once the panel was shown.
func (p *lookPanel) focus(w widget.Widget) {
	if p.card.ctx != nil {
		p.card.ctx.RequestFocus(w)
	}
}

// Event lets Escape leave the name for a new look.
func (p *lookPanel) Event(ctx widget.Context, e event.Event) bool {
	if p.BoxWidget.Event(ctx, e) {
		return true
	}
	if k, ok := e.(*event.KeyEvent); ok && p.naming != nil && k.KeyType != event.KeyRelease && k.Key == event.KeyEscape {
		p.ask(nil)
		p.focus(p.card)
		return true
	}
	return false
}

// update shows the look of what is selected. It returns whether there can be one.
func (p *lookPanel) update() bool { //nolint:gocyclo,cyclop // one part after the other
	text, look := p.ed.lookPlace()
	if p.naming != nil && p.naming.of != pathID(p.ed.selected) {
		p.ask(nil)
	}
	if text == nil && look == nil || p.ed.look != nil {
		p.showPresets(nil)
		p.showOptions(nil, nil)
		p.ask(nil)
		p.itemsOf = ""
		p.dropMenu()
		return false
	}
	on := text
	if p.ed.owner != nil { // the word of the screen
		on, _ = p.ed.owner.lookPlace()
	}
	p.previews.begin(text, p.previews.word(on))
	// The forms may have changed if something was loaded.
	if of := fmt.Sprint(p.ed.loads, text == nil); of != p.itemsOf {
		p.itemsOf = of
		p.dropMenu() // it shows the looks from before
		p.previews.kept = map[string]*preview{}
		p.items = p.ed.looks()
		if text != nil {
			p.items = slices.Insert(p.items, 0, Item{})
		}
	}
	name := ""
	p.look = nil
	if look != nil {
		name = look.Type
		if t := p.ed.typeOf(look.Type); t != nil {
			p.look = t.TextLook()
		}
	}
	p.picked.Set(slices.IndexFunc(p.items, func(it Item) bool { return it.Name == name }))
	// A saved look can be changed. Of the others, and of effects, only a new one
	// is made.
	saves, saved, kids := p.ed.WriteFile != nil, look != nil && p.look == nil, 0
	if text != nil {
		kids = len(text.Kids())
	}
	p.resetPart.Show(p.look != nil)
	p.splitPart.Show(p.look != nil)
	p.editPart.Show(saves && saved && text != nil)
	p.copyPart.Show(saves && saved && text != nil)
	p.customPart.Show(saves && p.look != nil && text != nil)
	p.savedPart.Show(saves && (kids > 1 || kids == 1 && !saved || text == nil))
	p.showPresets(look)
	p.showOptions(p.look, look)
	p.SetNeedsRedraw(true)
	return true
}

// dropMenu closes the menu if it is open.
func (p *lookPanel) dropMenu() {
	if p.menu != nil {
		p.closeMenu(p.menu.ctx)
	}
}

// choose gives the text an item of the picker.
func (p *lookPanel) choose(ctx widget.Context, item int) {
	p.closeMenu(ctx)
	name := p.items[item].Name
	if p.ed.SetLook(name) != nil || name == "" { // Message has the error
		return
	}
	p.recent = slices.DeleteFunc(p.recent, func(x string) bool { return x == name })
	p.recent = slices.Insert(p.recent, 0, name)
	p.recent = p.recent[:min(len(p.recent), 3)] // with None they fill two rows
}

// step gives the text the look before or after the one it has. Many steps are
// undone together.
func (p *lookPanel) step(by int) {
	if n := len(p.items); n > 0 {
		_ = p.ed.setLook("flick look", p.items[((max(p.picked.Get(), 0)+by)%n+n)%n].Name) // Message has the error
	}
}

// showPresets makes the swatches of the presets, if the look has several.
func (p *lookPanel) showPresets(look *screen.Node) {
	of := ""
	if p.look != nil && look != nil && len(p.look.Presets) > 1 {
		of = p.look.Name
		p.preset = max(0, slices.IndexFunc(p.look.Presets, func(x looks.Preset) bool { return x.Name == look.Get("preset").Text }))
		p.said.Set(p.look.Presets[p.preset].Name)
	}
	if of == p.presetsOf {
		return
	}
	p.presetsOf, p.swatches = of, nil
	p.presets.ClearChildren()
	p.presetPart.Show(of != "")
	if of == "" {
		return
	}
	all := primitives.HBox().Wrap(true)
	for i, x := range p.look.Presets {
		w, sized := p.newSwatch(i, x.Name, x.Doc)
		p.swatches = append(p.swatches, w)
		all.AddChild(sized)
	}
	p.presets.AddChild(primitives.HBox(p.s.text("Preset", rowFont), primitives.Expanded(p.s.text("", rowFont).Align(primitives.TextAlignEnd).
		Color(p.s.color("onSurface").WithAlpha(.6)).ContentSignal(p.said))).Gap(6))
	p.presets.AddChild(primitives.Box(all).Label("Presets"))
}

// tryPreset shows a preset on the canvas, or ends that with -1.
func (p *lookPanel) tryPreset(i int) {
	look := p.ed.Look()
	if i < 0 || i == p.preset || look == nil || p.look == nil || i >= len(p.look.Presets) {
		p.ed.endPreview()
		if p.look != nil && p.preset < len(p.look.Presets) {
			p.said.Set(p.look.Presets[p.preset].Name)
		}
		return
	}
	at, _ := p.ed.file.PathOf(look)
	k, name := p.look, p.look.Presets[i].Name
	p.said.Set(name)
	p.ed.preview(func(f *screen.File) *screen.Node { usePreset(k, f.At(at), name); return nil })
}

// choosePreset puts a preset into the file, and gives it the focus.
func (p *lookPanel) choosePreset(ctx widget.Context, i int, merge string) {
	p.ed.endPreview()
	k := p.look
	if k == nil || i >= len(k.Presets) {
		return
	}
	_ = p.ed.changeLook(merge, func(n *screen.Node) { usePreset(k, n, k.Presets[i].Name) }) // Message has the error
	if i < len(p.swatches) {
		ctx.RequestFocus(p.swatches[i])
	}
}

// showOptions makes a row for each option, and shows the values.
func (p *lookPanel) showOptions(k *looks.Look, look *screen.Node) {
	of := ""
	var own []screen.Prop
	if look != nil {
		own, _ = p.ed.Props(look)
		of = look.Type + " " + look.Get("preset").Text
		for _, prop := range own { // a form may have others after a change
			of += " " + prop.Name
		}
	}
	if of != p.optionsOf {
		p.optionsOf, p.rows = of, nil
		p.options.ClearChildren()
		if k != nil {
			for _, o := range append(slices.Clone(k.Options), scaleOption) {
				p.rows = append(p.rows, p.s.optional(p.ed, p.option(look, o), p.focus))
			}
		} else {
			for _, prop := range own {
				p.rows = append(p.rows, p.s.optional(p.ed, p.s.row(p.ed, prop, p.ed.defaultOf(look, prop.Name), func(v screen.Value) error { return p.ed.setOption("look "+prop.Name, prop.Name, v) }), p.focus))
			}
		}
		for _, r := range p.rows {
			p.options.AddChild(r.widget)
		}
		p.optionPart.Show(len(p.rows) > 0)
	}
	for _, r := range p.rows {
		r.show(look.Get(r.prop.Name))
	}
}

// option makes the controls of an option.
func (p *lookPanel) option(look *screen.Node, o looks.Option) row {
	ed, s := p.ed, p.s
	_, def, _ := ed.option(look, o.Name) // the rows are made again for another preset
	hint := showValue(screen.KindColor, optionValue(def))
	prop := screen.Prop{Name: o.Name, Doc: o.Doc}
	change := func(merge string) func(v screen.Value) error {
		return func(v screen.Value) error { return ed.setOption(merge+o.Name, o.Name, v) }
	}
	var control, beside, focus widget.Widget
	var show, typed func(v screen.Value) // what is in effect, and what is set
	switch o.Kind {
	case looks.Number:
		prop.Kind, prop.Live = screen.KindNumber, true
		control, typed = s.field(ed, prop, hint, change("look "))
		beside, show = s.slider(o, func(v float32) { _ = change("slide ")(optionValue(v)) }, ed.EndMerge) // Message has the error
	case looks.Color:
		prop.Kind, prop.Live = screen.KindColor, true
		control, typed = s.field(ed, prop, hint, change("look "))
		beside, show = s.swatch(ed)
	case looks.Switch:
		on := state.NewSignal(false)
		control = checkbox.New(checkbox.LabelOpt(o.Name), checkbox.A11yHint(o.Doc), checkbox.CheckedSignal(on), checkbox.PainterOpt(switchPainter{s}),
			checkbox.OnToggle(func(on bool) { _ = change("look ")(optionValue(on)) })) // Message has the error
		show = func(v screen.Value) { on.Set(v.Text == "true") } //nolint:goconst // how a file writes it
	case looks.Choice:
		control, show = s.choice(o.Choices, change("look "), nil)
	}
	focus = control
	if z, ok := control.(*primitives.SizedWidget); ok {
		focus = z.Children()[0]
	}

	// The button that takes a setting back keeps its place.
	back := primitives.HBox()
	place := primitives.Sized(back, primitives.Fixed(resetWidth), primitives.Fixed(rowHeight))
	reset := button.New(button.Text("Reset "+o.Name), button.PainterOpt(resetPainter{toolPainter{style: s, icon: named("ui-reset")}}), button.OnClick(func() {
		ed.EndMerge()
		_ = change("")(screen.Value{}) // Message has the error
		p.focus(focus)
	}))
	resetAt := primitives.Sized(s.tip(reset, "Reset "+o.Name, popover.Bottom), primitives.Fixed(resetWidth), primitives.Fixed(rowHeight))

	parts := []widget.Widget{primitives.Sized(primitives.HBox(primitives.Expanded(s.text(o.Name, rowFont).MaxLines(1).Ellipsis()), place).
		CrossAlign(primitives.CrossAxisCenter), primitives.Fixed(labelWidth), primitives.Hug())}
	switch o.Kind {
	case looks.Number:
		parts = append(parts, primitives.Expanded(beside), primitives.Sized(control, primitives.Fixed(numberWidth), primitives.Hug()))
	case looks.Color:
		parts = append(parts, beside, primitives.Expanded(control))
	case looks.Switch:
		parts = append(parts, primitives.Sized(control, primitives.Fixed(switchWidth), primitives.Fixed(rowHeight)))
	default:
		parts = append(parts, primitives.Expanded(control))
	}
	all := s.tip(primitives.HBox(parts...).Gap(6).CrossAlign(primitives.CrossAxisCenter), o.Doc, popover.Left)
	return row{prop: prop, widget: all, show: func(v screen.Value) {
		if typed != nil {
			typed(v)
		}
		if isSet := v.Kind != screen.NoValue; isSet != (back.ChildCount() > 0) {
			back.ClearChildren()
			if isSet {
				back.AddChild(resetAt)
			}
		}
		if v.Kind == screen.NoValue {
			v = optionValue(def)
		}
		show(v)
	}}
}

// slider makes a slider for a number. done runs when it is let go.
func (s Style) slider(o looks.Option, change func(v float32), done func()) (widget.Widget, func(v screen.Value)) {
	value, bound := state.NewSignal(o.Min), state.NewSignal(false)
	w := slider.New(slider.Min(o.Min), slider.Max(o.Max), slider.Step(sliderStep(o.Max-o.Min)), slider.ValueSignal(value), slider.DisabledSignal(bound),
		slider.A11yHint(o.Name+". "+o.Doc), slider.PainterOpt(sliderPainter{s}),
		slider.OnChange(change), slider.OnCommit(func(float32) { done() }))
	return primitives.Sized(w, primitives.Fill(), primitives.Fixed(18)), func(v screen.Value) {
		bound.Set(v.Kind != screen.Number) // it follows the program
		if v.Kind == screen.Number {
			value.Set(min(max(float32(v.Num()), o.Min), o.Max))
		}
	}
}

// sliderStep returns a round step, of which a range has at least a hundred.
func sliderStep(length float32) float32 {
	if length <= 0 {
		return 0
	}
	ten := math.Pow(10, math.Floor(math.Log10(float64(length)/100)))
	for _, k := range []float64{5, 2} {
		if float64(length)/(k*ten) >= 99.9 {
			return float32(k * ten)
		}
	}
	return float32(ten)
}

// askCopy asks for the name of a copy of a look, to change it.
func (p *lookPanel) askCopy(look string) {
	name, title := "My"+look, "Name of your version of "+look
	if p.ed.typeOf(look) == nil {
		name, title = look, "Name of the copy of "+look
	}
	p.ask(&naming{title: title, do: "Create and edit", name: p.ed.freeName(name), run: func(name string) error { return p.ed.copyLook(look, name) }})
}

// askNew asks for the name of a look that is made of what the text has.
func (p *lookPanel) askNew(name string) {
	if p.ed.checkFormName(name) != nil {
		name = p.ed.freeName("MyLook")
	}
	p.ask(&naming{title: "Name of the new look", do: "Create and edit", name: name, run: p.ed.newLook})
}

// formName makes a name for a look of what somebody has typed, or "".
func formName(typed string) string {
	name := ""
	for _, word := range strings.FieldsFunc(typed, func(r rune) bool { return r > 'z' || !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		name += strings.ToUpper(word[:1]) + word[1:]
	}
	return name
}

// ask shows the field for the name of a new look, or hides it without a question.
func (p *lookPanel) ask(q *naming) {
	if q == nil && p.naming == nil {
		return
	}
	p.naming = q
	p.save.ClearChildren()
	p.why.Set("")
	p.savePart.Show(q != nil)
	if q == nil {
		return
	}
	q.of = pathID(p.ed.selected)
	name := state.NewSignal(q.name)
	do := func() {
		if err := q.run(name.Get()); err != nil {
			p.why.Set(mistake(err))
			return
		}
		p.ask(nil)
	}
	field := textfield.New(textfield.PainterOpt(fieldPainter{style: p.s}), textfield.ValueSignal(name), textfield.Placeholder("MyGold"),
		textfield.A11yLabel(q.title), textfield.OnSubmit(func(string) { do() }), textfield.OnChange(func(string) { p.why.Set("") }))
	p.save.AddChild(p.s.text(q.title, rowFont))
	p.save.AddChild(primitives.Sized(field, primitives.Fill(), primitives.Fixed(rowHeight)))
	p.save.AddChild(p.s.text("", 11).Color(warn).ContentSignal(p.why))
	p.save.AddChild(primitives.HBox(p.s.button(q.do, button.Tonal, do), p.s.button("Cancel", button.TextOnly, func() { p.ask(nil); p.focus(p.card) })).Gap(4))
	p.focus(field)
}

const (
	resetWidth  = 18
	numberWidth = 46
)

// resetPainter draws the small button after an option.
type resetPainter struct{ toolPainter }

func (p resetPainter) PaintButton(canvas widget.Canvas, st button.PaintState) {
	on := p.style.color("onSurface")
	p.style.back(canvas, st)
	color := on.WithAlpha(.6)
	if st.Hovered || st.Focused {
		color = on
	}
	p.icon.paint(canvas, st.Bounds, 12, color, color)
}

const switchWidth = 32

// switchPainter draws a checkbox as a switch that fits into a row. Its label
// stands before it.
type switchPainter struct{ style Style }

func (switchPainter) CheckboxBoxSize() float32  { return rowHeight }
func (switchPainter) CheckboxLabelGap() float32 { return 0 }
func (switchPainter) CheckboxFontSize() float32 { return rowFont }

func (p switchPainter) PaintCheckbox(canvas widget.Canvas, st checkbox.PaintState) {
	on := p.style.color("onSurface")
	b := geometry.NewRect(st.Bounds.Min.X+1, st.Bounds.Center().Y-8, switchWidth-2, 16)
	back, x := on.WithAlpha(.2), b.Min.X+8
	if st.Checked {
		back, x = p.style.accent(), b.Max.X-8
	}
	if st.Hovered {
		back = back.WithAlpha(min(1, back.A+.1))
	}
	canvas.DrawRoundRect(b, back, 8)
	canvas.DrawCircle(geometry.Pt(x, b.Center().Y), 5.5, widget.ColorWhite)
	if st.Focused {
		canvas.StrokeRoundRect(b.Expand(1.5), p.style.accent(), 9.5, 1)
	}
}

// sliderPainter draws a slider that fits into a row.
type sliderPainter struct{ style Style }

func (sliderPainter) SliderThumbRadius() float32 { return 6 }
func (sliderPainter) SliderTrackHeight() float32 { return 3 }

func (p sliderPainter) PaintSlider(canvas widget.Canvas, st slider.PaintState) {
	on := p.style.color("onSurface")
	fill, knob := p.style.accent(), widget.ColorWhite
	if st.Disabled {
		fill, knob = on.WithAlpha(.2), on.WithAlpha(.3)
	}
	const r = 6
	y, from, to := st.Bounds.Center().Y, st.Bounds.Min.X+r, st.Bounds.Max.X-r
	x := from + (to-from)*st.Progress
	canvas.DrawRoundRect(geometry.NewRect(from, y-1.5, to-from, 3), on.WithAlpha(.2), 1.5)
	canvas.DrawRoundRect(geometry.NewRect(from, y-1.5, x-from, 3), fill, 1.5)
	if st.Focused || st.Dragging {
		canvas.DrawCircle(geometry.Pt(x, y), r+2, p.style.accent().WithAlpha(.4))
	}
	canvas.DrawCircle(geometry.Pt(x, y), r-.5, knob)
}

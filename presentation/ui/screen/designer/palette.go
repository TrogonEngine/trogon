package designer

import (
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/internal/search"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// icon returns the icon of a type of the library or of a form.
func (e *Editor) icon(name string) *glyph {
	if t := e.typeOf(name); t != nil {
		return typeIcon(t)
	}
	if e.isEffect(&screen.Node{Type: name}) {
		return groupIcon(formGroup)
	}
	return typeIcon(nil)
}

// effectGroup and programGroup are headings in the list of what can be added.
// The types of the toolkit have their own, see [screen.Type.Group].
const (
	effectGroup  = "Effects"
	programGroup = "This program"
	screenGroup  = "Screens of the folder"
)

// headings is the order in which they come. Others follow.
var headings = []string{effectGroup, "Auto layout", "Lists", "Layout", "Text and media", "Controls", "Values"}

func headingOf(it Item) string {
	switch {
	case it.Effect:
		return effectGroup
	case it.Form:
		return screenGroup
	case it.Group == "":
		return programGroup
	}
	return it.Group
}

// NewPalette makes the list of what can be added. A click adds it to the
// selected container, or after the selected widget. Effects show while a text, a
// button or one of their effects is selected, and go there. Looks are in the
// inspector. The field above finds in the list, and Enter there adds the best.
// While a look is being changed, it has only effects, and they go there.
func NewPalette(ed *Editor, s Style) widget.Widget { //nolint:gocognit // a panel with its callbacks
	s = s.withDefaults()
	var all, shown []Item
	searched := false // whether shown is what was searched for
	query := state.NewSignal("")
	list := primitives.VBox().Gap(4).PaddingXY(panelPadding, 0).PaddingBottom(panelPadding).CrossAlign(primitives.CrossAxisStretch)
	find := func() (found []Item) {
		entries := make([]search.Entry, len(all))
		for i, it := range all {
			entries[i] = search.Entry{Label: it.Name, Words: []string{it.Doc, headingOf(it)}}
		}
		for _, i := range search.Find(query.Get(), entries) {
			found = append(found, all[i])
		}
		return found
	}
	add := func(it Item) { _ = ed.Add(it.Text) } // Message has the error
	grid := func(items []Item) widget.Widget {
		names := make([]string, len(all))
		for i, it := range all {
			names[i] = it.Name
		}
		g := newItemGrid(names)
		for _, it := range items {
			b := button.New(button.Text(it.Name), button.A11yHint(it.Doc), button.OnClick(func() { add(it) }),
				button.PainterOpt(itemPainter{toolPainter{style: s, icon: ed.target().icon(it.Name)}}))
			g.AddChild(s.tip(b, it.Doc, popover.Right))
		}
		return g
	}
	fill := func() {
		items := find()
		if slices.Equal(items, shown) && searched == (query.Get() != "") && list.ChildCount() > 0 {
			return
		}
		shown, searched = items, query.Get() != ""
		list.ClearChildren()
		switch {
		case len(items) == 0:
			list.AddChild(primitives.Box(s.text("No matching widgets", rowFont).Color(s.color("onSurface").WithAlpha(.6))).PaddingXY(itemIcon, 12))
			return
		case searched: // the best first
			list.AddChild(primitives.Box(grid(items)).PaddingTop(panelPadding).CrossAlign(primitives.CrossAxisStretch))
			return
		}
		order := slices.Clone(headings)
		for _, it := range items {
			if h := headingOf(it); !slices.Contains(order, h) {
				order = append(order, h)
			}
		}
		for _, h := range order {
			if part := slices.DeleteFunc(slices.Clone(items), func(it Item) bool { return headingOf(it) != h }); len(part) > 0 {
				list.AddChild(primitives.Box(s.section(h)).PaddingXY(itemIcon, 0))
				list.AddChild(grid(part))
			}
		}
	}
	field := primitives.Sized(textfield.New(
		textfield.PainterOpt(fieldPainter{style: s, search: true}), textfield.InputTypeOpt(textfield.TypeSearch), textfield.ValueSignal(query),
		textfield.Placeholder("Search"), textfield.A11yLabel("Search in what can be added"),
		textfield.OnChange(func(string) { fill() }),
		textfield.OnSubmit(func(string) {
			if found := find(); len(found) > 0 && query.Get() != "" {
				add(found[0])
			}
		}),
	), primitives.Fill(), primitives.Fixed(rowHeight))
	top := primitives.Box(field).PaddingXY(panelInset, 0).PaddingTop(12).PaddingBottom(4).CrossAlign(primitives.CrossAxisStretch)
	return follow(ed, primitives.VBox(top, primitives.Expanded(s.scroll(list))).CrossAlign(primitives.CrossAxisStretch), func() {
		on := ed.target()
		all = slices.DeleteFunc(on.Items(), func(it Item) bool { return it.Look || on.owner != nil && !it.Effect })
		if f := on.File(); f != nil {
			if to, _ := on.place(f, true); to == nil {
				all = slices.DeleteFunc(all, func(it Item) bool { return it.Effect })
			}
		}
		fill()
	})
}

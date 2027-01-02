package desk

import (
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// palette is the Add list. A click adds, and a drag puts the new widget where
// it is let go.
type palette struct {
	*primitives.BoxWidget
	d     *Desk
	stock func() widget.Widget // the list of the stock designer
	query state.Signal[string]
	list  *primitives.BoxWidget
	mine  widget.Widget
	key   string // what the list shows
	look  bool   // the stock list shows, for the effects of a look
	items []designer.Item

	picture string // for a new Image, if the stock list has none
}

const (
	basicGroup  = "Basics"
	effectGroup = "Effects"
	screenGroup = "Screens of the folder"
	noPicture   = "Put a PNG or JPEG picture in the folder of this screen first."
)

var (
	basics = []string{"Text", "Button", "Image"}
	groups = []string{basicGroup, effectGroup, readyGroup, "Layout", "Auto layout", "Controls", "Text and media", "Values", "Lists", "This program", screenGroup}
)

func newPalette(d *Desk, look designer.Style) *palette {
	p := &palette{d: d, query: state.NewSignal(""), stock: func() widget.Widget { return designer.NewPalette(d.ed, look) }}
	p.list = primitives.VBox().Gap(4).PaddingXY(8, 0).PaddingBottom(8).CrossAlign(primitives.CrossAxisStretch)
	field := primitives.Sized(textfield.New(
		textfield.PainterOpt(&fieldPainter{s: d.s}), textfield.InputTypeOpt(textfield.TypeSearch), textfield.ValueSignal(p.query),
		textfield.Placeholder(d.s.t("Search")), textfield.A11yLabel(d.s.t("Search in what can be added")),
		textfield.OnChange(func(string) { p.fill() }),
		textfield.OnSubmit(func(string) {
			if found := p.found(); len(found) > 0 && p.query.Get() != "" {
				p.add(found[0], nil)
			}
		}),
	), primitives.Fill(), primitives.Fixed(rowHeight))
	top := primitives.Box(field).PaddingXY(panelInset, 0).PaddingTop(12).PaddingBottom(4).CrossAlign(primitives.CrossAxisStretch)
	var o []scrollview.Option
	if sp := d.s.look.ScrollView; sp != nil {
		o = append(o, scrollview.PainterOpt(sp))
	}
	p.mine = primitives.VBox(top, primitives.Expanded(scrollview.New(p.list, o...))).CrossAlign(primitives.CrossAxisStretch)
	p.BoxWidget = primitives.VBox(primitives.Expanded(p.mine)).CrossAlign(primitives.CrossAxisStretch)
	p.SetSelf(p)
	return p
}

func (p *palette) refresh() {
	if look := p.d.inLook(); look != p.look {
		p.look = look
		p.ClearChildren()
		if look {
			p.AddChild(primitives.Expanded(p.stock()))
		} else {
			p.AddChild(primitives.Expanded(p.mine))
		}
	}
	if p.look || p.d.ed.File() == nil {
		return
	}
	all := p.d.ed.Items()
	clear(p.d.effectForms)
	for _, it := range all {
		if it.Form {
			p.d.effectForms[it.Name] = it.Effect
		}
	}
	effects := p.d.takesEffects()
	all = slices.DeleteFunc(all, func(it designer.Item) bool { return it.Look || it.Effect && !effects })
	if !slices.ContainsFunc(all, func(it designer.Item) bool { return it.Name == "Image" }) {
		it := designer.Item{Name: "Image", Doc: noPicture, Group: "Text and media"}
		if p.picture == "" {
			p.picture = p.d.anyPicture()
		}
		if p.picture != "" {
			it.Doc = "A picture in a PNG or JPEG file."
			it.Text = "Image { source: " + screen.StringValue(p.picture).String() + " }"
		}
		all = append(all, it)
	}
	for _, m := range readyMenus {
		all = append(all, designer.Item{Name: m.name, Doc: m.doc, Text: m.text, Group: readyGroup, Tags: "ready menu"})
	}
	p.items = all
	p.fill()
}

// anyPicture finds a picture below the folder of the screen, as a source for
// an Image. The stock list only looks into a few folders.
func (d *Desk) anyPicture() string {
	files, dir := d.ed.Options().Files, path.Dir(d.ed.Name())
	if files == nil {
		return ""
	}
	found, left := "", 2000 // enough for a folder of screens, and never slow
	_ = fs.WalkDir(files, dir, func(name string, e fs.DirEntry, err error) error {
		if left--; err != nil || left < 0 {
			return fs.SkipDir
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".jpg", ".jpeg":
			if !e.IsDir() {
				found = strings.TrimPrefix(strings.TrimPrefix(name, dir), "/")
				return fs.SkipAll
			}
		}
		return nil
	})
	return found
}

// takesEffects reports whether an effect can go into the selected widget.
func (d *Desk) takesEffects() bool {
	n := d.ed.Selected()
	if n == nil || len(d.also) > 0 {
		return false
	}
	t := d.typeOf(n)
	return d.isEffect(n) || t != nil && t.Children == screen.EffectChildren
}

func groupOf(it designer.Item) string {
	switch {
	case slices.Contains(basics, it.Name) && !it.Form:
		return basicGroup
	case it.Effect:
		return effectGroup
	case it.Form:
		return screenGroup
	case it.Group == "":
		return "This program"
	}
	return it.Group
}

// found returns the items that have all the words of the search, those whose
// name begins with it first.
func (p *palette) found() []designer.Item {
	query := strings.ToLower(strings.TrimSpace(p.query.Get()))
	if query == "" {
		return p.items
	}
	rank := func(it designer.Item) int {
		name := strings.ToLower(p.d.s.t(it.Name))
		all := strings.ToLower(it.Name + " " + p.d.s.t(it.Name) + " " + p.d.s.t(groupOf(it)) + " " + it.Doc + " " + groupOf(it) + " " + it.Tags)
		for _, w := range strings.Fields(query) {
			if !strings.Contains(all, w) {
				return -1
			}
		}
		switch {
		case strings.HasPrefix(name, query):
			return 0
		case strings.Contains(name, query):
			return 1
		}
		return 2
	}
	found := slices.DeleteFunc(slices.Clone(p.items), func(it designer.Item) bool { return rank(it) < 0 })
	slices.SortStableFunc(found, func(a, b designer.Item) int { return rank(a) - rank(b) })
	return found
}

func (p *palette) fill() {
	items := p.found()
	key := p.query.Get()
	for _, it := range items {
		key += "\n" + it.Name + it.Text
	}
	if key == p.key && p.list.ChildCount() > 0 {
		return
	}
	p.key = key
	p.list.ClearChildren()
	pictures := buttonsOf(p.stock())
	grid := func(items []designer.Item) widget.Widget {
		g := primitives.Grid(2).Gap(4)
		for _, it := range items {
			g.AddChild(p.d.s.tip(p.item(it, pictures[it.Name]), it.Doc, popover.Right))
		}
		return g
	}
	if len(items) == 0 {
		p.list.AddChild(primitives.Box(p.d.s.text("Nothing found. Try a shorter word.", rowFont).Color(p.d.s.color("onSurface").WithAlpha(.6))).PaddingXY(8, 12))
		return
	}
	if p.query.Get() != "" {
		p.list.AddChild(primitives.Box(grid(items)).PaddingTop(8).CrossAlign(primitives.CrossAxisStretch))
		return
	}
	order := slices.Clone(groups)
	for _, it := range items {
		if g := groupOf(it); !slices.Contains(order, g) {
			order = append(order, g)
		}
	}
	for _, g := range order {
		part := slices.DeleteFunc(slices.Clone(items), func(it designer.Item) bool { return groupOf(it) != g })
		if g == basicGroup {
			slices.SortFunc(part, func(a, b designer.Item) int { return slices.Index(basics, a.Name) - slices.Index(basics, b.Name) })
		}
		if len(part) > 0 {
			p.list.AddChild(primitives.Box(p.d.s.section(g)).PaddingXY(8, 0))
			p.list.AddChild(grid(part))
		}
	}
}

func (p *palette) item(it designer.Item, from *button.Widget) widget.Widget {
	w := &item{p: p, it: it, Widget: button.New(button.Text(it.Name), button.A11yHint(it.Doc), button.OnClick(func() { p.add(it, nil) }),
		button.PainterOpt(itemPainter{buttonPainter{s: p.d.s, from: from, framed: true}}))}
	w.SetSelf(w)
	return w
}

// itemPainter puts the name after the room for an icon, also without one.
type itemPainter struct{ buttonPainter }

func (p itemPainter) PaintButton(canvas widget.Canvas, st button.PaintState) {
	name := st.Text
	if p.from == nil {
		st.Text = ""
	}
	p.buttonPainter.PaintButton(canvas, st)
	if p.from != nil {
		return
	}
	on, b := p.s.color("onSurface"), st.Bounds
	if name == "Image" {
		f := geometry.NewRect(b.Min.X+9, b.Center().Y-6, 14, 12)
		canvas.StrokeRoundRect(f, on.WithAlpha(.75), 2, 1.5)
		canvas.DrawLine(geometry.Pt(f.Min.X+2, f.Max.Y-2), geometry.Pt(f.Min.X+6, f.Min.Y+5), p.s.accent(), 1.5)
		canvas.DrawLine(geometry.Pt(f.Min.X+6, f.Min.Y+5), geometry.Pt(f.Max.X-2, f.Max.Y-2), p.s.accent(), 1.5)
	} else {
		p.page(canvas, b)
	}
	canvas.PushClip(b)
	canvas.DrawText(p.s.t(name), geometry.Rect{Min: geometry.Pt(b.Min.X+iconRoom, b.Min.Y), Max: b.Max}, rowFont, on.WithAlpha(.92), false, widget.TextAlignLeft)
	canvas.PopClip()
}

// page draws a small page with lines, which stands for a ready-made menu.
func (p itemPainter) page(canvas widget.Canvas, b geometry.Rect) {
	on := p.s.color("onSurface")
	page := geometry.NewRect(b.Min.X+10, b.Center().Y-7, 12, 14)
	canvas.StrokeRoundRect(page, on.WithAlpha(.75), 2, 1.5)
	for i := range 3 {
		y := page.Min.Y + 4 + 3*float32(i)
		canvas.DrawLine(geometry.Pt(page.Min.X+3, y), geometry.Pt(page.Max.X-3, y), p.s.accent(), 1)
	}
}

func (p *palette) add(it designer.Item, at *landing) {
	d := p.d
	if it.Text == "" {
		if d.cfg.Pick == nil {
			d.ed.Say(noPicture)
			return
		}
		d.cfg.Pick(Pick{Kind: PickPicture, Prop: "source", Set: func(name string) error {
			if name == "" {
				return nil
			}
			n := &screen.Node{Type: "Image"}
			n.Set("source", screen.StringValue(name))
			return d.insert([]*screen.Node{n}, at, "add")
		}}, p.ScreenOrigin())
		return
	}
	if it.Effect {
		_ = d.ed.Add(it.Text) // Message has the error, here and below
		return
	}
	n, lines, err := parsed(it.Text)
	if err != nil {
		d.ed.Say(err.Error())
		return
	}
	d.notes = lines
	_ = d.insert([]*screen.Node{n}, at, "add")
	d.notes = nil
}

// item is a button of the list that can be dragged onto the canvas.
type item struct {
	*button.Widget
	p    *palette
	it   designer.Item
	from geometry.Point
	down bool
	gone bool // this press became a drag, which Escape may have ended
}

// Event starts a drag when the pointer moves with the button down.
func (w *item) Event(ctx widget.Context, ev event.Event) bool {
	e, ok := ev.(*event.MouseEvent)
	if !ok {
		return w.Widget.Event(ctx, ev)
	}
	stage := w.p.d.stage
	pc, _ := ctx.(widget.PointerCapturer)
	switch {
	case e.IsPress() && e.IsLeftButton():
		w.from, w.down, w.gone = e.GlobalPosition, true, false
		if pc != nil {
			pc.CapturePointer(w)
		}
	case (e.IsMove() || e.IsDrag()) && w.down:
		if !w.gone && stage.g == nil && far(e.GlobalPosition, w.from) >= slack && !w.it.Effect && w.it.Text != "" {
			w.gone = true
			w.leave(ctx, e) // so that it does not count as a click
			stage.beginAdd(w.it)
		}
		if stage.g != nil && stage.g.kind == adding {
			stage.addTo(e.GlobalPosition)
		}
		return true
	case e.IsRelease() && w.down:
		w.down = false
		if pc != nil {
			pc.ReleasePointer(w)
		}
		if g := stage.g; g != nil && g.kind == adding {
			stage.addTo(e.GlobalPosition)
			stage.g = nil
			stage.SetNeedsRedraw(true)
			if g.land != nil {
				w.p.add(w.it, g.land)
			}
			return true
		}
		if w.gone {
			return true
		}
		// A captured pointer comes in window coordinates.
		local := *e
		local.Position = e.GlobalPosition.Sub(w.ScreenOrigin()).Add(w.Bounds().Min)
		return w.Widget.Event(ctx, &local)
	}
	return w.Widget.Event(ctx, ev)
}

func (w *item) leave(ctx widget.Context, e *event.MouseEvent) {
	out := *e
	out.MouseType = event.MouseLeave
	w.Widget.Event(ctx, &out)
}

// beginAdd drags a new widget from the Add list.
func (s *stage) beginAdd(it designer.Item) {
	n, _, err := parsed(it.Text)
	if err != nil || s.d.compare.on || s.d.ed.Err() != nil {
		return
	}
	s.Commit()
	s.g = &gesture{kind: adding, add: []*screen.Node{n}, name: it.Name}
}

// addTo shows where the new widget would go.
func (s *stage) addTo(window geometry.Point) {
	g, d := s.g, s.d
	g.at, g.land, g.clash = s.toScreen(window), nil, nil
	if s.contains(window) {
		g.land = d.land(g.at, nil, s.scale())
	}
	if l := g.land; l != nil && l.free && d.textOf(g.add[0]) != "" {
		// About as large as the text will be; the real one is measured after.
		r := geometry.FromPointSize(g.at, geometry.Sz(40, 20))
		for _, t := range d.texts(nil) {
			if overlaps(r, t.rect) {
				g.clash = append(g.clash, clash{r, g.name, t.name})
			}
		}
	}
	s.SetNeedsRedraw(true)
}

package designer

import (
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/internal/search"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// lookMenu is the open picker: a search, the groups, the looks as tiles, and what
// the marked one is. The field has the focus all the time. The arrows go over the
// tiles, or after Tab over the groups.
//
// All bounds are those in the window, as the menu stands above the panels.
type lookMenu struct {
	widget.WidgetBase

	p      *lookPanel
	ctx    widget.Context // it was opened with, and paints in its fonts
	anchor geometry.Rect  // of the closed picker
	query  state.Signal[string]
	doc    state.Signal[string]

	field  *textfield.Widget
	foot   *primitives.TextWidget
	groups []*spot // to filter by; the first one is all
	tiles  []*spot // that the search has found
	clear  *spot   // in an empty menu

	// What makes and changes looks, if the program can write them.
	add   *spot   // a new look, or nil
	tools []*spot // on the marked tile
	over  *spot   // the tool under the pointer
	ask   int     // the item to delete, after a question, or -1
	sure  []*spot // the answers: Keep and Delete
	yes   bool    // whether Enter deletes
	bad   bool    // whether doc says what does not work

	heads     []menuHead
	group     int     // of groups
	inGroups  bool    // whether the arrows are for them
	marked    int     // of tiles, or -1
	scroll    float32 // of the tiles
	content   float32 // the height of all tiles
	top, tile float32 // where the tiles begin, and how high the picture of one is
	above     bool    // whether it stands above the picker
}

// menuHead is the title of some tiles.
type menuHead struct {
	text string
	y    float32
}

// spot is a part of the menu that can be chosen. The menu draws it, and gives it
// what happens. It is a widget so that screen readers find it.
type spot struct {
	widget.WidgetBase
	role        a11y.Role
	label, hint string
	item        int    // of lookPanel.items, for a tile
	group       string // for a group
	at          geometry.Rect
	state       func() a11y.State
	act         func()
	icon        string // of a tool
}

func newSpot(role a11y.Role, label, hint string) *spot {
	s := &spot{role: role, label: label, hint: hint, state: func() a11y.State { return a11y.State{} }}
	s.SetVisible(true)
	s.SetEnabled(true)
	return s
}

func (s *spot) place(b geometry.Rect) {
	s.SetBounds(b)
	s.SetScreenOrigin(b.Min)
}

func (s *spot) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(s.Bounds().Size())
}
func (*spot) Draw(widget.Context, widget.Canvas)     {}
func (*spot) Event(widget.Context, event.Event) bool { return false }
func (*spot) Children() []widget.Widget              { return nil }
func (s *spot) AccessibilityRole() a11y.Role         { return s.role }
func (s *spot) AccessibilityLabel() string           { return s.label }
func (s *spot) AccessibilityHint() string            { return s.hint }
func (*spot) AccessibilityValue() string             { return "" }
func (s *spot) AccessibilityState() a11y.State       { return s.state() }
func (*spot) AccessibilityActions() []a11y.Action    { return []a11y.Action{a11y.ActionSelect} }

const (
	menuWidth  = 356
	menuHeight = 580 // at most
	menuPad    = 10
	menuEdge   = 8 // to the window and the picker
	tileGap    = 8
	tileName   = 22 // below a picture
	chipHeight = 24
	chipGap    = 4
	headHeight = 26
	footHeight = 48
	emptySpace = 150
)

const (
	allLooks    = "All"
	recentLooks = "Recently used"
)

// openMenu opens the picker. typed is what the user has begun to search for.
func (p *lookPanel) openMenu(ctx widget.Context, anchor geometry.Rect, typed string) {
	om := ctx.OverlayManager()
	if om == nil || p.menu != nil {
		return
	}
	p.ed.EndMerge()
	s := p.s
	m := &lookMenu{p: p, ctx: ctx, anchor: anchor, marked: -1, ask: -1, query: state.NewSignal(typed), doc: state.NewSignal("")}
	m.SetSelf(m)
	m.SetVisible(true)
	m.SetEnabled(true)
	m.field = textfield.New(textfield.PainterOpt(fieldPainter{style: s, search: true}), textfield.InputTypeOpt(textfield.TypeSearch),
		textfield.Placeholder("Search looks"), textfield.A11yLabel("Search looks"), textfield.ValueSignal(m.query),
		textfield.OnChange(func(string) { m.find() }))
	m.AddChild(m.field)
	m.foot = s.text("", 11).Color(s.color("onSurface").WithAlpha(.7)).MaxLines(2).Ellipsis().ContentSignal(m.doc)
	m.AddChild(m.foot)
	m.clear = newSpot(a11y.RoleButton, "Clear the search", "")
	m.clear.act = func() { m.filter(0); m.setQuery("") }

	if p.ed.WriteFile != nil && len(p.items) > 0 && p.items[0].Name == "" {
		m.add = newSpot(a11y.RoleButton, "New look", "Makes a look of what the text has now")
		m.add.act = func() {
			name := formName(m.query.Get())
			p.closeMenu(ctx)
			p.askNew(name)
		}
		for i, label := range []string{"Keep", "Delete"} {
			b := newSpot(a11y.RoleButton, label, "")
			b.act = func() { m.answer(i == 1) }
			b.state = func() a11y.State { return a11y.State{Focused: m.yes == (i == 1)} }
			m.sure = append(m.sure, b)
		}
	}

	names := []string{allLooks}
	for _, it := range p.items {
		if it.Group != "" && !slices.Contains(names, it.Group) {
			names = append(names, it.Group)
		}
	}
	if len(names) > 2 {
		for i, name := range names {
			g := newSpot(a11y.RoleRadio, name, "Shows only these looks")
			g.group = name
			g.act = func() { m.filter(i) }
			g.state = func() a11y.State {
				st := a11y.State{Checked: a11y.CheckedFalse, Focused: m.inGroups && i == m.group}
				if i == m.group {
					st.Checked = a11y.CheckedTrue
				}
				return st
			}
			m.groups = append(m.groups, g)
		}
	}

	p.menu = m
	m.find()
	if typed == "" {
		m.markItem(p.picked.Get())
	}
	m.center()
	om.PushOverlay(m, func() { p.closeMenu(ctx) })
	ctx.RequestFocus(m.field)
	p.card.SetNeedsRedraw(true)
}

// closeMenu closes the picker, and ends the preview on the canvas.
func (p *lookPanel) closeMenu(ctx widget.Context) {
	m := p.menu
	if m == nil {
		return
	}
	p.menu = nil
	typed := ctx.IsFocused(m.field)
	if om := ctx.OverlayManager(); om != nil {
		om.RemoveOverlay(m)
	}
	if typed {
		ctx.RequestFocus(p.card)
	}
	p.ed.endPreview()
	p.card.SetNeedsRedraw(true)
}

func (m *lookMenu) setQuery(text string) {
	m.query.Set(text)
	m.find()
}

// filter shows only the looks of a group.
func (m *lookMenu) filter(group int) {
	if group != m.group {
		m.group = group
		m.find()
	}
}

// find makes the tiles for the search and the group, and the menu as high as they
// need.
func (m *lookMenu) find() {
	p, query := m.p, strings.TrimSpace(m.query.Get())
	before := -1
	if m.marked >= 0 {
		before = m.tiles[m.marked].item
	}
	m.tiles, m.heads, m.scroll, m.marked, m.ask = nil, nil, 0, -1, -1
	m.tools, m.over = nil, nil
	var items []int // that the search has found
	entries := make([]search.Entry, len(p.items))
	for i, it := range p.items {
		entries[i] = search.Entry{Label: lookName(it), Words: []string{it.Tags, it.Group}}
	}
	for _, i := range search.Find(query, entries) {
		if m.group == 0 || p.items[i].Group == m.groups[m.group].group {
			items = append(items, i)
		}
	}
	m.layoutHead()
	if query == "" && m.group == 0 { //nolint:nestif // the steps belong together
		// Without a filter there are titles: what was used last, then the groups.
		first := []int{}
		if len(items) > 0 && items[0] == 0 && p.items[0].Name == "" {
			first, items = append(first, 0), items[1:]
		}
		for _, name := range p.recent {
			if i := slices.IndexFunc(p.items, func(it Item) bool { return it.Name == name }); i >= 0 {
				first = append(first, i)
			}
		}
		title := ""
		if len(p.recent) > 0 {
			title = recentLooks
		}
		m.addTiles(title, first)
		for len(items) > 0 {
			group := p.items[items[0]].Group
			n := 0
			for n < len(items) && p.items[items[n]].Group == group {
				n++
			}
			m.addTiles(group, items[:n])
			items = items[n:]
		}
	} else {
		m.addTiles("", items)
	}
	m.fit()
	if query != "" && len(m.tiles) > 0 {
		m.mark(0)
	} else {
		m.markItem(before)
	}
	m.center()
	m.SetNeedsRedraw(true)
}

func lookName(it Item) string {
	if it.Name == "" {
		return "None" //nolint:goconst // a label
	}
	return it.Name
}

// width of the menu, and of what is in it.
func (m *lookMenu) width() (all, inner float32) {
	all = max(min(menuWidth, m.ctx.WindowSize().Width-2*menuEdge), 120)
	return all, all - 2*menuPad
}

// layoutHead places the field and the groups, as if the menu began at zero.
func (m *lookMenu) layoutHead() {
	_, inner := m.width()
	x, y := float32(menuPad), float32(menuPad)
	m.top = y + rowHeight + 4 + menuPad
	if len(m.groups) == 0 {
		return
	}
	y = m.top
	for _, g := range m.groups {
		w := chipText + round(render.TextWidth(m.ctx, g.label, 11, false)) + chipEnd
		if x > menuPad && x+w > menuPad+inner {
			x, y = menuPad, y+chipHeight+chipGap
		}
		g.at = geometry.NewRect(x, y, min(w, inner), chipHeight)
		x += w + chipGap
	}
	m.top = y + chipHeight + menuPad
}

// What stands before and after the name of a group.
const (
	chipIcon = 6
	chipText = 25
	chipEnd  = 8
)

// addTiles places the tiles of some items below those that are there.
func (m *lookMenu) addTiles(title string, items []int) {
	if len(items) == 0 {
		return
	}
	_, inner := m.width()
	columns := 2
	if inner < 180 {
		columns = 1
	}
	width := (inner - float32(columns-1)*tileGap) / float32(columns)
	m.tile = round(min(max(width*.42, 46), 68))
	if title != "" {
		m.heads = append(m.heads, menuHead{title, m.nextY()})
	}
	y := m.nextY()
	if title != "" {
		y += headHeight
	}
	for i, item := range items {
		it := m.p.items[item]
		t := newSpot(a11y.RoleListItem, lookName(it), it.Doc)
		t.item = item
		t.act = func() { m.p.choose(m.ctx, item) }
		index := len(m.tiles)
		t.state = func() a11y.State {
			return a11y.State{Selected: item == m.p.picked.Get(), Focused: !m.inGroups && index == m.marked}
		}
		col, row := i%columns, i/columns
		t.at = geometry.NewRect(float32(col)*(width+tileGap), y+float32(row)*(m.tile+tileName+tileGap), width, m.tile+tileName)
		if len(items) == 1 && it.Name == "" { // alone it would leave a hole
			t.at.Max.X = inner
		}
		m.tiles = append(m.tiles, t)
	}
}

// nextY returns where the next tiles begin.
func (m *lookMenu) nextY() float32 {
	if len(m.tiles) == 0 {
		return 0
	}
	return m.tiles[len(m.tiles)-1].at.Max.Y + tileGap
}

// fit places the menu at the picker, as high as its tiles need.
func (m *lookMenu) fit() {
	old := m.Bounds()
	window := m.ctx.WindowSize()
	m.content = float32(emptySpace)
	if m.add != nil {
		m.content += 34
	}
	if len(m.tiles) > 0 {
		m.content = m.tiles[len(m.tiles)-1].at.Max.Y
	}
	width, _ := m.width()
	height := m.top + m.content + menuPad + footHeight
	if len(m.tiles) == 0 {
		height -= footHeight
	}
	a := m.anchor
	below, above := window.Height-menuEdge-a.Max.Y-4, a.Min.Y-4-menuEdge
	if old.IsEmpty() { // it stays on its side while it is open
		m.above = below < min(height, 360) && above > below
	}
	space := below
	if m.above {
		space = above
	}
	height = min(height, menuHeight, max(space, min(260, window.Height-2*menuEdge)))
	// It goes to the side that has more room, so that the panel stays in view.
	x := a.Max.X - width
	if a.Center().X < window.Width/2 {
		x = a.Min.X
	}
	x = max(menuEdge, min(x, window.Width-menuEdge-width))
	y := a.Max.Y + 4
	if m.above {
		y = a.Min.Y - 4 - height
	}
	y = max(menuEdge, min(y, window.Height-menuEdge-height))
	b := geometry.NewRect(round(x), round(y), width, height)
	if b != old {
		if !old.IsEmpty() {
			m.ctx.InvalidateRect(old)
		}
		m.SetBounds(b)
		m.MarkNeedsLayout()
	}
	m.placeParts()
}

// view returns where the tiles show.
func (m *lookMenu) view() geometry.Rect {
	b := m.Bounds()
	bottom := b.Max.Y - footHeight
	if len(m.tiles) == 0 {
		bottom = b.Max.Y - menuPad
	}
	top := b.Min.Y + m.top
	return geometry.Rect{Min: geometry.Pt(b.Min.X, top), Max: geometry.Pt(b.Max.X, max(top, bottom))}
}

// placeParts moves everything to where the menu and the scrolling have it.
func (m *lookMenu) placeParts() {
	b, view := m.Bounds(), m.view()
	field := geometry.NewRect(b.Min.X+menuPad, b.Min.Y+menuPad, b.Width()-2*menuPad, rowHeight+4)
	if m.add != nil && len(m.tiles) > 0 {
		at := field
		at.Min.X = field.Max.X - newWidth
		if field.Width() < 240 { // only the icon
			at.Min.X = field.Max.X - field.Height()
		}
		m.add.place(at)
		field.Max.X = at.Min.X - 6
	}
	m.field.SetBounds(field)
	m.foot.SetBounds(geometry.Rect{Min: geometry.Pt(b.Min.X+menuPad+2, b.Max.Y-footHeight+9), Max: geometry.Pt(b.Max.X-menuPad, b.Max.Y-6)})
	if m.ask >= 0 {
		const wide, gap = 62, 6
		x, y := b.Max.X-menuPad-2*wide-gap, b.Max.Y-footHeight+11
		for i, s := range m.sure {
			s.place(geometry.NewRect(x+float32(i)*(wide+gap), y, wide, 26))
		}
		foot := m.foot.Bounds()
		foot.Max.X = x - 8
		m.foot.SetBounds(foot)
	}
	for _, g := range m.groups {
		g.place(g.at.Translate(b.Min))
	}
	for _, t := range m.tiles {
		t.place(t.at.Translate(geometry.Pt(b.Min.X+menuPad, view.Min.Y-m.scroll)))
	}
	m.clear.place(geometry.NewRect(round(b.Center().X-66), view.Min.Y+104, 132, 28))
	if len(m.tiles) == 0 && m.add != nil {
		w := min(b.Width()-2*menuPad, 220)
		m.add.place(geometry.NewRect(round(b.Center().X-w/2), view.Min.Y+104, w, 28))
		m.clear.place(m.clear.Bounds().Translate(geometry.Pt(0, 34)))
	}
	if m.marked >= 0 {
		pic := m.tiles[m.marked].Bounds()
		x := pic.Max.X - 4 - float32(len(m.tools))*toolTile
		for i, t := range m.tools {
			t.place(geometry.NewRect(x+float32(i)*toolTile, pic.Min.Y+4, toolTile, toolTile))
		}
	}
}

const (
	newWidth = 90 // of the button for a new look
	toolTile = 24 // the size of a tool on a tile
)

// newLabel names the button for a new look, with what was searched for.
func (m *lookMenu) newLabel() string {
	if len(m.tiles) == 0 {
		if name := formName(m.query.Get()); name != "" && m.p.ed.checkFormName(name) == nil {
			return "New look " + name
		}
	}
	return "New look"
}

// showTools gives the marked tile its tools.
func (m *lookMenu) showTools() {
	m.tools, m.over = nil, nil
	if m.add == nil || m.marked < 0 {
		return
	}
	p := m.p
	i := m.tiles[m.marked].item
	it := p.items[i]
	if it.Name == "" {
		return
	}
	tool := func(icon, label, hint string, act func()) {
		t := newSpot(a11y.RoleButton, label+" "+it.Name, hint)
		t.icon, t.act = icon, act
		m.tools = append(m.tools, t)
	}
	copies := func() { p.closeMenu(m.ctx); p.askCopy(it.Name) }
	if !it.Form {
		tool("ui-edit", "Customize", "Ctrl+Enter makes a version of your own", copies)
		return
	}
	tool("ui-edit", "Edit", "Ctrl+Enter changes it everywhere", func() {
		p.closeMenu(m.ctx)
		_ = p.ed.editLookOf(it.Name) // Message has the error
	})
	tool("ui-duplicate", "Duplicate", "Ctrl+D makes a copy to change", copies)
	tool("ui-delete", "Delete", "Ctrl+Delete", func() { m.askDelete(i) })
}

// askDelete asks before a look goes, or says what needs it.
func (m *lookMenu) askDelete(item int) {
	name := m.p.items[item].Name
	m.SetNeedsRedraw(true)
	if err := m.p.ed.canDelete(name); err != nil {
		m.doc.Set(err.Error() + ".")
		m.bad = true
		return
	}
	m.ask, m.yes = item, false
	m.doc.Set("Delete " + name + "? Its file goes for good.")
	m.placeParts()
	m.MarkNeedsLayout()
}

// answer deletes the look in question, or keeps it.
func (m *lookMenu) answer(yes bool) {
	item := m.ask
	m.ask = -1
	m.placeParts()
	m.MarkNeedsLayout()
	m.mark(m.marked)
	if !yes || item < 0 {
		return
	}
	// The menu closes with the change, and comes back without the look.
	p, ctx, anchor, query := m.p, m.ctx, m.anchor, m.query.Get()
	err := p.ed.DeleteLook(p.items[item].Name)
	if err == nil && p.menu == nil {
		p.openMenu(ctx, anchor, query)
	}
	if err != nil && p.menu != nil {
		p.menu.doc.Set(mistake(err))
		p.menu.bad = true
	}
}

func (m *lookMenu) scrollTo(y float32) {
	y = max(0, min(y, m.content+menuPad-m.view().Height()))
	if y != m.scroll {
		m.scroll = y
		m.placeParts()
		m.SetNeedsRedraw(true)
	}
}

// center scrolls the marked tile to the middle.
func (m *lookMenu) center() {
	if m.marked >= 0 {
		m.scrollTo(m.tiles[m.marked].at.Center().Y - m.view().Height()/2)
	}
}

// show scrolls as little as shows the marked tile, and the title above it.
func (m *lookMenu) show() {
	if m.marked < 0 {
		return
	}
	r := m.tiles[m.marked].at
	top := r.Min.Y - tileGap
	for _, h := range m.heads {
		if h.y+headHeight == r.Min.Y {
			top = h.y
		}
	}
	m.scrollTo(min(top, max(m.scroll, r.Max.Y+tileGap-m.view().Height())))
}

// markItem marks the first tile of an item, or none.
func (m *lookMenu) markItem(item int) {
	m.mark(slices.IndexFunc(m.tiles, func(t *spot) bool { return t.item == item }))
}

// mark marks a tile, and shows its look on the canvas.
func (m *lookMenu) mark(i int) {
	p := m.p
	if i != m.marked || m.bad || m.ask >= 0 {
		m.marked, m.ask, m.bad = i, -1, false
		m.SetNeedsRedraw(true)
	}
	m.showTools()
	m.placeParts()
	item := -1
	if i >= 0 {
		item = m.tiles[i].item
	}
	said := "Point at a look to see it in the screen."
	if item >= 0 {
		if said = p.items[item].Doc; p.items[item].Name == "" {
			said = "Takes the look away. Other effects stay."
		}
	}
	m.doc.Set(said)
	if item < 0 || item == p.picked.Get() {
		p.ed.endPreview()
	} else if change, err := p.ed.withLook(p.items[item].Name); err == nil {
		p.ed.preview(change)
	}
}

// Layout keeps the place that the menu has taken.
func (m *lookMenu) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	for _, w := range []interface {
		widget.Widget
		Bounds() geometry.Rect
	}{m.field, m.foot} {
		widget.LayoutChild(w, ctx, geometry.Tight(w.Bounds().Size()))
	}
	m.placeParts()
	return c.Constrain(m.Bounds().Size())
}

// Children returns also what only screen readers see as widgets.
func (m *lookMenu) Children() []widget.Widget {
	all := slices.Clone(m.WidgetBase.Children())
	for _, s := range append(slices.Clone(m.groups), m.tiles...) {
		all = append(all, s)
	}
	if len(m.tiles) == 0 {
		all = append(all, m.clear)
	}
	if m.add != nil {
		all = append(all, m.add)
	}
	for _, s := range m.tools {
		all = append(all, s)
	}
	if m.ask >= 0 {
		for _, s := range m.sure {
			all = append(all, s)
		}
	}
	return all
}

// Draw draws the parts that are in view.
func (m *lookMenu) Draw(ctx widget.Context, canvas widget.Canvas) { //nolint:gocyclo,cyclop // one part after the other
	defer widget.UseTextFonts(m.ctx, canvas)()
	s, b, view := m.p.s, m.Bounds(), m.view()
	on := s.color("onSurface")
	canvas.DrawRoundRect(b, s.floating(), 10)
	canvas.StrokeRoundRect(b, on.WithAlpha(.16), 10, 1)
	widget.StampScreenOrigin(m.field, canvas)
	m.field.Draw(ctx, canvas)
	if m.add != nil && len(m.tiles) > 0 {
		m.drawNew(canvas)
	}
	for i, g := range m.groups {
		m.drawGroup(canvas, g, i == m.group, m.inGroups && i == m.group)
	}
	if len(m.tiles) == 0 {
		m.drawEmpty(canvas, view)
		return
	}

	inView := view
	inView.Min.Y -= 3 // for the frame of the first tile
	canvas.PushClip(inView)
	again := false
	for _, h := range m.heads {
		at := geometry.NewRect(b.Min.X+menuPad+2, view.Min.Y+h.y-m.scroll, b.Width(), headHeight-4)
		if at.Max.Y > view.Min.Y && at.Min.Y < view.Max.Y {
			canvas.DrawText(h.text, at, 11, on.WithAlpha(.6), true, widget.TextAlignLeft)
		}
	}
	for i, t := range m.tiles {
		if r := t.Bounds(); r.Max.Y > view.Min.Y && r.Min.Y < view.Max.Y {
			again = m.drawTile(ctx, canvas, t, i == m.marked) || again
		}
	}
	m.drawTools(canvas)
	canvas.PopClip()
	if h := view.Height(); m.content+menuPad > h {
		long := max(24, h*h/(m.content+menuPad))
		y := view.Min.Y + (h-long)*m.scroll/(m.content+menuPad-h)
		canvas.DrawRoundRect(geometry.NewRect(b.Max.X-6, y, 3, long), on.WithAlpha(.3), 1.5)
	}
	canvas.DrawRect(geometry.NewRect(b.Min.X+1, view.Max.Y, b.Width()-2, 1), on.WithAlpha(.1))
	m.foot.Color(on.WithAlpha(.7))
	if m.bad {
		m.foot.Color(warn)
	}
	widget.StampScreenOrigin(m.foot, canvas)
	m.foot.Draw(ctx, canvas)
	if m.ask >= 0 {
		for i, a := range m.sure {
			b, color := a.Bounds(), on
			if i == 1 {
				color = warn
			}
			canvas.DrawRoundRect(b, color.WithAlpha(.14), 6)
			if m.yes == (i == 1) {
				canvas.StrokeRoundRect(b.Expand(-.75), color, 6, 1.5)
			}
			canvas.DrawText(a.label, b, rowFont, color, i == 1, widget.TextAlignCenter)
		}
	}
	if again {
		m.SetNeedsRedraw(true)
		if sched, ok := ctx.(widget.AnimationScheduler); ok {
			sched.ScheduleAnimationFrame()
		}
	}
}

// drawNew draws the button for a new look.
func (m *lookMenu) drawNew(canvas widget.Canvas) {
	b, accent := m.add.Bounds(), m.p.s.accent()
	back := accent.WithAlpha(.18)
	if m.over == m.add {
		back = accent.WithAlpha(.3)
	}
	canvas.DrawRoundRect(b, back, 6)
	if b.Width() < newWidth {
		named("ui-plus").paint(canvas, b, 14, accent, accent)
		return
	}
	label := m.newLabel()
	long := round(render.TextWidth(m.ctx, label, rowFont, false))
	x := round(max(b.Min.X+6, b.Center().X-(long+18)/2))
	named("ui-plus").paint(canvas, geometry.NewRect(x, b.Min.Y, 14, b.Height()), 14, accent, accent)
	canvas.PushClip(b)
	canvas.DrawText(label, geometry.Rect{Min: geometry.Pt(x+18, b.Min.Y), Max: b.Max}, rowFont, accent, false, widget.TextAlignLeft)
	canvas.PopClip()
}

// drawTools draws what can be done with the marked tile.
func (m *lookMenu) drawTools(canvas widget.Canvas) {
	if len(m.tools) == 0 {
		return
	}
	on := m.p.s.color("onSurface")
	b := m.tools[0].Bounds().Union(m.tools[len(m.tools)-1].Bounds())
	canvas.DrawRoundRect(b, m.p.s.floating(), 6)
	canvas.StrokeRoundRect(b.Expand(-.5), on.WithAlpha(.2), 6, 1)
	for _, t := range m.tools {
		color := on.WithAlpha(.75)
		if t == m.over {
			canvas.DrawRoundRect(t.Bounds().Expand(-2), on.WithAlpha(.14), 4)
			color = on
		}
		named(t.icon).paint(canvas, t.Bounds(), 14, color, color)
	}
}

func (m *lookMenu) drawGroup(canvas widget.Canvas, g *spot, chosen, focused bool) {
	s, b := m.p.s, g.Bounds()
	on, accent := s.color("onSurface"), s.accent()
	color, back := on.WithAlpha(.7), on.WithAlpha(.06)
	if chosen {
		color, back = accent, accent.WithAlpha(.18)
	}
	canvas.DrawRoundRect(b, back, chipHeight/2)
	if focused {
		canvas.StrokeRoundRect(b.Expand(-.75), accent, chipHeight/2, 1.5)
	}
	icon := named("group-All")
	if g.group != allLooks {
		icon = groupIcon(g.group)
	}
	icon.paint(canvas, geometry.NewRect(b.Min.X+chipIcon, b.Min.Y, 14, b.Height()), 14, color, color)
	canvas.DrawText(g.label, geometry.Rect{Min: geometry.Pt(b.Min.X+chipText, b.Min.Y), Max: b.Max}, 11, color, false, widget.TextAlignLeft)
}

// drawTile draws a look with its name. It returns whether it moves.
func (m *lookMenu) drawTile(ctx widget.Context, canvas widget.Canvas, t *spot, marked bool) bool {
	p, b := m.p, t.Bounds()
	on, accent := p.s.color("onSurface"), p.s.accent()
	it, chosen := p.items[t.item], t.item == p.picked.Get()
	r := geometry.NewRect(b.Min.X, b.Min.Y, b.Width(), m.tile)
	pic := picture{bounds: r, key: "look " + it.Name, moves: marked}
	if it.Name != "" {
		pic.look = func() *screen.Node {
			if f, err := screen.Parse("", it.Text); err == nil {
				return f.Root
			}
			return nil
		}
	}
	again, animated := p.previews.draw(ctx, canvas, pic)
	canvas.StrokeRoundRect(r.Expand(-.5), on.WithAlpha(.12), previewRadius, 1)
	name := on.WithAlpha(.8)
	if marked {
		canvas.StrokeRoundRect(r.Expand(1), accent, previewRadius+1, 2)
		name = on
	}
	label := geometry.NewRect(b.Min.X+2, r.Max.Y+2, b.Width()-4, tileName-2)
	if chosen {
		at := geometry.Pt(b.Min.X+8, label.Center().Y)
		canvas.DrawCircle(at, 6, accent)
		check := p.s.floating()
		canvas.DrawLine(at.Add(geometry.Pt(-2.5, .2)), at.Add(geometry.Pt(-.7, 2)), check, 1.5)
		canvas.DrawLine(at.Add(geometry.Pt(-.7, 2)), at.Add(geometry.Pt(2.7, -1.8)), check, 1.5)
		label.Min.X += 17
		name = accent
	}
	if animated {
		named("ui-animated").paint(canvas, geometry.NewRect(label.Max.X-10, label.Min.Y, 9, label.Height()), 8, on.WithAlpha(.5), on)
		label.Max.X -= 14
	}
	canvas.PushClip(label)
	canvas.DrawText(lookName(it), label, rowFont, name, false, widget.TextAlignLeft)
	canvas.PopClip()
	return again
}

// drawEmpty says that there is nothing, and how to go on.
func (m *lookMenu) drawEmpty(canvas widget.Canvas, view geometry.Rect) {
	s := m.p.s
	on, accent := s.color("onSurface"), s.accent()
	line := func(y float32, text string, size float32, color widget.Color, bold bool) {
		canvas.DrawText(text, geometry.NewRect(view.Min.X+menuPad, view.Min.Y+y, view.Width()-2*menuPad, 18), size, color, bold, widget.TextAlignCenter)
	}
	named("ui-search").paint(canvas, geometry.NewRect(view.Min.X, view.Min.Y+8, view.Width(), 28), 26, on.WithAlpha(.3), on)
	said := "Nothing like that here"
	if m.group > 0 {
		said = "Nothing like that in " + m.groups[m.group].label
	}
	line(46, said, 13, on, true)
	line(68, "Try a mood, such as night, royal or sweet.", 11, on.WithAlpha(.6), false)
	b := m.clear.Bounds()
	if m.add == nil {
		canvas.DrawRoundRect(b, accent.WithAlpha(.18), 6)
	} else {
		m.drawNew(canvas)
	}
	canvas.DrawText(m.clear.label, b, rowFont, accent, false, widget.TextAlignCenter)
}

// Event moves the mark, chooses, and gives the rest to the field.
func (m *lookMenu) Event(ctx widget.Context, e event.Event) bool {
	switch e := e.(type) {
	case *event.KeyEvent:
		return m.key(ctx, e)
	case *event.MouseEvent:
		return m.mouse(ctx, e)
	case *event.WheelEvent:
		if !m.Bounds().Contains(e.Position) {
			return false
		}
		m.scrollTo(m.scroll - e.Delta.Y*(m.tile+tileName+tileGap)/2)
		return true
	}
	return false
}

func (m *lookMenu) key(ctx widget.Context, e *event.KeyEvent) bool { //nolint:gocyclo,cyclop // one case after the other
	if e.KeyType == event.KeyRelease {
		return false
	}
	if m.field.Composing() {
		return m.field.Event(ctx, e) // Enter and the arrows belong to the input method
	}
	if m.ask >= 0 {
		switch e.Key {
		case event.KeyEnter, event.KeyNumpadEnter, event.KeySpace:
			m.answer(m.yes)
		case event.KeyEscape:
			m.answer(false)
		case event.KeyTab, event.KeyLeft, event.KeyRight:
			m.yes = !m.yes
			m.SetNeedsRedraw(true)
		}
		return true
	}
	if e.Modifiers() == event.ModCtrl {
		if i := map[event.Key]int{event.KeyEnter: 1, event.KeyNumpadEnter: 1, event.KeyD: 2, event.KeyDelete: 3}[e.Key]; i > 0 {
			if i <= len(m.tools) {
				m.tools[i-1].act()
			}
			return true
		}
	}
	switch e.Key {
	case event.KeyEscape:
		return false // closes the menu
	case event.KeyTab:
		m.inGroups = !m.inGroups && len(m.groups) > 0
		m.SetNeedsRedraw(true)
		return true
	}
	if m.inGroups {
		switch e.Key {
		case event.KeyLeft, event.KeyRight, event.KeyHome, event.KeyEnd:
			to := map[event.Key]int{event.KeyLeft: max(m.group-1, 0), event.KeyRight: min(m.group+1, len(m.groups)-1), event.KeyHome: 0, event.KeyEnd: len(m.groups) - 1}
			m.filter(to[e.Key])
			return true
		case event.KeyDown, event.KeyEnter, event.KeyNumpadEnter, event.KeySpace:
			m.inGroups = false
			if m.marked < 0 && len(m.tiles) > 0 {
				m.mark(0)
			}
			m.SetNeedsRedraw(true)
			return true
		}
		m.inGroups = false // the user types
	}
	if plain := e.Modifiers()&^event.ModShift == 0; !plain {
		m.field.Event(ctx, e)
		return true
	}
	switch e.Key {
	case event.KeyDown, event.KeyUp, event.KeyLeft, event.KeyRight, event.KeyPageDown, event.KeyPageUp, event.KeyHome, event.KeyEnd:
		m.move(e.Key)
	case event.KeyEnter, event.KeyNumpadEnter:
		switch {
		case len(m.tiles) == 0 && m.add != nil && m.newLabel() != "New look":
			m.add.act() // named after the search
		case len(m.tiles) == 0:
			m.clear.act()
		case m.marked >= 0:
			m.tiles[m.marked].act()
		}
	default:
		// The key that has opened the menu may still send its space.
		if e.Rune != ' ' || m.field.Text() != "" {
			m.field.Event(ctx, e)
		}
	}
	return true
}

// move marks another tile.
func (m *lookMenu) move(key event.Key) { //nolint:gocyclo,cyclop // one case after the other
	last := len(m.tiles) - 1
	if last < 0 {
		return
	}
	i := m.marked
	switch {
	case key == event.KeyHome, i < 0 && key != event.KeyEnd:
		i = 0
	case key == event.KeyEnd:
		i = last
	case key == event.KeyLeft:
		i = max(0, i-1)
	case key == event.KeyRight:
		i = min(last, i+1)
	default:
		rows := 1
		if key == event.KeyPageDown || key == event.KeyPageUp {
			rows = max(1, int(m.view().Height()/(m.tile+tileName+tileGap))-1)
		}
		by := 1
		if key == event.KeyUp || key == event.KeyPageUp {
			by = -1
		}
		x := m.tiles[i].at.Min.X
		for range rows {
			// The next row begins where the height changes. In it the tile of the
			// same column is the best, or else the last one.
			j := i
			for j >= 0 && j <= last && m.tiles[j].at.Min.Y == m.tiles[i].at.Min.Y {
				j += by
			}
			if j < 0 || j > last {
				break
			}
			y := m.tiles[j].at.Min.Y
			i = j
			for k := j; k >= 0 && k <= last && m.tiles[k].at.Min.Y == y; k += by {
				if m.tiles[k].at.Min.X <= x && (m.tiles[i].at.Min.X > x || m.tiles[k].at.Min.X > m.tiles[i].at.Min.X) {
					i = k
				}
			}
		}
	}
	m.mark(i)
	m.show()
}

func (m *lookMenu) mouse(ctx widget.Context, e *event.MouseEvent) bool {
	at := e.Position
	if !m.Bounds().Contains(at) {
		return false
	}
	if m.field.Bounds().Contains(at) {
		m.field.Event(ctx, e)
		return true
	}
	press := e.MouseType == event.MousePress && e.Button == event.ButtonLeft
	if m.mouseTools(at, press, e.MouseType == event.MouseMove) {
		return true
	}
	for _, g := range m.groups {
		if press && g.Bounds().Contains(at) {
			g.act()
			return true
		}
	}
	if len(m.tiles) == 0 {
		if press && m.clear.Bounds().Contains(at) {
			m.clear.act()
		}
		return true
	}
	if !m.view().Contains(at) {
		return true
	}
	for i, t := range m.tiles {
		if !t.Bounds().Contains(at) {
			continue
		}
		if press {
			t.act()
		} else if e.MouseType == event.MouseMove {
			m.mark(i)
		}
		break
	}
	return true
}

// mouseTools gives the pointer to the buttons that make and change looks.
func (m *lookMenu) mouseTools(at geometry.Point, press, move bool) bool {
	var all []*spot
	if m.ask >= 0 {
		all = m.sure
	} else {
		if m.view().Contains(at) {
			all = m.tools
		}
		if m.add != nil {
			all = append(slices.Clone(all), m.add)
		}
	}
	var over *spot
	if i := slices.IndexFunc(all, func(s *spot) bool { return s.Bounds().Contains(at) }); i >= 0 {
		over = all[i]
	}
	if move && over != m.over && m.ask < 0 {
		if m.over = over; over != nil {
			m.bad = false
			m.doc.Set(over.label + ". " + over.hint + ".")
		} else {
			m.mark(m.marked)
		}
		m.SetNeedsRedraw(true)
	}
	if over != nil && press {
		over.act()
	}
	return over != nil || m.ask >= 0 // the question comes first
}

// AccessibilityRole returns that of a list to choose from.
func (*lookMenu) AccessibilityRole() a11y.Role { return a11y.RoleListBox }

// AccessibilityLabel returns what can be chosen.
func (*lookMenu) AccessibilityLabel() string { return "Looks" } //nolint:goconst // a label

// AccessibilityHint returns what the marked look is.
func (m *lookMenu) AccessibilityHint() string { return m.doc.Get() }

// AccessibilityValue returns the marked look.
func (m *lookMenu) AccessibilityValue() string {
	if m.marked < 0 {
		return ""
	}
	return m.tiles[m.marked].label
}

// AccessibilityState returns nothing.
func (*lookMenu) AccessibilityState() a11y.State { return a11y.State{} }

// AccessibilityActions returns what can be done.
func (*lookMenu) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionSelect, a11y.ActionScrollUp, a11y.ActionScrollDown, a11y.ActionDismiss}
}

var (
	_ widget.Widget   = (*lookMenu)(nil)
	_ a11y.Accessible = (*lookMenu)(nil)
	_ a11y.Accessible = (*spot)(nil)
)

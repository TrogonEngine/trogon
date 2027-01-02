package dropdown

import (
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/search"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// listMenu is the menu of a dropdown with a search field, headings or items
// that the program draws. Others have a [menuWidget].
type listMenu struct {
	widget.WidgetBase

	ctx      widget.Context // the menu was opened with it, and paints in its fonts
	cfg      *config
	style    MenuStyle
	items    []ItemDef
	entries  []search.Entry
	field    *textfield.Widget // nil without a search
	selected int
	pick     func(index int)
	space    float32 // that there is for the height
	above    bool    // whether it stands above the trigger, and keeps its bottom

	rows        []listRow // what the search has found
	height      float32   // of all rows
	scroll      float32
	highlighted int // an item, or -1
	told        int // the item that the program knows of
}

// listRow is an item or a heading.
type listRow struct {
	item      int // -1 is a heading
	heading   string
	y, height float32
}

const (
	listMargin   float32 = 4 // around the rows
	listBarWidth float32 = 3
	listGap      float32 = 2 // between the trigger and the menu
)

func newListMenu(ctx widget.Context, cfg *config, painter Painter, items []ItemDef, selected int, pick func(index int)) *listMenu {
	m := &listMenu{ctx: ctx, cfg: cfg, style: DefaultPainter{}.MenuStyle(), items: items, selected: selected, pick: pick, highlighted: selected, told: selected}
	if p, ok := painter.(MenuStyler); ok {
		m.style = p.MenuStyle()
	}
	if cfg.itemHeight > 0 {
		m.style.ItemHeight = cfg.itemHeight
	}
	m.SetSelf(m)
	m.SetVisible(true)
	m.SetEnabled(true)
	for _, it := range items {
		e := search.Entry{Label: it.DisplayText(), Words: it.Keywords}
		if it.Group != "" {
			e.Words = append(e.Words[:len(e.Words):len(e.Words)], it.Group)
		}
		m.entries = append(m.entries, e)
	}
	if cfg.searchable {
		placeholder := cfg.searchPlaceholder
		if placeholder == "" {
			placeholder = "Search"
		}
		m.field = textfield.New(textfield.PainterOpt(searchPainter{style: m.style}), textfield.InputTypeOpt(textfield.TypeSearch),
			textfield.Placeholder(placeholder), textfield.OnChange(m.search))
		m.AddChild(m.field)
	}
	m.arrange("")
	return m
}

// arrange makes the rows for a search.
func (m *listMenu) arrange(query string) {
	m.rows, m.height = m.rows[:0], 0
	add := func(r listRow) {
		r.y = m.height
		m.height += r.height
		m.rows = append(m.rows, r)
	}
	group := ""
	found := search.Find(query, m.entries)
	for _, i := range found {
		// The best come first in a search, whatever their group.
		if g := m.items[i].Group; strings.TrimSpace(query) == "" && g != group {
			if group = g; g != "" {
				add(listRow{item: -1, heading: g, height: m.style.FontSize * 2})
			}
		}
		add(listRow{item: i, height: m.style.ItemHeight})
	}
}

// search shows what the user looks for, and highlights the best of it.
func (m *listMenu) search(query string) {
	m.arrange(query)
	m.scroll = 0
	m.fit()
	best := -1
	if query == "" {
		best = m.selected
	}
	if best < 0 {
		best = m.next(-1, 1)
	}
	m.highlight(best)
	m.center()
	m.SetNeedsRedraw(true)
}

// fieldHeight is that of the search field with the space around it.
func (m *listMenu) fieldHeight() float32 {
	if m.field == nil {
		return 0
	}
	return float32(int(m.style.FontSize*2.1)) + 2*listMargin
}

// size returns how large the menu is below a trigger of a width, in the space
// that there is.
func (m *listMenu) size(width, space float32) geometry.Size {
	m.space = space
	rows := min(m.height, float32(m.cfg.maxVisibleItems)*m.style.ItemHeight)
	rows = max(rows, m.style.ItemHeight)
	return geometry.Sz(width, min(m.fieldHeight()+rows+2*listMargin, max(space, m.fieldHeight()+2*m.style.ItemHeight)))
}

// fit makes the open menu as tall as what the search has found.
func (m *listMenu) fit() {
	b := m.Bounds()
	size := m.size(b.Width(), m.space)
	if size == b.Size() {
		return
	}
	m.ctx.InvalidateRect(b)
	if m.above {
		b.Min.Y = b.Max.Y - size.Height
	} else {
		b.Max.Y = b.Min.Y + size.Height
	}
	m.SetBounds(b)
	m.placeField()
}

// place sets the bounds, and shows the selected item.
func (m *listMenu) place(b geometry.Rect) {
	m.SetBounds(b)
	m.placeField()
	m.center()
}

func (m *listMenu) placeField() {
	if m.field != nil {
		b := m.Bounds()
		m.field.SetBounds(geometry.NewRect(b.Min.X+listMargin, b.Min.Y+listMargin, b.Width()-2*listMargin, m.fieldHeight()-listMargin))
	}
}

// view returns where the rows show.
func (m *listMenu) view() geometry.Rect {
	b := m.Bounds()
	top := b.Min.Y + m.fieldHeight() + listMargin
	return geometry.Rect{Min: geometry.Pt(b.Min.X, top), Max: geometry.Pt(b.Max.X, max(top, b.Max.Y-listMargin))}
}

func (m *listMenu) scrollTo(y float32) {
	y = max(0, min(y, m.height-m.view().Height()))
	if y != m.scroll {
		m.scroll = y
		m.SetNeedsRedraw(true)
	}
}

// rowOf returns the row of an item, or -1.
func (m *listMenu) rowOf(item int) int {
	for i, r := range m.rows {
		if r.item == item && item >= 0 {
			return i
		}
	}
	return -1
}

// center scrolls the highlighted item to the middle, as far as that goes.
func (m *listMenu) center() {
	if i := m.rowOf(m.highlighted); i >= 0 {
		m.scrollTo(m.rows[i].y - (m.view().Height()-m.rows[i].height)/2)
	}
}

// show scrolls as little as shows the highlighted item, and the heading above
// it.
func (m *listMenu) show() {
	i := m.rowOf(m.highlighted)
	if i < 0 {
		return
	}
	top, bottom := m.rows[i].y, m.rows[i].y+m.rows[i].height
	if i > 0 && m.rows[i-1].item < 0 {
		top = m.rows[i-1].y
	}
	m.scrollTo(min(top, max(m.scroll, bottom-m.view().Height())))
}

// next returns the nearest item to highlight from a row on, or -1.
func (m *listMenu) next(row, by int) int {
	for i := row + by; i >= 0 && i < len(m.rows); i += by {
		if it := m.rows[i].item; it >= 0 && !m.items[it].Disabled {
			return it
		}
	}
	return -1
}

func (m *listMenu) highlight(item int) {
	if item != m.highlighted {
		m.highlighted = item
		m.SetNeedsRedraw(true)
	}
	if item == m.told {
		return
	}
	m.told = item
	if fn := m.cfg.onHighlight; fn != nil {
		value := ""
		if item >= 0 {
			value = m.items[item].Value
		}
		fn(item, value)
	}
}

// Layout keeps the size that the rows need.
func (m *listMenu) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	if m.field != nil {
		widget.LayoutChild(m.field, ctx, geometry.Tight(geometry.Sz(m.Bounds().Width()-2*listMargin, m.fieldHeight()-listMargin)))
		m.placeField()
	}
	return c.Constrain(m.Bounds().Size())
}

// Draw draws the field and the rows in view.
func (m *listMenu) Draw(ctx widget.Context, canvas widget.Canvas) {
	if canvas == nil {
		return
	}
	defer widget.UseTextFonts(m.ctx, canvas)()
	b, s := m.Bounds(), &m.style
	canvas.DrawRoundRect(b, s.Colors.MenuBg, s.Radius)
	if m.field != nil {
		widget.StampScreenOrigin(m.field, canvas)
		m.field.Draw(ctx, canvas)
	}
	view := m.view()
	if len(m.rows) == 0 {
		text := m.cfg.noMatches
		if text == "" {
			text = "Nothing found"
		}
		canvas.DrawText(text, geometry.NewRect(b.Min.X, view.Min.Y, b.Width(), s.ItemHeight), s.FontSize, s.Colors.PlaceholderText, false, widget.TextAlignCenter)
	}
	canvas.PushClip(view)
	animated := false
	for _, r := range m.rows {
		at := geometry.NewRect(b.Min.X+listMargin, view.Min.Y+r.y-m.scroll, b.Width()-2*listMargin, r.height)
		if at.Max.Y <= view.Min.Y || at.Min.Y >= view.Max.Y {
			continue
		}
		if r.item < 0 {
			canvas.DrawText(r.heading, at.Inset(geometry.Insets{Left: s.Padding - listMargin, Right: s.Padding - listMargin}), s.FontSize*.85, s.Colors.PlaceholderText, true, widget.TextAlignLeft)
			continue
		}
		st := ItemPaintState{Bounds: at, Item: m.items[r.item], Index: r.item, Highlighted: r.item == m.highlighted, Selected: r.item == m.selected, Style: *s}
		// The keys need to see one from the other: the highlighted item has
		// both colors behind it, and the chosen one a bar beside it.
		if st.Highlighted {
			canvas.DrawRoundRect(at, s.Colors.ItemHover, s.Radius)
			canvas.DrawRoundRect(at, s.Colors.ItemSelected, s.Radius)
		}
		if st.Selected {
			canvas.DrawRoundRect(geometry.NewRect(at.Min.X, at.Min.Y+at.Height()/4, listBarWidth, at.Height()/2), s.Colors.FocusBorder, listBarWidth/2)
		}
		if m.cfg.paintItem != nil {
			canvas.PushClip(at)
			m.cfg.paintItem(ctx, canvas, &st)
			canvas.PopClip()
		} else {
			paintListItem(canvas, &st)
		}
		animated = animated || st.animated
	}
	canvas.PopClip()
	if h := view.Height(); m.height > h {
		long := max(16, h*h/m.height)
		y := view.Min.Y + (h-long)*m.scroll/(m.height-h)
		canvas.DrawRoundRect(geometry.NewRect(b.Max.X-listBarWidth-1, y, listBarWidth, long), s.Colors.TextColor.WithAlpha(.3), listBarWidth/2)
	}
	canvas.StrokeRoundRect(b, s.Colors.MenuBorder, s.Radius, 1)
	if animated {
		m.SetNeedsRedraw(true)
		if sched, ok := ctx.(widget.AnimationScheduler); ok {
			sched.ScheduleAnimationFrame()
		}
	}
}

func paintListItem(canvas widget.Canvas, st *ItemPaintState) {
	color := st.Style.Colors.TextColor
	if st.Item.Disabled {
		color = st.Style.Colors.ItemDisabled
	}
	pad := st.Style.Padding - listMargin
	canvas.DrawText(st.Item.DisplayText(), st.Bounds.Inset(geometry.Insets{Left: pad, Right: pad}), st.Style.FontSize, color, false, widget.TextAlignLeft)
}

// Event moves the highlight, picks an item, and gives the rest to the field.
func (m *listMenu) Event(ctx widget.Context, e event.Event) bool {
	switch ev := e.(type) {
	case *event.KeyEvent:
		return m.key(ctx, ev)
	case *event.MouseEvent:
		return m.mouse(ctx, ev)
	case *event.WheelEvent:
		if !m.Bounds().Contains(ev.Position) {
			return false
		}
		m.scrollTo(m.scroll - ev.Delta.Y*m.style.ItemHeight)
		return true
	}
	return false
}

// enter chooses the highlighted item, unless e only repeats: the key that has
// opened the menu may still be held.
func (m *listMenu) enter(e *event.KeyEvent) {
	if !e.IsRepeat() {
		m.choose(m.highlighted)
	}
}

func (m *listMenu) key(ctx widget.Context, e *event.KeyEvent) bool { //nolint:cyclop // one case after the other
	if e.KeyType == event.KeyRelease {
		return false
	}
	if m.field != nil && m.field.Composing() {
		return m.field.Event(ctx, e) // Enter and the arrows belong to the input method
	}
	row := m.rowOf(m.highlighted)
	move := func(to int) {
		if to >= 0 {
			m.highlight(to)
			m.show()
		}
	}
	page := func(by int) {
		n := by * max(1, int(m.view().Height()/m.style.ItemHeight)-1)
		to := max(0, min(max(row, 0)+n, len(m.rows)-1))
		if it := m.next(to-by, by); it >= 0 {
			move(it)
		} else {
			move(m.next(to, -by)) // there is none up to the end
		}
	}
	switch e.Key {
	case event.KeyDown:
		move(m.next(row, 1))
	case event.KeyUp:
		if row >= 0 {
			move(m.next(row, -1))
		}
	case event.KeyHome:
		move(m.next(-1, 1))
	case event.KeyEnd:
		move(m.next(len(m.rows), -1))
	case event.KeyPageDown:
		page(1)
	case event.KeyPageUp:
		page(-1)
	case event.KeyEnter, event.KeyNumpadEnter:
		m.enter(e)
	case event.KeyEscape:
		return false // closes the menu
	case event.KeyTab:
		m.pick(-1)
		return false // and goes on to the next widget
	default:
		if m.field == nil {
			if e.Key == event.KeySpace {
				m.enter(e)
				return true
			}
			return false
		}
		// The key that has opened the menu may still send its space.
		if e.Rune != ' ' || m.field.Text() != "" {
			m.field.Event(ctx, e)
		}
	}
	return true
}

func (m *listMenu) choose(item int) {
	if item >= 0 && !m.items[item].Disabled {
		m.pick(item)
	}
}

func (m *listMenu) mouse(ctx widget.Context, e *event.MouseEvent) bool {
	if !m.Bounds().Contains(e.Position) {
		return false
	}
	if m.field != nil && m.field.Bounds().Contains(e.Position) {
		m.field.Event(ctx, e)
		return true
	}
	item := m.itemAt(e.Position)
	switch {
	case item < 0 || m.items[item].Disabled:
	case e.MouseType == event.MouseMove:
		m.highlight(item)
	case e.MouseType == event.MousePress && e.Button == event.ButtonLeft:
		m.pick(item)
	}
	return true
}

// itemAt returns the item at a point, or -1.
func (m *listMenu) itemAt(p geometry.Point) int {
	view := m.view()
	if !view.Contains(p) {
		return -1
	}
	y := p.Y - view.Min.Y + m.scroll
	for _, r := range m.rows {
		if y >= r.y && y < r.y+r.height {
			return r.item
		}
	}
	return -1
}

// AccessibilityRole returns that of a list to choose from.
func (m *listMenu) AccessibilityRole() a11y.Role { return a11y.RoleListBox }

// AccessibilityLabel returns that of the dropdown.
func (m *listMenu) AccessibilityLabel() string { return m.cfg.a11yHint }

// AccessibilityHint returns nothing.
func (m *listMenu) AccessibilityHint() string { return "" }

// AccessibilityValue returns the highlighted item.
func (m *listMenu) AccessibilityValue() string {
	if m.highlighted < 0 {
		return ""
	}
	return m.items[m.highlighted].DisplayText()
}

// AccessibilityState returns whether the highlighted item is the chosen one.
func (m *listMenu) AccessibilityState() a11y.State {
	return a11y.State{Selected: m.highlighted >= 0 && m.highlighted == m.selected}
}

// AccessibilityActions returns what can be done.
func (m *listMenu) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionSelect, a11y.ActionScrollUp, a11y.ActionScrollDown, a11y.ActionDismiss}
}

// searchPainter draws the search field in the colors of the menu.
type searchPainter struct {
	textfield.DefaultPainter
	style MenuStyle
}

func (p searchPainter) ContentPadding() (horizontal, vertical float32) {
	return p.style.FontSize * 2, 2
}
func (p searchPainter) TextFieldFontSize() float32 { return p.style.FontSize }

func (p searchPainter) PaintTextField(canvas widget.Canvas, st *textfield.PaintState) {
	s, c := *st, p.style.Colors
	s.ColorScheme = textfield.TextFieldColorScheme{
		Background: c.TextColor.WithAlpha(.06), Border: c.MenuBorder, FocusBorder: c.MenuBorder, ErrorBorder: c.MenuBorder, TextColor: c.TextColor,
		Placeholder: c.PlaceholderText, CursorColor: c.TextColor, DisabledBg: c.DisabledBg, DisabledFg: c.DisabledFg,
		SelectionBg: c.FocusBorder.WithAlpha(.35), ErrorText: c.TextColor,
	}
	p.DefaultPainter.PaintTextField(canvas, &s)
	if s.DisplayText == "" && s.Focused {
		canvas.DrawText(s.Placeholder, s.ContentRect, s.FontSize, c.PlaceholderText.WithAlpha(c.PlaceholderText.A*.7), false, widget.TextAlignLeft)
	}
	// A magnifying glass.
	r := p.style.FontSize * .32
	at := geometry.Pt(s.Bounds.Min.X+p.style.FontSize, s.Bounds.Center().Y-r*.3)
	canvas.StrokeCircle(at, r, c.ChevronColor, 1.5)
	canvas.DrawLine(at.Add(geometry.Pt(r*.75, r*.75)), at.Add(geometry.Pt(r*1.7, r*1.7)), c.ChevronColor, 1.5)
}

var (
	_ widget.Widget   = (*listMenu)(nil)
	_ a11y.Accessible = (*listMenu)(nil)
)

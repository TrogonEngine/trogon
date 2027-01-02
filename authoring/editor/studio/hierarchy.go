package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"unicode"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/textmatch"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const keyFind = platform.KeyF // with Ctrl

const (
	findH      = 28 // the search field
	indentStep = 12 // of each level below the first
	foldW      = 18 // the arrow of a parent
	markW      = 20 // the eye, and the lock
	wheelRows  = 3  // for each notch of the wheel
	barW       = 8  // the strip that holds the scroll bar
)

// treeState is the hierarchy panel: what is folded, how far it is scrolled
// and what it is filtered by. None of it belongs to the scene.
type treeState struct {
	folded map[uuid.UUID]bool
	top    int     // the first row that shows
	wheel  float32 // part of a row that a fine wheel has turned
	query  string
	typing bool // the search field has the keyboard

	seen   uuid.UUID // the current object at the last paint
	reveal bool      // bring it into sight even if it is the same one
	anchor uuid.UUID // where a range starts

	kept  keptOrder
	press *rowPress
	click rowClick // the last one, for a double click
	// The last paint: the list, its rows and how many fit.
	area  image.Rectangle
	hits  []rowHit
	shown int
	total int
}

type rowHit struct {
	bounds image.Rectangle
	id     uuid.UUID
}

// keptOrder is what sceneOrder found last.
type keptOrder struct {
	scene                 *project.Scene
	play                  *project.Preview
	refreshes, changes    uint64
	order, parents, depth []int
	holds                 []bool
	find                  keptFind
}

// keptFind belongs to one scene order. Keep just one byte per node, even
// for a search that shows the entire scene. Callers may edit their rows.
type keptFind struct {
	query            string
	view             findView
	matches, visible int
	nodes            []nodeMatch
}

// These can change the searchable labels without changing the scene.
type findView struct {
	language int
	reports  int // asset reports can rename meshes
	types    int // registered component types
	flat     bool
}

// A miss records the byte length of a prefix that ruled the node out.
// The high bit marks a visible row, including the parents of hits.
type nodeMatch uint8

const (
	showRow    nodeMatch = 1 << 7
	longPrefix           = showRow - 1 // retest misses at or above this length
)

func (m nodeMatch) visible() bool         { return m&showRow != 0 }
func (m nodeMatch) rejectedAt() nodeMatch { return m &^ showRow }

// A treeRow is a row of the panel. faint marks a parent that shows only
// because the search found something under it.
type treeRow struct {
	index, depth        int
	parent, open, faint bool
}

// treeShown reports whether the hierarchy is in front and takes input.
func (e *studio) treeShown() bool {
	return e.scene != nil && !e.design.on && !e.char.on && !e.componentFields && e.previewDoc == nil && e.surfaceEditor == nil &&
		!e.frameReport.open && e.closing == nil && !e.quitApproved && e.game.host == nil && e.recording == nil && e.accessScope() == ""
}

// treeRows lists the rows from the first to the last, also those that are
// scrolled out of sight. A search opens every parent of what it finds.
func (e *studio) treeRows() []treeRow {
	rows, _ := e.hierarchyRows()
	return rows
}

// hierarchyRows returns the visible rows and the number of direct matches.
// A negative count means the search field is empty.
func (e *studio) hierarchyRows() ([]treeRow, int) {
	order, _ := e.sceneOrder()
	depth, holds := e.tree.kept.depth, e.tree.kept.holds
	if query := strings.TrimSpace(e.tree.query); query != "" {
		f := e.searchOrder(query)
		if f.visible == 0 {
			return []treeRow{}, 0
		}
		rows := make([]treeRow, 0, f.visible)
		for _, i := range order {
			if f.nodes[i].visible() {
				rows = append(rows, treeRow{index: i, depth: depth[i], open: true, faint: f.nodes[i].rejectedAt() != 0})
			}
		}
		return rows, f.matches
	}
	e.tree.kept.find = keptFind{}
	rows := make([]treeRow, 0, len(order))
	closed := -1 // the depth of the folded parent that hides what follows
	for _, i := range order {
		if closed >= 0 && depth[i] > closed {
			continue
		}
		closed = -1
		folded := holds[i] && e.tree.folded[e.nodes[i].id]
		if folded {
			closed = depth[i]
		}
		rows = append(rows, treeRow{index: i, depth: depth[i], parent: holds[i], open: !folded})
	}
	return rows, -1
}

// searchOrder counts direct hits and opens their ancestors. Edits and
// refreshes replace keptOrder. Play reuses the order across moving frames,
// so it always reads the current nodes and components.
func (e *studio) searchOrder(query string) keptFind {
	c := &e.tree.kept
	view := findView{language: e.options().Language, reports: e.out.reports, types: e.store().Types().Len(), flat: e.flat}
	// Dots and underscores in component names are replaced by spaces, so
	// appending text can only lose hits. Backspace preserves all direct
	// hits and only needs to retest misses outside the shared prefix.
	shared := 0
	if e.play == nil && c.find.query != "" && c.find.view == view {
		if query == c.find.query {
			return c.find
		}
		limit := min(len(query), len(c.find.query), int(longPrefix)-1)
		for shared < limit && query[shared] == c.find.query[shared] {
			shared++
		}
	}
	found := e.nodeFinder(query)
	f := keptFind{query: query, view: view, nodes: make([]nodeMatch, len(e.nodes))}
	miss := nodeMatch(min(len(query), int(longPrefix)))
	for _, i := range slices.Backward(c.order) { // children come after their parent
		var rejected nodeMatch
		if shared > 0 {
			rejected = c.find.nodes[i].rejectedAt()
		}
		switch {
		case rejected != 0 && int(rejected) <= shared:
			f.nodes[i] |= rejected
		case (shared == len(query) && rejected == 0) || found(i):
			f.nodes[i] = showRow
			f.matches++
		default:
			f.nodes[i] |= miss
		}
		if f.nodes[i].visible() {
			f.visible++
			if p := c.parents[i]; p >= 0 {
				f.nodes[p] = showRow
			}
		}
	}
	if e.play == nil {
		c.find = f
	}
	return f
}

// plainWords writes a component's name the way people type it.
var plainWords = strings.NewReplacer("_", " ", ".", " ")

// finder returns the test of the search field, or nil while it is empty. It
// matches the name of an object, what it is, and its components.
func (e *studio) finder() func(int) bool {
	return e.nodeFinder(strings.TrimSpace(e.tree.query))
}

func (e *studio) nodeFinder(query string) func(int) bool {
	if query == "" {
		return nil
	}
	query = plainText(query)
	st, word := e.store(), plainWords.Replace(query)
	var kinds []core.ComponentID
	for i := range st.Types().Len() {
		ct := st.Types().At(i)
		switch ct.ID() {
		case world.TransformComponentID, world.ParentComponentID, world.GlobalTransformComponentID, world.EditorInfoComponentID,
			world.NameComponentID, world.SiblingOrderComponentID:
			continue // nearly every object has these
		}
		if strings.Contains(plainWords.Replace(plainText(ct.Name()+" "+e.say(partName(ct.Name())))), word) {
			kinds = append(kinds, ct.ID())
		}
	}
	// Class labels repeat across a scene. Translate and compare each once
	// per search, with a bound for generated instances with unique keys.
	labels := make(map[string]bool)
	return func(i int) bool {
		n := &e.nodes[i]
		if textmatch.Contains(n.name, query, plainText) {
			return true
		}
		kind := e.nodeKind(n)
		hit, known := labels[kind]
		if !known {
			hit = textmatch.Contains(e.both(kind), query, plainText)
			if len(labels) < 64 {
				labels[kind] = hit
			}
		}
		if hit || len(kinds) == 0 {
			return hit
		}
		obj, ok := st.Lookup(n.id)
		return ok && slices.ContainsFunc(kinds, func(c core.ComponentID) bool { return st.Has(obj, c) })
	}
}

// showCurrent unfolds the parents of the current object once it changes, so
// that a click in the view finds its row. It reports whether to scroll there.
func (e *studio) showCurrent() bool {
	t := &e.tree
	id := e.current().id
	if id == t.seen && !t.reveal {
		return false
	}
	if id != t.seen {
		t.anchor = id
	}
	t.seen, t.reveal = id, false
	if e.none() {
		return false
	}
	n := e.current()
	for range e.nodes { // not more, should the parents form a loop
		up := e.holder(n)
		if up == (uuid.UUID{}) {
			break
		}
		delete(t.folded, up)
		var ok bool
		if n, ok = e.find(up); !ok {
			break
		}
	}
	return true
}

// holder is the parent of n in the hierarchy.
func (s *session) holder(n node) uuid.UUID {
	if n.kind != authored && s.graph != nil {
		return s.graph.host
	}
	return n.parent
}

// paintFind draws the search field under the title at y. It returns the y
// where the list starts.
func (e *studio) paintFind(p painter, dock image.Rectangle, y int) int {
	t := &e.tree
	r := image.Rect(dock.Min.X+rowInset, y+6, dock.Max.X-rowInset, y+6+findH)
	if e.play == nil && e.program == nil && e.scene != nil {
		at := image.Rect(r.Max.X-findH, r.Min.Y, r.Max.X, r.Max.Y)
		edge := uint32(theme.Selected)
		if p.over(at) {
			edge = theme.Jade
		}
		p.box(at, 5, theme.Selected, edge)
		p.icon("add", at.Min.X+findH/2, at.Min.Y+findH/2, 16, theme.Jade)
		p.register(at, button{name: "Add object", field: "add/open", shortcut: "Shift+A", tip: "Add an object. Drag a row of the list into the view to say where.", do: func() { e.addMenu(e.addCorner()) }})
		r.Max.X = at.Min.X - 4
	}
	if e.foldable() {
		at := image.Rect(r.Max.X-22, r.Min.Y, r.Max.X, r.Max.Y)
		name, icon := "Fold everything", "chevron-down"
		if e.foldedAll() {
			name, icon = "Unfold everything", "chevron-right"
		}
		p.iconButton(at, icon, 13, button{name: name, field: "tree/foldall", tip: name + ".", do: e.foldAll})
		r.Max.X = at.Min.X - 2
	}
	p.well(r, t.typing)
	mid := (r.Min.Y + r.Max.Y) / 2
	p.icon("search", r.Min.X+14, mid, 13, theme.Quiet)
	in := image.Rect(r.Min.X+27, r.Min.Y, r.Max.X-8, r.Max.Y)
	if t.query != "" {
		clear := image.Rect(r.Max.X-24, r.Min.Y, r.Max.X, r.Max.Y)
		tint := uint32(theme.Quiet)
		if p.over(clear) {
			tint = theme.Bright
		}
		p.icon("close", clear.Min.X+12, mid, 12, tint)
		p.register(clear, button{name: "Clear search", field: "tree/clear", do: e.clearFind})
		r.Max.X, in.Max.X = clear.Min.X, clear.Min.X-2
	}
	label, ink := t.query, uint32(theme.Bright)
	if t.typing {
		label += "|"
		for r := []rune(label); len(r) > 1 && p.own().width(label, theme.Small, false) > in.Dx(); label = string(r) {
			r = r[1:] // the end is what the user types
		}
	} else if label == "" {
		label, ink = "Find by name or type", theme.Quiet
		if p.width(label, theme.Small, false) > in.Dx() {
			label = "Find objects"
		}
	}
	p.named(t.query != "").text(in, label, theme.Small, ink, false)
	p.register(r, button{name: "Find objects", role: "searchbox", value: t.query, editing: t.typing, shortcut: "Ctrl+F", field: "tree/find", do: e.beginFind})
	return r.Max.Y + 6
}

// paintTree draws the list between top and bottom.
func (e *studio) paintTree(p painter, dock image.Rectangle, top, bottom int, rows []treeRow, scroll bool) {
	t := &e.tree
	area := image.Rect(dock.Min.X, top, dock.Max.X, max(top, bottom-8))
	t.area, t.hits = area, t.hits[:0]
	d := e.treeDrag()
	if d != nil { // the last row makes room for the way to the top level
		area.Max.Y = max(top+rowH, area.Max.Y-rowH)
	}
	t.shown, t.total = max(1, area.Dy()/rowH), len(rows)
	if scroll {
		if at := slices.IndexFunc(rows, func(r treeRow) bool { return r.index == e.selected }); at >= 0 {
			t.top = max(at-t.shown+1, min(t.top, at))
		}
	}
	t.top = max(0, min(t.top, t.total-t.shown))
	bad := e.troubled()
	for i, row := range rows[t.top:min(t.total, t.top+t.shown)] {
		y := top + rowH*i
		e.paintTreeRow(p, image.Rect(dock.Min.X+rowInset, y, dock.Max.X-rowInset, y+rowH-2), row, bad)
	}
	e.paintTreeBar(p, area)
	if d != nil {
		e.paintTreeDrag(p, d)
	}
	if t.total > 0 || d != nil {
		return
	}
	title, what := "Nothing here yet", "Choose + above, or right-click the view where you want it."
	if e.flat {
		what = "Add a tile to start the map, then a player and a goal."
	}
	if len(e.nodes) > 0 {
		title, what = "Nothing found", "Try part of a name, or a type such as light, camera or mesh."
	}
	p.text(image.Rect(dock.Min.X+pad, top+4, dock.Max.X-pad, top+26), title, theme.Body, theme.Soft, true)
	p.paragraph(dock.Min.X+pad, dock.Max.X-pad, top+28, what, theme.Quiet, min(3, (bottom-top-28)/17))
}

const prefabInk = 0x7fb4f0

// troubled finds the objects with a problem, and the worst of each.
func (e *studio) troubled() map[uuid.UUID]problem {
	list := e.out.live
	if len(list) == 0 {
		return nil
	}
	out := make(map[uuid.UUID]problem)
	for _, p := range list {
		if len(p.key) < 37 || p.key[36] != '/' {
			continue
		}
		id, err := uuid.Parse(p.key[:36])
		if old, ok := out[id]; err == nil && (!ok || old.warn && !p.warn) {
			out[id] = p
		}
	}
	return out
}

func (e *studio) paintTreeRow(p painter, r image.Rectangle, row treeRow, troubled map[uuid.UUID]problem) {
	n := e.nodes[row.index]
	id, over := n.id, p.over(r)
	selected, marked := row.index == e.selected, e.marked(id)
	e.tree.hits = append(e.tree.hits, rowHit{r, id})
	icon, label, note, tint := n.look(e.flat)
	noteTint := tint
	fg, bold := uint32(theme.Soft), false
	switch {
	case selected:
		p.box(r, 4, theme.Selected, theme.Selected)
		fg, bold = theme.Bright, true
	case marked:
		p.box(r, 4, 0x1d2d2b, 0x1d2d2b)
		fg = theme.Bright
	case over:
		p.box(r, 4, theme.Steel, theme.Steel)
	}
	switch {
	case (n.hidden || row.faint) && !selected:
		const faint = 0x5f666d
		fg, tint, noteTint = faint, faint, faint
	case tint == 0 && (selected || marked):
		tint = theme.Jade
	case tint == 0:
		tint = theme.Quiet
	}
	if noteTint == 0 {
		noteTint = theme.Quiet
		if selected {
			noteTint = theme.Soft
		}
	}

	if ink := n.markInk(); ink != 0 {
		p.fill(image.Rect(r.Min.X, r.Min.Y+4, r.Min.X+3, r.Max.Y-4), ink)
	} else if selected {
		p.fill(image.Rect(r.Min.X, r.Min.Y+5, r.Min.X+3, r.Max.Y-5), theme.Jade)
	}
	if n.prefab && !n.hidden && !row.faint {
		tint = prefabInk
		if !selected {
			fg = prefabInk
		}
		if note == "" {
			note = "Prefab"
		}
	}
	mid := (r.Min.Y + r.Max.Y) / 2
	// Deep levels stop moving right, so that a narrow panel keeps the names.
	x := r.Min.X + min(indentStep*row.depth, r.Dx()/3)
	// Keep depth guides within the same indent cap as the arrows.
	for guide := r.Min.X + foldW/2; guide <= x+foldW/2-indentStep; guide += indentStep {
		p.vline(guide, r.Min.Y-1, r.Max.Y+1, theme.Bevel)
	}
	body := r
	if row.parent {
		fold := image.Rect(r.Min.X, r.Min.Y, x+foldW, r.Max.Y)
		body.Min.X = fold.Max.X
		arrow, verb := "chevron-down", "Fold "
		if !row.open {
			arrow, verb = "chevron-right", "Unfold "
		}
		ink := uint32(theme.Quiet)
		if p.over(fold) {
			ink = theme.Bright
		}
		p.icon(arrow, x+foldW/2, mid, 12, ink)
		p.register(fold, button{name: verb + label, field: "tree/fold/" + id.String(), do: func() { e.fold(id, row.open) }})
	}
	x += foldW

	end := r.Max.X - 8
	if e.canMenu() {
		end = r.Max.X - 2
		clear := true
		mark := func(what, on, off string, set, own bool, do func()) {
			cell := image.Rect(body.Max.X-markW, r.Min.Y, body.Max.X, r.Max.Y)
			body.Max.X = cell.Min.X
			field := "tree/" + strings.ToLower(what) + "/" + id.String()
			if selected || set || over || e.access.focus == field {
				glyph, ink := off, uint32(theme.Quiet)
				if set {
					glyph = on
					if own {
						ink = theme.Soft
					}
				}
				if p.over(cell) {
					ink = theme.Bright
				}
				p.icon(glyph, (cell.Min.X+cell.Max.X)/2, mid, 13, ink)
				end, clear = cell.Min.X, false
			}
			name := what + " " + label
			if set {
				name = map[string]string{"Hide": "Show ", "Lock": "Unlock "}[what] + label
			}
			p.register(cell, button{name: name, field: field, selected: set, do: do})
		}
		mark("Lock", "lock", "lock-open", n.locked, n.ownLock, func() { e.lockObjects(id, !n.locked) })
		mark("Hide", "eye-off", "eye", n.hidden, n.ownHide, func() { e.hideObjects(id, !n.hidden) })
		if clear {
			end = r.Max.X - 8
		}
	}
	if bad, ok := troubled[id]; ok {
		cell := image.Rect(body.Max.X-18, r.Min.Y, body.Max.X, r.Max.Y)
		ink := uint32(theme.Danger)
		if bad.warn {
			ink = theme.Orange
		}
		p.icon("warning", cell.Min.X+9, mid, 13, ink)
		body.Max.X = cell.Min.X
		p.register(cell, button{name: "Problem: " + label, value: bad.text, field: "tree/problem/" + id.String(), tip: bad.text, do: func() { e.openOutput(problemsTab) }})
		end = cell.Min.X - 2
	}
	p.icon(icon, x+8, mid, 14, tint)
	x += 22
	// The name may take the row; the note gives way first.
	name := min(p.own().width(label, theme.Body, bold), end-x)
	if room := image.Rect(x+name+10, r.Min.Y, end, r.Max.Y); room.Dx() >= 24 {
		p.put(room, note, theme.Small, noteTint, false, alignRight)
	}
	p.own().text(image.Rect(x, r.Min.Y, end, r.Max.Y), label, theme.Body, fg, bold)
	p.register(body, button{index: row.index, name: label, value: note, role: "listitem", selected: selected || marked})
}

// paintTreeBar draws the scroll bar of the list. Drag it, or press it to
// turn a page.
func (e *studio) paintTreeBar(p painter, area image.Rectangle) {
	t := &e.tree
	if t.total <= t.shown || area.Dy() < 24 {
		return
	}
	strip := image.Rect(area.Max.X-rowInset+1, area.Min.Y, area.Max.X-rowInset+1+barW-2, area.Max.Y)
	y, h := t.thumb(area)
	ink := uint32(theme.Bevel)
	if d := e.treeBar(); d != nil || p.over(strip) {
		ink = theme.Quiet
	}
	p.box(image.Rect(strip.Min.X+1, y, strip.Max.X-1, y+h), 2, ink, ink)
	p.register(strip, button{name: "Scroll the hierarchy", role: "scrollbar", field: "tree/scroll",
		value: fmt.Sprintf("%d to %d of %d", t.top+1, min(t.total, t.top+t.shown), t.total),
		begin: func(pt image.Point) {
			grip := pt.Y - y
			if grip < 0 || grip >= h {
				grip = h / 2 // the bar jumps under the pointer
			}
			e.drag = &drag{id: e.current().id, bar: &barDrag{area: area, grip: grip}}
			e.dragBar(e.drag.bar, pt)
		},
		do: func() {
			if t.top += t.shown; t.top >= t.total {
				t.top = 0
			}
		}})
}

// thumb is the place and the height of the bar in area.
func (t *treeState) thumb(area image.Rectangle) (y, h int) {
	h = max(20, area.Dy()*t.shown/t.total)
	return area.Min.Y + (area.Dy()-h)*t.top/max(1, t.total-t.shown), h
}

type barDrag struct {
	area image.Rectangle
	grip int // of the pointer, from the top of the bar
}

func (e *studio) treeBar() *barDrag {
	if e.drag == nil {
		return nil
	}
	return e.drag.bar
}

func (e *studio) dragBar(d *barDrag, pt image.Point) {
	t := &e.tree
	if t.total <= t.shown {
		return
	}
	_, h := t.thumb(d.area)
	room := max(1, d.area.Dy()-h)
	at := max(0, min(room, pt.Y-d.grip-d.area.Min.Y))
	e.scrollTo((at*(t.total-t.shown) + room/2) / room)
}

func (e *studio) scrollTo(top int) {
	t := &e.tree
	if top = max(0, min(top, t.total-t.shown)); top != t.top {
		t.top = top
		e.painted = image.Point{}
	}
}

// scrollTree takes a turn of the wheel over the panel.
func (e *studio) scrollTree(pt image.Point, dy float32) bool {
	t := &e.tree
	if !pt.In(t.area) || !e.treeShown() || e.drag != nil && e.drag.tree == nil {
		return false
	}
	t.wheel += dy * wheelRows // the wheel counts down the page
	rows := int(t.wheel)
	t.wheel -= float32(rows)
	e.scrollTo(t.top + rows)
	return true
}

func (e *studio) fold(id uuid.UUID, on bool) {
	t := &e.tree
	if t.folded == nil {
		t.folded = map[uuid.UUID]bool{}
	}
	if on {
		t.folded[id] = true
	} else {
		delete(t.folded, id)
	}
	e.painted = image.Point{}
}

// foldable reports whether anything in the list holds something.
func (e *studio) foldable() bool {
	return slices.ContainsFunc(e.nodes, func(n node) bool { return n.parenting })
}

func (e *studio) foldedAll() bool {
	return !slices.ContainsFunc(e.nodes, func(n node) bool { return n.parenting && !e.tree.folded[n.id] })
}

// foldAll folds everything, or unfolds it if nothing is open.
func (e *studio) foldAll() {
	t, open := &e.tree, e.foldedAll()
	t.folded = map[uuid.UUID]bool{}
	if !open {
		for _, n := range e.nodes {
			if n.parenting {
				t.folded[n.id] = true
			}
		}
	}
	t.top = 0
	e.painted = image.Point{}
}

// nextRow is the object of the row after the current one.
func (e *studio) nextRow() uuid.UUID {
	rows := e.treeRows()
	if len(rows) == 0 {
		return e.current().id
	}
	at := slices.IndexFunc(rows, func(r treeRow) bool { return r.index == e.selected })
	return e.nodes[rows[(at+1)%len(rows)].index].id
}

func (e *studio) beginFind() {
	if !e.treeShown() {
		return
	}
	e.leaveControls()
	e.tree.typing = true
	e.painted = image.Point{}
}

func (e *studio) clearFind() {
	e.tree.query, e.tree.typing, e.tree.reveal = "", false, true
	e.painted = image.Point{}
}

// treeText takes a character for the search field.
func (e *studio) treeText(r rune) bool {
	t := &e.tree
	if !t.typing || !e.treeShown() {
		return false
	}
	if unicode.IsPrint(r) && len([]rune(t.query)) < 64 {
		t.query += string(r)
		t.top = 0
		e.painted = image.Point{}
	}
	return true
}

// treeKey keeps the keys of the search field from the shortcuts of the
// scene. Only Play and Save still work.
func (e *studio) treeKey(key platform.Key, ctrl bool) bool {
	t := &e.tree
	t.press = nil
	if !e.treeShown() {
		t.typing = false
	}
	if !t.typing {
		if ctrl && key == keyFind && e.treeShown() && e.drag == nil && e.conflict == nil {
			e.beginFind()
			return true
		}
		return false
	}
	switch {
	case key == keyPlay || e.conflict != nil:
		t.typing = false
		e.painted = image.Point{}
		return false
	case ctrl && key == platform.KeyS:
		return false
	case ctrl && key == platform.KeyBackspace:
		t.query = ""
	case key == platform.KeyBackspace && t.query != "":
		r := []rune(t.query)
		t.query = string(r[:len(r)-1])
	case key == platform.KeyEscape:
		e.clearFind()
	case key == platform.KeyEnter || key == platform.KeyNumpadEnter || key == platform.KeyTab:
		t.typing = false
		if t.query != "" && !e.foundCurrent() {
			e.stepFound(1)
		}
	case key == platform.KeyDown:
		e.stepFound(1)
	case key == platform.KeyUp:
		e.stepFound(-1)
	}
	e.painted = image.Point{}
	return true
}

func (e *studio) foundCurrent() bool {
	return slices.ContainsFunc(e.treeRows(), func(r treeRow) bool { return r.index == e.selected && !r.faint })
}

// stepFound selects the next or the previous object that the search found.
func (e *studio) stepFound(step int) {
	rows := slices.DeleteFunc(e.treeRows(), func(r treeRow) bool { return r.faint })
	if len(rows) == 0 {
		return
	}
	at := slices.IndexFunc(rows, func(r treeRow) bool { return r.index == e.selected })
	if at < 0 && step < 0 {
		at = 0
	}
	i := rows[(at+step+len(rows))%len(rows)].index
	e.pick(i, false)
	e.tree.anchor = e.nodes[i].id
	e.focusPicked()
	e.remember()
	e.redraw()
}

// sortSiblings applies the order that a scene may give to what stands under
// the same object, or at the top level. New objects come last there.
func (e *studio) sortSiblings(children [][]int) {
	st := e.store()
	if e.play != nil && e.program == nil && e.scene != nil {
		// Play leaves out what only Studio needs, such as this order.
		if doc, ok := world.StoreOf(e.scene.Document.World()); ok {
			st = doc
		}
	}
	var keys []string
	for bucket, list := range children {
		if len(list) < 2 {
			continue
		}
		if keys == nil {
			keys = make([]string, len(e.nodes))
		}
		root := bucket == 0
		ordered := root
		for _, i := range list {
			var key *world.SiblingOrder
			if obj, ok := st.Lookup(e.nodes[i].id); ok {
				key, _ = st.Get(obj, world.SiblingOrderComponentID).(*world.SiblingOrder)
			}
			ordered = ordered || key != nil && key.Key != 0
			keys[i] = document.OrderKey(e.nodes[i].id, key, root)
		}
		if ordered {
			slices.SortStableFunc(list, func(a, b int) int { return strings.Compare(keys[a], keys[b]) })
		}
	}
}

// treeIcon tells apart what the objects of a scene are.
func (n *node) treeIcon() string {
	switch {
	case n.land != nil:
		return "terrain"
	case n.light != nil || n.sun != nil:
		return "light"
	case n.camera:
		return "camera"
	case n.mesh.Mesh != (uuid.UUID{}):
		return "cube"
	case n.walker:
		return "person"
	case n.parenting || n.holds:
		return "group"
	}
	return "selection"
}

package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	theme "github.com/trogonengine/ui/style/studio"
)

// marks reads what the hierarchy shows of an entity besides its name.
func (n *node) marks(st world.Store, obj world.Entity, play bool) {
	n.camera = st.Has(obj, gfx.CameraComponentID)
	if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && !play {
		n.ownHide, n.ownLock, n.label = info.Hidden, info.Locked, info.Label
	}
}

// guard hides and locks what is under a hidden or a locked object. Neither
// holds during Play, where the game decides what shows and moves.
func (s *session) guard() {
	parents := map[uuid.UUID]bool{}
	hides, locks := false, false
	for i := range s.nodes {
		n := &s.nodes[i]
		if up := s.holder(*n); up != (uuid.UUID{}) {
			parents[up] = true
		}
		if s.play == nil {
			n.ownHide = n.ownHide || s.veiled[n.id]
		}
		n.hidden, n.locked = n.ownHide, n.ownLock
		hides, locks = hides || n.hidden, locks || n.locked
	}
	for i := range s.nodes {
		s.nodes[i].parenting = parents[s.nodes[i].id]
	}
	defer s.setApart()
	if !hides && !locks {
		return
	}
	index := make(map[uuid.UUID]int, len(s.nodes))
	for i := range s.nodes {
		index[s.nodes[i].id] = i
	}
	for i := range s.nodes {
		n, at := &s.nodes[i], i
		for range s.nodes { // not more, should the parents form a loop
			up, ok := index[s.holder(s.nodes[at])]
			if !ok {
				break
			}
			at = up
			n.hidden = n.hidden || s.nodes[at].ownHide
			n.locked = n.locked || s.nodes[at].ownLock
		}
	}
}

// veil takes away what a hidden object shows in the viewport.
func (n *node) veil() {
	if n.hidden {
		n.light, n.sun, n.impostor = nil, nil, 0
	}
}

// guarded reports whether a click in the view passes through the object.
func (n *node) guarded() bool { return n.hidden || n.locked }

// clickThrough lists the proxies that the ID pass leaves out: the grid, and
// the locked objects. A hidden one has no mesh there.
func (e *studio) clickThrough() map[uuid.UUID]bool {
	if !slices.ContainsFunc(e.nodes, func(n node) bool { return n.locked }) {
		return e.view.gridIDs
	}
	out := make(map[uuid.UUID]bool, len(e.view.gridIDs))
	for id := range e.view.gridIDs {
		out[id] = true
	}
	for i, id := range e.view.proxies() {
		if i < len(e.nodes) && e.nodes[i].locked {
			out[id] = true
		}
	}
	return out
}

// lockedAmong says which of the objects cannot be moved or deleted.
func (e *studio) lockedAmong(ids []uuid.UUID) error {
	for _, id := range ids {
		if n, ok := e.find(id); ok && n.locked {
			return fmt.Errorf("%s is locked", n.name)
		}
	}
	return nil
}

// deletable is lockedAmong for the selection with everything under it.
func (e *studio) deletable() error {
	if !slices.ContainsFunc(e.nodes, func(n node) bool { return n.locked }) {
		return nil
	}
	ids, _, _, _ := e.withParts(e.selection())
	return e.lockedAmong(ids)
}

// unguard lets a copy of a hidden or a locked object be seen and moved.
func unguard(entities []world.SceneEntity) {
	for i := range entities {
		for j := range entities[i].Components {
			c := &entities[i].Components[j]
			if c.Name == "world.editor_info" {
				c.Fields = slices.DeleteFunc(slices.Clone(c.Fields), func(f world.SceneField) bool { return f.ID == 3 || f.ID == 4 })
			}
		}
	}
}

// together is the selection if id is part of it, or else id alone.
func (e *studio) together(id uuid.UUID) []uuid.UUID {
	if e.marked(id) {
		return e.selection()
	}
	return []uuid.UUID{id}
}

// markedAbove names the object over id that hides or locks it.
func (e *studio) markedAbove(id uuid.UUID, own func(*node) bool) (string, bool) {
	n, ok := e.find(id)
	if !ok || own(&n) {
		return "", false
	}
	for range e.nodes {
		if n, ok = e.find(e.holder(n)); !ok {
			return "", false
		}
		if own(&n) {
			return n.name, true
		}
	}
	return "", false
}

// hideObjects shows or hides an object in the editor, with the selection if
// it is part of it. Games show it in any case. The scene keeps the mark. It
// has no place for it in a prefab or for what a graph places, so those stay
// hidden only until Studio closes.
func (e *studio) hideObjects(id uuid.UUID, on bool) {
	if name, ok := e.markedAbove(id, func(n *node) bool { return n.ownHide }); ok && !on {
		e.fail(fmt.Errorf("hidden with %s: show that one first", name))
		return
	}
	ids := e.together(id)
	var kept []uuid.UUID
	for _, id := range ids {
		if n, ok := e.find(id); ok && n.key == "" && !e.scene.Document.IsInstance(id) {
			kept = append(kept, id)
		}
	}
	label, note := "Hide", "Hidden in the editor    /    Games still show "
	if !on {
		label, note = "Show", "Shown"
	} else if len(ids) == 1 {
		note += "it"
	} else {
		note += "them"
	}
	if err := e.setMark(label, kept, 4, on); err != nil {
		e.fail(err)
		return
	}
	for _, id := range ids {
		if slices.Contains(kept, id) {
			continue
		}
		if e.veiled == nil {
			e.veiled = map[uuid.UUID]bool{}
		}
		e.veiled[id] = on
	}
	e.marksChanged(note)
}

// lockObjects protects an object from clicks, moves and deletion.
func (e *studio) lockObjects(id uuid.UUID, on bool) {
	if name, ok := e.markedAbove(id, func(n *node) bool { return n.ownLock }); ok && !on {
		e.fail(fmt.Errorf("locked with %s: unlock that one first", name))
		return
	}
	ids := e.together(id)
	for _, id := range ids {
		if n, ok := e.find(id); !ok || n.key != "" {
			e.fail(errors.New("the graph places this object: change the graph instead"))
			return
		} else if e.scene.Document.IsInstance(id) {
			e.fail(errors.New("this object belongs to a prefab"))
			return
		}
	}
	label, note := "Lock", "Locked    /    Select it here in the hierarchy"
	if !on {
		label, note = "Unlock", "Unlocked"
	}
	if err := e.setMark(label, ids, 3, on); err != nil {
		e.fail(err)
		return
	}
	e.marksChanged(note)
}

func (e *studio) marksChanged(note string) {
	e.status = note
	e.refresh(e.current().id)
	e.remember()
	e.redraw()
}

// setMark writes a flag of world.editor_info, as one undo step.
func (e *studio) setMark(label string, ids []uuid.UUID, field core.FieldID, on bool) error {
	return e.setInfo(label, ids, field, core.BoolValue(on))
}

// setInfo writes a field of world.editor_info, as one undo step.
func (e *studio) setInfo(label string, ids []uuid.UUID, field core.FieldID, value core.Value) error {
	if len(ids) == 0 {
		return nil
	}
	doc, st := e.scene.Document, e.store()
	var cmds []core.Command
	for _, id := range ids {
		if obj, ok := st.Lookup(id); ok && st.Has(obj, world.EditorInfoComponentID) {
			cmds = append(cmds, core.SetField(id, world.EditorInfoComponentID, field, value))
		}
	}
	if len(cmds) == len(ids) {
		return doc.Edit(label, cmds...)
	}
	entities, err := doc.Capture(ids)
	if err != nil {
		return err
	}
	for i := range entities {
		parts := &entities[i].Components
		if !slices.ContainsFunc(*parts, func(c world.SceneComponent) bool { return c.Name == "world.editor_info" }) {
			*parts = append(*parts, world.SceneComponent{Name: "world.editor_info"})
		}
		entityEdit{parts}.set("world.editor_info", field, value)
	}
	return doc.Replace(label, ids, entities)
}

// A rowPress is a press on a row, which may become a drag. A press on one of
// several selected rows leaves them selected until it turns out to be a click.
type rowPress struct {
	id    uuid.UUID
	at    image.Point
	alone bool // select only this one on release
	twice bool // go to it on release
}

type rowClick struct {
	id uuid.UUID
	at time.Time
}

// pressRow takes a press on a row. Shift selects from the last row that was
// picked to this one, and with Ctrl adds them.
func (e *studio) pressRow(b button, pt image.Point, ctrl bool) bool {
	t := &e.tree
	t.press = nil
	last := t.click
	t.click = rowClick{}
	if b.role != "listitem" || b.field != "" || b.do != nil || b.key != 0 || b.disabled || b.extend != nil || e.conflict != nil || !e.treeShown() || e.logicCanvas() ||
		b.index < 0 || b.index >= len(e.nodes) {
		return false
	}
	if e.pointNode(b.index) {
		return true
	}
	id := e.nodes[b.index].id
	if e.access.shift {
		e.pickRange(id, ctrl)
		return true
	}
	t.anchor = id
	if ctrl {
		return false
	}
	now := time.Now()
	twice := last.id == id && now.Sub(last.at) < 400*time.Millisecond
	if !twice {
		t.click = rowClick{id, now}
	}
	t.press = &rowPress{id: id, at: pt, alone: e.marked(id), twice: twice}
	return t.press.alone
}

// pickRange selects the visible rows from the anchor to id.
func (e *studio) pickRange(id uuid.UUID, add bool) {
	rows := e.treeRows()
	row := func(id uuid.UUID) int {
		return slices.IndexFunc(rows, func(r treeRow) bool { return e.nodes[r.index].id == id })
	}
	from, to := row(e.tree.anchor), row(id)
	if from < 0 {
		if from = row(e.current().id); from < 0 {
			from = to
		}
		e.tree.anchor = e.nodes[rows[from].index].id
	}
	var ids []uuid.UUID
	if add {
		ids = e.selection()
	}
	for i := min(from, to); i <= max(from, to); i++ {
		// A faint parent only shows where the others are.
		if n := e.nodes[rows[i].index]; (!rows[i].faint || i == to) && !slices.Contains(ids, n.id) {
			ids = append(ids, n.id)
		}
	}
	e.group = ids
	e.refresh(id)
	e.tree.seen = id // it is in sight, and the anchor stays
	e.status = "Selected " + count(len(ids))
	e.remember()
	e.redraw()
}

// releaseRow ends a press on a row that did not become a drag.
func (e *studio) releaseRow() {
	p := e.tree.press
	e.tree.press = nil
	if p == nil || e.drag != nil {
		return
	}
	i := e.at(p.id)
	if i < 0 {
		return
	}
	if p.alone {
		e.pick(i, false)
		e.focusPicked()
		e.remember()
		e.redraw()
	}
	if p.twice {
		e.frame()
		e.redraw()
	}
}

// A treeDrag carries rows to another parent.
type treeDrag struct {
	ids   []uuid.UUID // without those that are under another one
	label string
	at    image.Point
	over  bool      // the pointer is on a place to drop
	into  uuid.UUID // zero for the top level
	err   error
	// The rows go between two others, before this one, or last without it.
	between bool
	before  uuid.UUID
	line    image.Rectangle // where that is, as painted last
}

func (e *studio) treeDrag() *treeDrag {
	if e.drag == nil {
		return nil
	}
	return e.drag.tree
}

// liftRow turns a press on a row into a drag once the pointer moves.
func (e *studio) liftRow(pt image.Point) {
	p := e.tree.press
	if p == nil || e.drag != nil || !e.canMenu() || !e.treeShown() {
		return
	}
	if by := pt.Sub(p.at); by.X*by.X+by.Y*by.Y < 5*5 {
		return
	}
	e.tree.press = nil
	ids := e.topmost(e.together(p.id))
	n, ok := e.find(p.id)
	if !ok || len(ids) == 0 {
		return
	}
	d := &treeDrag{ids: ids, label: strings.TrimLeft(n.name, "~*! ")}
	if len(ids) > 1 {
		d.label = count(len(ids))
	}
	e.drag = &drag{id: e.current().id, tree: d}
}

// topmost leaves out the objects that are under another one of ids.
func (e *studio) topmost(ids []uuid.UUID) []uuid.UUID {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		n, _ := e.find(id)
		for range e.nodes {
			up, ok := e.find(e.holder(n))
			if !ok {
				return false
			}
			if n = up; slices.Contains(ids, n.id) {
				return true
			}
		}
		return false
	})
}

func (e *studio) dragTree(d *treeDrag, pt image.Point) {
	t := &e.tree
	d.at, d.over, d.into, d.err, d.between, d.before = pt, false, uuid.UUID{}, nil, false, uuid.UUID{}
	if pt.In(t.area) {
		// Close to an end of the list, the list moves along.
		switch {
		case pt.Y < t.area.Min.Y+8:
			e.scrollTo(t.top - 1)
		case pt.Y >= t.area.Max.Y-rowH-8 && pt.Y < t.area.Max.Y-rowH:
			e.scrollTo(t.top + 1)
		}
		d.over = true
		for _, h := range t.hits {
			if pt.Y >= h.bounds.Min.Y && pt.Y < h.bounds.Min.Y+rowH {
				d.into = h.id
				e.dropBetween(d, h, pt)
			}
		}
		d.err = e.canHang(d.ids, d.into)
	}
	switch {
	case !d.over:
		e.status = "Drop " + d.label + " on a row of the hierarchy    /    Esc cancels"
	case d.err != nil:
		e.status = strings.ToUpper(d.err.Error()[:1]) + d.err.Error()[1:]
	case d.between:
		e.status = "Put " + d.label + " here in the list    /    Esc cancels"
	case d.into == (uuid.UUID{}):
		e.status = "Move " + d.label + " to the top level    /    Esc cancels"
	default:
		n, _ := e.find(d.into)
		e.status = "Put " + d.label + " under " + n.name + "    /    Esc cancels"
	}
	e.painted = image.Point{}
}

// dropBetween turns a drop at the edge of a row into one before or after it.
func (e *studio) dropBetween(d *treeDrag, h rowHit, pt image.Point) {
	const edge = rowH / 4
	low := pt.Y >= h.bounds.Min.Y+rowH-edge
	if e.finder() != nil || !low && pt.Y >= h.bounds.Min.Y+edge {
		return
	}
	n, ok := e.find(h.id)
	if !ok || n.key != "" {
		return
	}
	order, parents := e.sceneOrder()
	at := e.at(h.id)
	under := func(p int) (out []uuid.UUID) {
		for _, i := range order {
			if parents[i] == p && e.nodes[i].key == "" {
				out = append(out, e.nodes[i].id)
			}
		}
		return out
	}
	// The place after an open parent is before its first child.
	up, before := parents[at], h.id
	list := under(up)
	if low {
		if children := under(at); len(children) > 0 && !e.tree.folded[h.id] {
			up, list, before = at, children, children[0]
		} else {
			before = uuid.UUID{}
			if i := slices.Index(list, h.id); i+1 < len(list) {
				before = list[i+1]
			}
		}
	}
	for slices.Contains(d.ids, before) {
		i := slices.Index(list, before)
		if before = (uuid.UUID{}); i+1 < len(list) {
			before = list[i+1]
		}
	}
	d.between, d.before, d.into = true, before, uuid.UUID{}
	if up >= 0 {
		d.into = e.nodes[up].id
	}
	depth := 0
	for p := up; p >= 0 && depth < 64; p = parents[p] {
		depth++
	}
	y := h.bounds.Min.Y - 2
	if low {
		y += rowH
	}
	d.line = image.Rect(h.bounds.Min.X+min(indentStep*depth, h.bounds.Dx()/3)+foldW, y, h.bounds.Max.X, y+2)
}

// placeRows puts the objects between two rows, as one undo step.
func (e *studio) placeRows(ids []uuid.UUID, into, before uuid.UUID) error {
	if err := e.canHang(ids, into); err != nil {
		return err
	}
	warnings, err := e.scene.Document.Arrange(e.inOrder(ids), into, before)
	if err != nil {
		return err
	}
	e.status = "Changed the order    /    Objects keep their place in the scene"
	if len(warnings) > 0 {
		n, _ := e.find(into)
		e.status = "Changed the order    /    " + n.name + " is stretched, so turning it may bend what is under it"
	}
	delete(e.tree.folded, into)
	e.tree.reveal = true
	return nil
}

// canHang says why the objects cannot go under the object into, or to the
// top level without one.
func (e *studio) canHang(ids []uuid.UUID, into uuid.UUID) error {
	doc := e.scene.Document
	for _, id := range ids {
		n, ok := e.find(id)
		switch {
		case !ok:
			return errors.New("the object is gone")
		case n.key != "":
			return errors.New("the graph places this object: change the graph instead")
		case n.piece != nil:
			return errors.New("the room layout owns this object")
		case doc.IsInstance(id):
			return errors.New("this object belongs to a prefab")
		case n.locked:
			return fmt.Errorf("%s is locked", n.name)
		case n.land != nil:
			return errors.New("the terrain stays at the top level")
		case id == into:
			return errors.New("drop it on another object")
		}
	}
	if into == (uuid.UUID{}) {
		return nil
	}
	n, ok := e.find(into)
	switch {
	case !ok:
		return errors.New("the object is gone")
	case n.key != "":
		return errors.New("the graph places this object: nothing can go under it")
	case n.piece != nil:
		return errors.New("the room layout owns this object: nothing can go under it")
	case doc.IsInstance(into):
		return errors.New("this object belongs to a prefab: nothing can go under it")
	case n.locked:
		return fmt.Errorf("%s is locked", n.name)
	}
	for up := n; ; {
		if up, ok = e.find(e.holder(up)); !ok || up.id == into {
			return nil
		}
		if slices.Contains(ids, up.id) {
			return fmt.Errorf("%s is inside what you drag", n.name)
		}
	}
}

// hang gives the objects another parent, or none, as one undo step. They
// keep their place in the world.
func (e *studio) hang(ids []uuid.UUID, into uuid.UUID) error {
	if err := e.canHang(ids, into); err != nil {
		return err
	}
	before := e.scene.Document.Revision()
	warnings, err := e.scene.Document.Reparent(ids, into)
	if err != nil {
		return err
	}
	what := count(len(ids))
	if len(ids) == 1 {
		n, _ := e.find(ids[0])
		what = n.name
	}
	n, _ := e.find(into)
	switch {
	case e.scene.Document.Revision() == before:
		e.status = what + " is already there"
		if len(ids) > 1 {
			e.status = "They are already there"
		}
	case len(warnings) > 0:
		e.status = "Moved " + what + "    /    " + n.name + " is stretched, so turning it may bend what is under it"
	case into == (uuid.UUID{}):
		e.status = "Moved " + what + " to the top level    /    It keeps its place"
	default:
		e.status = "Put " + what + " under " + n.name + "    /    It keeps its place"
	}
	if len(ids) > 1 {
		e.status = strings.Replace(e.status, "It keeps its", "They keep their", 1)
	}
	delete(e.tree.folded, into)
	e.tree.reveal = true
	return nil
}

func (e *studio) dropTree(d *treeDrag) {
	id := e.current().id
	switch {
	case !d.over:
		e.status = "Nothing moved"
	default:
		var err error
		if d.between {
			err = e.placeRows(d.ids, d.into, d.before)
		} else {
			err = e.hang(d.ids, d.into)
		}
		if err != nil {
			e.fail(err)
		}
	}
	e.refresh(id)
	e.remember()
	e.redraw()
}

// paintTreeDrag shows where the rows would land, and carries their name.
func (e *studio) paintTreeDrag(p painter, d *treeDrag) {
	t := &e.tree
	strip := image.Rect(t.area.Min.X+rowInset, t.area.Max.Y-rowH+2, t.area.Max.X-rowInset, t.area.Max.Y)
	p.box(strip, 4, theme.Coal, theme.Bevel)
	p.put(strip, "Move to the top level", theme.Small, theme.Soft, false, alignMid)
	if d.over {
		ink, target := uint32(theme.Jade), strip
		if d.err != nil {
			ink = theme.Danger
		}
		if d.into != (uuid.UUID{}) {
			target = image.Rectangle{}
			for _, h := range t.hits {
				if h.id == d.into {
					target = h.bounds
				}
			}
		}
		if d.between {
			p.fill(d.line, ink)
		} else if !target.Empty() {
			outline(p.fill, target, ink, 2)
		}
	}
	w := min(200, p.width(d.label, theme.Small, true)+20)
	x := max(4, min(d.at.X+14, p.size.X-w-4))
	y := max(4, min(d.at.Y+12, p.size.Y-28))
	tag := image.Rect(x, y, x+w, y+24)
	p.box(tag, 4, theme.Raised, theme.Bevel)
	p.text(image.Rect(x+10, y, x+w-8, y+24), d.label, theme.Small, theme.Bright, true)
}

// groupKey runs Ctrl+G, or Ctrl+Shift+G to ungroup.
func (e *studio) groupKey() (uuid.UUID, error) {
	if e.access.shift {
		return e.ungroupObjects()
	}
	return e.groupObjects()
}

// groupObjects puts the selection under a new empty parent and selects it.
func (e *studio) groupObjects() (uuid.UUID, error) {
	id := e.current().id
	if err := e.canEditObjects(); err != nil {
		return id, err
	}
	ids := e.topmost(e.selection())
	if len(ids) == 0 {
		return id, errors.New("these objects hold each other")
	}
	if err := e.canHang(ids, uuid.UUID{}); err != nil {
		return id, err
	}
	name := e.freeName("Group")
	group, err := e.scene.Document.Group(name, ids)
	if err != nil {
		return id, err
	}
	e.group = nil
	e.status = "Put " + count(len(ids)) + " in " + name + "    /    Rename it from its menu"
	return group, nil
}

// canUngroup says why the selection is not made of groups.
func (e *studio) canUngroup() error {
	if err := e.canEditObjects(); err != nil {
		return err
	}
	ids := e.selection()
	if err := e.lockedAmong(ids); err != nil {
		return err
	}
	for _, id := range ids {
		if n, _ := e.find(id); !n.parenting && !n.holds {
			return errors.New("select a group first")
		}
		if err := e.scene.Document.CanUngroup(id); err != nil {
			return err
		}
	}
	return nil
}

// ungroupObjects removes the selected groups and selects what was in them.
func (e *studio) ungroupObjects() (uuid.UUID, error) {
	id := e.current().id
	if err := e.canUngroup(); err != nil {
		return id, err
	}
	ids, err := e.scene.Document.Ungroup(e.selection())
	if err != nil {
		return id, err
	}
	e.group = nil
	if len(ids) > 1 {
		e.group = ids
	}
	e.status = "Ungrouped " + count(len(ids))
	if len(ids) == 0 {
		return id, nil
	}
	return ids[len(ids)-1], nil
}

// treeItems are the rows about the hierarchy in the menu of an object.
func (e *studio) treeItems() []popupItem {
	n, ids := e.current(), e.selection()
	run := func(fn func() (uuid.UUID, error)) func() {
		return func() {
			id, err := fn()
			if err != nil {
				e.fail(err)
			}
			e.refresh(id)
		}
	}
	key := "Ctrl+G"
	if e.flat {
		key = "" // it adds a goal there
	}
	items := []popupItem{{action{icon: "group", label: "Group", key: key, off: e.canEditObjects() != nil || e.lockedAmong(ids) != nil}, run(e.groupObjects)}}
	if e.canUngroup() == nil {
		items = append(items, popupItem{action{icon: "hierarchy", label: "Ungroup", key: "Ctrl+Shift+G"}, run(e.ungroupObjects)})
	}
	if n.parent != (uuid.UUID{}) {
		tops := e.topmost(ids)
		items = append(items, popupItem{action{icon: "panel", label: "Move to the top level", off: e.canHang(tops, uuid.UUID{}) != nil}, run(func() (uuid.UUID, error) {
			return n.id, e.hang(tops, uuid.UUID{})
		})})
	}
	hide := popupItem{action{icon: "eye-off", label: "Hide"}, func() { e.hideObjects(n.id, true) }}
	if n.hidden {
		hide = popupItem{action{icon: "eye", label: "Show"}, func() { e.hideObjects(n.id, false) }}
	}
	lock := popupItem{action{icon: "lock", label: "Lock"}, func() { e.lockObjects(n.id, true) }}
	if n.locked {
		lock = popupItem{action{icon: "lock-open", label: "Unlock"}, func() { e.lockObjects(n.id, false) }}
	}
	lock.off = e.scene.Document.IsInstance(n.id)
	return append(items, hide, lock)
}

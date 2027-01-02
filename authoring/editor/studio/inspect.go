package studio

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The inspector shows the selection, or the objects it is locked to. What it
// changes goes into the scene, or into the running copy during Play.

// inspectorLock keeps the inspector on some objects of one scene.
type inspectorLock struct {
	scene *project.Scene
	ids   []uuid.UUID
}

// lockedTo are the objects the inspector is locked to, or none. The lock
// waits while a view shows that has an inspector of its own.
func (e *studio) lockedTo() []uuid.UUID {
	l := &e.parts.lock
	if len(l.ids) == 0 || l.scene != e.scene || e.flat || e.componentFields || e.layout != nil {
		return nil
	}
	for _, id := range l.ids {
		if _, ok := e.find(id); !ok {
			return nil // gone for now: Undo or Stop may bring it back
		}
	}
	return l.ids
}

// subjects are the objects that the inspector shows and changes.
func (e *studio) subjects() []uuid.UUID {
	if ids := e.lockedTo(); ids != nil {
		return slices.Clone(ids)
	}
	return e.selection()
}

// subject is the one of them that was picked last.
func (e *studio) subject() node {
	if ids := e.lockedTo(); ids != nil {
		n, _ := e.find(ids[len(ids)-1])
		return n
	}
	return e.current()
}

func (e *studio) toggleInspectorLock() {
	if e.lockedTo() != nil {
		e.parts.lock = inspectorLock{}
		e.status = "The inspector follows the selection again"
	} else if ids := e.selection(); len(ids) > 0 {
		e.parts.lock = inspectorLock{e.scene, ids}
		e.status = "The inspector stays on " + strings.TrimLeft(e.subject().name, "~*! ") + "    /    Click the lock to let it go"
	}
	e.painted = image.Point{}
}

// canShowFields reports whether the inspector lists the components.
func (e *studio) canShowFields() bool {
	n := e.subject()
	return !e.flat && !e.char.on && !e.design.on && e.conflict == nil && e.recording == nil && n.id != (uuid.UUID{}) && n.key == "" && n.land == nil &&
		e.layout == nil && e.compare.run == nil && !e.panelOpen && e.game.host == nil && e.scene != nil
}

// canOpenFields is the same for the large panel of mesh fields, which works
// on objects of the scene itself.
func (e *studio) canOpenFields() bool {
	return e.editable3D() && e.canShowFields() && !e.scene.Document.IsInstance(e.current().id)
}

// partsFixed says why the objects cannot get or lose components, though
// their values may change.
func (e *studio) partsFixed() error {
	if err := e.partsBlocked(); err != nil {
		return err
	}
	if e.play != nil {
		return errors.New("stop Play to add or remove components")
	}
	for _, id := range e.subjects() {
		if _, err := e.ownObject(id); err != nil {
			return err
		}
	}
	return nil
}

// ownObject finds an object that belongs to the scene itself.
func (e *studio) ownObject(id uuid.UUID) (world.Entity, error) {
	obj, err := e.editableObject(id)
	if err == nil && e.scene.Document.IsInstance(id) {
		err = errors.New("this object belongs to a prefab: change the prefab itself")
	}
	return obj, err
}

// setFields writes values into the scene as one undo step, or into the
// running copy, where they are offered for keeping after Stop.
func (e *studio) setFields(label string, cmds ...core.Command) error {
	if e.play == nil {
		return e.scene.Document.Edit(label, cmds...)
	}
	st := e.play.Store()
	for _, c := range cmds {
		obj, ok := st.Lookup(c.Field.Entity)
		ct, known := st.Types().ByID(c.Field.Component)
		if !ok || !known || !st.Has(obj, c.Field.Component) {
			return errors.New("the game took this object away")
		}
		if err := ct.SetField(st.Get(obj, c.Field.Component), c.Field.Field, c.Value); err != nil {
			return err
		}
		e.notePlay(c.Field.Entity, c.Field.Component, c.Field.Field)
	}
	st.Touch()
	return nil
}

// restorePlay takes a cancelled drag out of the running copy.
func (e *studio) restorePlay(g *fieldGesture) {
	if e.play == nil || g.play != e.play || !g.moved {
		return
	}
	if g.part != nil {
		for id, v := range g.part.old {
			_ = e.setFields("", core.SetField(id, g.part.key.comp, g.part.key.field, v))
		}
	} else if t := g.transform; t != nil {
		for i := range t.roots {
			t.roots[i].from, t.roots[i].to = t.roots[i].to, t.roots[i].from
		}
		_ = t.commit(e, "")
	}
	e.byHand = g.byHand
}

// freshen reads the values under a typed one again: the game may have moved
// the other axes since the click.
func (e *studio) freshen(g *fieldGesture) error {
	if e.play == nil || !g.typing {
		return nil
	}
	if t := g.part; t != nil && t.row == nil {
		now, err := e.newPartEdit(t.key)
		if err != nil {
			return err
		}
		t.old, t.now = now.old, now.now
	} else if g.transform != nil {
		now, err := e.transformObjects(g.ids)
		if err != nil {
			return err
		}
		g.transform = now
		return e.previewField(g, 0)
	}
	return nil
}

// staysInPlay keeps the lists of the inspector open while the game runs, where
// the other menus of the scene are away.
func (e *studio) staysInPlay(m *popup) bool {
	return e.play != nil && m.values && e.partsBlocked() == nil
}

// valuesMenu marks the menu that just opened as one of the inspector.
func (e *studio) valuesMenu() {
	if e.menu != nil {
		e.menu.values = true
	}
}

// handBefore is what was changed by hand before a gesture.
func (e *studio) handBefore() map[core.FieldRef]bool { return maps.Clone(e.byHand) }

// backValue is what a field goes back to: the prefab's value on an
// object from one, else the default. changed reports a value of its own in
// the scene, and fixed one that only the prefab itself can change.
func (e *studio) backValue(id uuid.UUID, ct *world.ComponentType, f *core.FieldSchema, standard core.Value) (back core.Value, prefab, changed, fixed bool) {
	doc := e.scene.Document
	if e.play != nil || !doc.IsInstance(id) {
		return standard, false, false, false
	}
	v, ok := doc.PrefabField(core.FieldRef{Entity: id, Component: ct.ID(), Field: f.ID})
	if !ok || !v.Editable {
		return standard, true, false, true
	}
	if ct.ID() == world.TransformComponentID && f.ID < 3 && e.isPrefabRoot(id) {
		return standard, false, false, false // each copy has a place of its own
	}
	return v.Base, true, v.Overridden, false
}

var errPrefabLink = errors.New("this comes from the prefab: change the prefab itself")

// linkFixed says why a link of the shown objects cannot change in this scene.
func (e *studio) linkFixed(ct *world.ComponentType, f *core.FieldSchema) error {
	for _, id := range e.subjects() {
		if _, _, _, fixed := e.backValue(id, ct, f, core.Value{}); fixed {
			return errPrefabLink
		}
	}
	return nil
}

// goBack puts a field of every object back to its prefab or its default.
func (e *studio) goBack(ct *world.ComponentType, label string, fields ...core.FieldID) {
	defaults := ct.New()
	var cmds []core.Command
	err := e.partsBlocked()
	for _, id := range e.subjects() {
		obj, bad := e.editableObject(id)
		if err = errors.Join(err, bad); err != nil {
			break
		}
		c := e.store().Get(obj, ct.ID())
		if c == nil {
			continue
		}
		for i := range ct.Schema().Fields {
			f := &ct.Schema().Fields[i]
			if !f.Class.Revisioned() || len(fields) > 0 && !slices.Contains(fields, f.ID) {
				continue
			}
			standard, _ := ct.GetField(defaults, f.ID)
			back, prefab, own, fixed := e.backValue(id, ct, f, standard)
			if have, _ := ct.GetField(c, f.ID); !fixed && (prefab && own || have != back) {
				cmds = append(cmds, core.SetField(id, ct.ID(), f.ID, back))
			}
		}
	}
	if err == nil && len(cmds) > 0 {
		err = e.setFields(label, cmds...)
	}
	e.partsDone(label, err)
}

// ownMark is the line at the left edge of a value that differs from the
// prefab.
func (p painter) ownMark(r image.Rectangle) {
	p.fill(image.Rect(r.Min.X, r.Min.Y+2, r.Min.X+2, r.Max.Y-2), theme.Jade)
}

// partSearch is the search field of the inspector.
type partSearch struct {
	open, typing bool
	line         lineEdit
}

func (e *studio) beginPartSearch() {
	s := &e.parts.search
	e.leaveControls()
	s.open, s.typing = true, true
	s.line.all = s.line.text != ""
	e.parts.top = 0
	e.painted = image.Point{}
}

func (e *studio) endPartSearch() {
	e.parts.search = partSearch{}
	e.parts.top = 0
	e.painted = image.Point{}
}

func (e *studio) partWords() []string {
	if !e.parts.search.open {
		return nil
	}
	return strings.Fields(plainText(e.parts.search.line.text))
}

func allWords(want []string, texts ...string) bool {
	have := plainText(strings.Join(texts, " "))
	return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(have, w) })
}

// found reports whether a field shows under the search. The name of the
// component finds all of its fields.
func (e *studio) found(component string, f *core.FieldSchema) bool {
	want := e.partWords()
	return len(want) == 0 || allWords(want, e.both(partName(component)), component, e.both(fieldLabel(component, f)), f.Name)
}

// partSearchKey has every key while the search field is typed in.
func (e *studio) partSearchKey(key platform.Key, ctrl bool) bool {
	s := &e.parts.search
	if s.typing && !e.partsShown() {
		s.typing = false
	}
	if !s.typing {
		return false
	}
	switch {
	case key == keyPlay || ctrl && key == platform.KeyS:
		return false
	case key == platform.KeyEscape:
		e.endPartSearch()
	case key == platform.KeyEnter || key == platform.KeyNumpadEnter || key == platform.KeyTab:
		if s.typing = false; s.line.text == "" {
			s.open = false
		}
	default:
		was := s.line.text
		if _, err := e.lineKey(&s.line, key, ctrl, 60); err != nil {
			e.fail(err)
		}
		if s.line.text != was {
			e.parts.top = 0
		}
	}
	e.painted = image.Point{}
	return true
}

func (e *studio) partSearchText(r rune) bool {
	s := &e.parts.search
	if !s.typing || !e.partsShown() {
		return false
	}
	if err := s.line.insert(string(r), 60); err != nil {
		e.fail(err)
	}
	e.parts.top = 0
	e.painted = image.Point{}
	return true
}

func (e *studio) paintPartSearch(p painter, dock image.Rectangle, y int) int {
	s := &e.parts.search
	if !s.open {
		return y
	}
	r := image.Rect(dock.Min.X+pad, y, dock.Max.X-pad, y+ctlH)
	in := p.well(r, s.typing)
	mid := (r.Min.Y + r.Max.Y) / 2
	p.icon("search", in.Min.X+5, mid, 13, theme.Quiet)
	in.Min.X, in.Max.X = in.Min.X+18, r.Max.X-26
	switch {
	case s.typing && s.line.text == "":
		p.text(in, "|", theme.Small, theme.Bright, false)
		p.text(image.Rect(in.Min.X+6, in.Min.Y, in.Max.X, in.Max.Y), "Find a value", theme.Small, theme.Quiet, false)
	case s.typing:
		p.line(in, &s.line)
	default:
		p.text(in, s.line.text, theme.Small, theme.Bright, false)
	}
	p.iconButton(image.Rect(r.Max.X-25, r.Min.Y+2, r.Max.X-2, r.Max.Y-2), "close", 11, button{name: "Clear the search of values", field: "part/search/clear", do: e.endPartSearch})
	p.register(image.Rect(r.Min.X, r.Min.Y, r.Max.X-26, r.Max.Y), button{name: "Find a value", role: "searchbox", field: "part/search", value: s.line.text, editing: s.typing, do: e.beginPartSearch})
	return y + ctlH + 8
}

// inspectorRows are the lines below the name: the transform, then every
// component.
func (e *studio) inspectorRows(dock image.Rectangle) []partRow {
	want := e.partWords()
	var rows []partRow
	if len(want) == 0 {
		rows = append(rows, e.transformRows(dock)...)
	} else {
		ct, _ := e.store().Types().ByID(world.TransformComponentID)
		s := e.laneState()
		for i := range 3 {
			if e.found(ct.Name(), &ct.Schema().Fields[i]) {
				rows = append(rows, partRow{laneRowH, func(p painter, r image.Rectangle) { e.paintLane(p, r, r.Min.Y, i, s) }})
			}
		}
	}
	for _, ct := range e.sharedParts() {
		section := e.sectionRows(ct)
		if len(want) > 0 && len(section) < 2 && !allWords(want, e.both(partName(ct.Name())), ct.Name()) {
			continue
		}
		rows = append(rows, section...)
	}
	if len(want) == 0 || allWords(want, e.both("Note")) {
		rows = append(rows, e.noteRows(dock)...)
	}
	if len(rows) == 0 {
		rows = append(rows, partRow{30, func(p painter, r image.Rectangle) {
			p.text(image.Rect(r.Min.X+pad, r.Min.Y, r.Max.X-pad, r.Max.Y), "No value with this name", theme.Small, theme.Quiet, false)
		}})
	}
	return rows
}

// paintInspectorTools draws the buttons at the end of the panel's heading
// and returns where they start.
func (e *studio) paintInspectorTools(p painter, dock image.Rectangle, right int) int {
	at := func() image.Rectangle {
		r := image.Rect(right-26, dock.Min.Y+7, right, dock.Min.Y+headH-7)
		right -= 28
		return r
	}
	p.iconButton(at(), "search", 14, button{name: "Find a value", field: "inspector/search", selected: e.parts.search.open, tip: "Find a value\nShows only the values and components with this name.", do: func() {
		if e.parts.search.open {
			e.endPartSearch()
		} else {
			e.beginPartSearch()
		}
	}})
	if e.flat {
		return right
	}
	icon, name, tip := "lock-open", "Lock the inspector", "Keeps this object here while you select others."
	on := e.lockedTo() != nil
	if on {
		icon, name, tip = "lock", "Unlock the inspector", "Shows what is selected again."
	}
	r := at()
	if on {
		p.box(r, 4, theme.Selected, theme.Selected)
	}
	p.iconButton(r, icon, 14, button{name: name, field: "inspector/lock", selected: on, tip: name + "\n" + tip, do: e.toggleInspectorLock})
	return right
}

// leading are the components that people look for first. They come above the
// others, in this order.
var leading = []string{"gfx.mesh_instance", "gfx.light", "gfx.sun", "gfx.camera", "gfx.lens", "gfx.fog", "gfx.decal", "characters.character",
	"physics.collider", "physics.body", "physics.character", "physics.joint"}

func partRank(name string) int {
	if i := slices.Index(leading, name); i >= 0 {
		return i
	}
	return len(leading)
}

// orderParts sorts components as the inspector lists them: what the user
// keeps on top, the usual ones, then the rest by their IDs.
func (e *studio) orderParts(list []*world.ComponentType) {
	rank := func(ct *world.ComponentType) int {
		if i := slices.Index(e.parts.first, ct.ID()); i >= 0 {
			return i - len(e.parts.first)
		}
		return partRank(ct.Name())
	}
	slices.SortStableFunc(list, func(a, b *world.ComponentType) int { return rank(a) - rank(b) })
}

// keepOnTop pins a component above the others on every object, or lets it go.
func (e *studio) keepOnTop(ct *world.ComponentType) {
	name := partName(ct.Name())
	if i := slices.Index(e.parts.first, ct.ID()); i >= 0 {
		e.parts.first = slices.Delete(e.parts.first, i, i+1)
		e.status = name + " is back in its usual place"
	} else {
		e.parts.first = slices.Insert(e.parts.first, 0, ct.ID())
		e.status = fmt.Sprintf("%s stays on top of every object", name)
	}
	e.showPart(ct)
	e.painted = image.Point{}
}

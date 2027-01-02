package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// partList is the inspector's list of components: which are folded, and the
// first row in sight. The rows are laid out at each paint.
type partList struct {
	folded map[core.ComponentID]bool
	groups map[string]bool
	top    int
	last   int // the greatest top that still fills the panel
	r      image.Rectangle
	shown  []uuid.UUID // whose components they are
	clip   *partClip   // what Copy in a component's menu took
	lock   inspectorLock
	search partSearch
	first  []core.ComponentID // what the user keeps on top
	joined bool               // the three numbers of a scale change together

	colours  [][3]float32 // the last ones that were chosen
	pictures *assetPanel  // of the files in a list, see listThumbs
	shapes   map[uuid.UUID]*image.RGBA
}

// partRow is one line of the list. Rows are never cut: one that does not fit
// waits for the list to scroll.
type partRow struct {
	h     int
	paint func(p painter, r image.Rectangle)
}

const fieldH = 30 // a value in the list

func quatOf(q [4]float32) mgl32.Quat { return mgl32.Quat{W: q[3], V: vec{q[0], q[1], q[2]}} }

// hiddenPart names the components with a place of their own in Studio, or
// that only the engine writes.
func hiddenPart(name string) bool {
	return strings.HasPrefix(name, "world.") || name == noteName
}

// editable reports whether a scene file holds any field of the component.
// One without fields is a mark, which an object has or has not.
func editablePart(ct *world.ComponentType) bool {
	fields := ct.Schema().Fields
	return len(fields) == 0 || slices.ContainsFunc(fields, func(f core.FieldSchema) bool { return f.Class.Revisioned() })
}

// sharedParts are the components that all selected objects have, in the
// order of their IDs.
func (e *studio) sharedParts() []*world.ComponentType {
	st := e.store()
	objects := e.selectedObjects()
	var out []*world.ComponentType
	if len(objects) == 0 {
		return nil
	}
	for i := range st.Types().Len() {
		ct := st.Types().At(i)
		if hiddenPart(ct.Name()) || !editablePart(ct) ||
			slices.ContainsFunc(objects, func(o world.Entity) bool { return !st.Has(o, ct.ID()) }) {
			continue
		}
		out = append(out, ct)
	}
	e.orderParts(out)
	return out
}

func (e *studio) selectedObjects() []world.Entity {
	var out []world.Entity
	for _, id := range e.subjects() {
		obj, ok := e.store().Lookup(id)
		if !ok {
			return nil
		}
		out = append(out, obj)
	}
	return out
}

// goneInPlay reports whether the running copy lost an object that the
// inspector shows. The list of objects follows a little later.
func (e *studio) goneInPlay() bool {
	if e.play == nil {
		return false
	}
	st := e.store()
	return slices.ContainsFunc(append(e.subjects(), e.subject().id), func(id uuid.UUID) bool { _, ok := st.Lookup(id); return !ok && id != (uuid.UUID{}) })
}

// partState is what the selection holds in one field.
type partState struct {
	value    core.Value // of the object picked last
	mixed    bool
	lanes    [4]bool // which numbers of a vector differ
	changed  bool    // from the default, or on a prefab's object from the prefab, on any object
	prefab   bool    // changed from the prefab
	standard core.Value
}

func (e *studio) partState(ct *world.ComponentType, f *core.FieldSchema, defaults any) partState {
	st := e.store()
	var s partState
	s.standard, _ = ct.GetField(defaults, f.ID)
	read := func(id uuid.UUID) core.Value {
		if g := e.componentGesture(); g != nil && g.part != nil && g.part.key.comp == ct.ID() && g.part.key.field == f.ID && g.part.key.item == 0 {
			if v, ok := g.part.now[id]; ok {
				return v
			}
		}
		obj, _ := st.Lookup(id)
		v, _ := ct.GetField(st.Get(obj, ct.ID()), f.ID)
		return v
	}
	s.value = read(e.subject().id)
	for _, id := range e.subjects() {
		v := read(id)
		back, prefab, own, _ := e.backValue(id, ct, f, s.standard)
		s.prefab = s.prefab || own
		s.changed = s.changed || own || !prefab && v != back
		if v == s.value {
			continue
		}
		s.mixed = true
		for lane := range partLanes(f.Kind) {
			s.lanes[lane] = s.lanes[lane] || partLane(v, lane) != partLane(s.value, lane)
		}
	}
	return s
}

// partLanes is how many numbers a value shows, or 0 if it is no vector.
func partLanes(k core.ValueKind) int {
	switch k {
	case core.KindVec2:
		return 2
	case core.KindVec3, core.KindQuat:
		return 3
	case core.KindVec4:
		return 4
	}
	return 0
}

// partID is the control of a value: part/gfx.light/range, with #2 for the
// second item of a list and .x for an axis.
func partID(component string, f *core.FieldSchema, k partKey) string {
	id := "part/" + component + "/" + f.Name
	if k.item > 0 {
		id += fmt.Sprintf("#%d", k.item)
	}
	kind := f.Kind
	if k.item > 0 {
		kind = f.Element
	}
	if partLanes(kind) > 0 && !f.Colour {
		id += "." + "xyzw"[k.lane:k.lane+1]
	}
	return id
}

// paintParts draws the whole inspector of a 3D object below its name: the
// transform, then every component, in one list that scrolls.
func (e *studio) paintParts(p painter, dock image.Rectangle, y int) {
	l := &e.parts
	y = e.paintPartSearch(p, dock, y)
	ids := e.subjects()
	if !slices.Equal(l.shown, ids) {
		l.shown, l.top = ids, 0
	}
	rows := e.inspectorRows(dock)
	add := image.Rect(dock.Min.X+pad, dock.Max.Y-pad/2-ctlH, dock.Max.X-pad, dock.Max.Y-pad/2)
	l.r = image.Rect(dock.Min.X, y, dock.Max.X, add.Min.Y-8)
	room, total := l.r.Dy(), 0
	l.last = len(rows)
	for l.last > 0 && total+rows[l.last-1].h <= room {
		l.last--
		total += rows[l.last].h
	}
	l.top = max(0, min(l.top, l.last))
	above, all := 0, 0
	for i, r := range rows {
		if i < l.top {
			above += r.h
		}
		all += r.h
	}
	for _, row := range rows[l.top:] {
		if y+row.h > l.r.Max.Y {
			break
		}
		row.paint(p, image.Rect(dock.Min.X, y, dock.Max.X, y+row.h))
		y += row.h
	}
	p.scroll(dock.Max.X, l.r.Min.Y, l.r.Max.Y, above, min(all, room), all)
	p.hline(dock.Min.X, dock.Max.X, l.r.Max.Y, theme.Seam)
	fixed := e.partsFixed()
	p.button(add, action{icon: "add", label: "Add component", off: fixed != nil}, button{field: "part/add", unavailable: fixed, tip: "Add component\nGives the object something new, such as a light or a collider.",
		do: func() { e.addPartMenu(add.Min) }})
}

// scrollParts takes the wheel over the inspector or over an open list.
func (e *studio) scrollParts(pt image.Point, dy float32) bool {
	if dy == 0 || e.drag != nil {
		return false
	}
	if e.menu != nil {
		l, ok := e.menu.body.(interface{ scroll(by int) })
		if ok {
			l.scroll(e.notches(dy * 3))
			e.painted = image.Point{}
		}
		return ok
	}
	if !pt.In(e.parts.r) || !e.partsShown() {
		return false
	}
	e.rollParts(e.notches(dy * 2))
	return true
}

// notches adds a turn of the wheel to the last ones and returns the whole
// steps in them: a touchpad turns by a part of one in each event.
func (e *studio) notches(dy float32) int {
	e.wheel += dy
	n := int(e.wheel)
	e.wheel -= float32(n)
	return n
}

// flatParts reports whether an object in the 2D view is one that the map
// rules do not know, such as a light: it gets the inspector of the 3D view.
func (e *studio) flatParts() bool {
	return e.flat && !e.none() && e.subject().role == map2d.Marker && !e.subject().dynamic && e.subject().key == "" && e.subject().land == nil &&
		e.recording == nil && e.layout == nil && e.conflict == nil
}

// partsShown reports whether the last paint drew the list.
func (e *studio) partsShown() bool {
	return (e.canShowFields() || e.flatParts()) && !e.componentFields && !e.logicOpen() && e.canLook()
}

func (e *studio) rollParts(by int) bool {
	was := e.parts.top
	e.parts.top = max(0, min(e.parts.last, was+by))
	if e.parts.top == was {
		return false
	}
	e.painted = image.Point{}
	return true
}

// rollFocus scrolls the list when the keyboard focus leaves its first or
// last control in sight, and reports whether it moved the focus.
func (e *studio) rollFocus(dir int) bool {
	if !e.partsShown() {
		return false
	}
	inside := func() []int {
		var out []int
		for _, i := range e.access.order {
			if b := e.buttons[i]; !b.disabled && b.bounds.In(e.parts.r) {
				out = append(out, i)
			}
		}
		return out
	}
	list := inside()
	at := slices.IndexFunc(list, func(i int) bool { return e.controlID(e.buttons[i]) == e.access.focus })
	if at < 0 || dir > 0 && at < len(list)-1 || dir < 0 && at > 0 {
		return false
	}
	id := e.access.focus
	for e.rollParts(dir) {
		e.access.focus = ""
		e.paintAt(e.size, e.lastOutput)
		e.controlOrder()
		list = inside()
		now := slices.IndexFunc(list, func(i int) bool { return e.controlID(e.buttons[i]) == id })
		if now < 0 {
			// One row taller than the panel's rest took its place.
			now = len(list)
			if dir > 0 {
				now = -1
			}
		}
		if next := now + dir; next >= 0 && next < len(list) {
			e.access.focus = e.controlID(e.buttons[list[next]])
			e.painted = image.Point{}
			return true
		}
	}
	e.access.focus = id
	return false
}

// iconButton is a small square button without a frame.
func (p painter) iconButton(r image.Rectangle, icon string, size int, b button) {
	tint := uint32(theme.Quiet)
	if p.over(r) {
		p.box(r, 4, theme.Raised, theme.Raised)
		tint = theme.Bright
	}
	p.icon(icon, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, size, tint)
	p.register(r, b)
}

// reset is the button beside a value that differs from its default.
func (p painter) reset(r image.Rectangle, what string, b button) {
	b.name = "Reset " + strings.ToLower(what)
	if b.tip == "" {
		b.tip = "Puts " + strings.ToLower(what) + " back to its default."
	}
	p.iconButton(r, "undo", 11, b)
}

func (e *studio) transformRows(dock image.Rectangle) []partRow {
	ct, _ := e.store().Types().ByID(world.TransformComponentID)
	open := !e.parts.folded[ct.ID()]
	rows := []partRow{e.partHeading(ct, open, 28)}
	if !open {
		return rows
	}
	s := e.laneState()
	for row := range 3 {
		rows = append(rows, partRow{laneRowH, func(p painter, r image.Rectangle) { e.paintLane(p, r, r.Min.Y, row, s) }})
	}
	rows = append(rows, e.sizeRows()...)
	return append(rows, partRow{6, func(painter, image.Rectangle) {}})
}

// partHeading keeps Transform and the scene components on the same grid.
// Search can temporarily reveal fields without changing the saved fold state.
func (e *studio) partHeading(ct *world.ComponentType, open bool, height int) partRow {
	return partRow{height, func(p painter, r image.Rectangle) {
		s := ct.Schema()
		bar := r
		bar.Min.Y = max(r.Min.Y, r.Max.Y-32)
		p.fill(bar, theme.Coal)
		p.hline(r.Min.X, r.Max.X, bar.Min.Y, theme.Seam)
		head := image.Rect(r.Min.X+8, bar.Min.Y+1, r.Max.X-pad-26, bar.Max.Y-1)
		if p.over(head) {
			p.box(head, 4, theme.Steel, theme.Steel)
		}
		mid := (head.Min.Y + head.Max.Y) / 2
		arrow, state := "chevron-down", "open"
		if !open {
			arrow, state = "chevron-right", "folded"
		}
		icon := partIcon(s.Name)
		if ct.ID() == world.TransformComponentID {
			icon = "move-tool"
		}
		p.icon(arrow, head.Min.X+9, mid, 12, theme.Soft)
		p.icon(icon, head.Min.X+27, mid, 14, theme.Jade)
		p.text(image.Rect(head.Min.X+41, head.Min.Y, head.Max.X, head.Max.Y), partName(s.Name), theme.Body, theme.Bright, true)
		p.register(head, button{name: partName(s.Name), value: state, field: "part/" + s.Name, tip: partTip(s), do: func() {
			if e.parts.folded == nil {
				e.parts.folded = map[core.ComponentID]bool{}
			}
			e.parts.folded[ct.ID()] = open
		}})
		e.partMenuButton(p, r, ct)
	}}
}

// sectionRows are the heading of a component and, unless it is folded, its
// fields.
func (e *studio) sectionRows(ct *world.ComponentType) []partRow {
	id, s := ct.ID(), ct.Schema()
	open := !e.parts.folded[id] || len(e.partWords()) > 0
	rows := []partRow{e.partHeading(ct, open, 38)}
	if !open {
		return rows
	}
	n := e.subject()
	if id == gfx.SceneImpostorComponentID && e.partsFixed() == nil && len(e.subjects()) < 2 && n.mesh.Mesh != (uuid.UUID{}) {
		return append(rows, partRow{2*ctlH + 8, func(p painter, r image.Rectangle) { e.paintImpostor(p, r, r.Min.Y, n) }})
	}
	if s.Name == "gameplay.script" {
		label := e.linkedScript(n.id)
		if len(e.subjects()) > 1 || label == "" {
			label = "Choose script"
		}
		return append(rows, partRow{ctlH + 6, func(p painter, r image.Rectangle) {
			err := e.canEntityScript()
			p.button(image.Rect(r.Min.X+pad, r.Min.Y, r.Max.X-pad, r.Min.Y+ctlH), action{label: label, off: err != nil},
				button{field: "part/" + s.Name + "/open", do: e.entityScripts, unavailable: err})
		}})
	}
	if s.Name == "gameplay.graph" {
		return append(rows, partRow{ctlH + 6, func(p painter, r image.Rectangle) {
			p.button(image.Rect(r.Min.X+pad, r.Min.Y, r.Max.X-pad, r.Min.Y+ctlH), action{label: "Open the graph", off: !e.logicAvailable()},
				button{field: "part/" + s.Name + "/open", do: func() { e.logic = logicPanel{id: e.subject().id, doc: e.scene.Document} }})
		}})
	}
	defaults := ct.New()
	var lastGroup string
	for i := range s.Fields {
		if f := &s.Fields[i]; f.Class.Revisioned() && e.counts(ct, f) && e.found(s.Name, f) {
			group := e.componentSet.FieldGroup(id, f.ID)
			if group != "" {
				key := "part/" + s.Name + "/group/" + group
				folded := e.parts.groups[key] && len(e.partWords()) == 0
				if group != lastGroup {
					rows = append(rows, e.groupHeading(key, group, folded))
				}
				lastGroup = group
				if folded {
					continue
				}
			} else {
				lastGroup = ""
			}
			rows = append(rows, e.fieldRows(ct, f, e.partState(ct, f, defaults))...)
		}
	}
	if len(rows) == 1 && len(e.partWords()) == 0 {
		rows = append(rows, partRow{24, func(p painter, r image.Rectangle) {
			p.text(image.Rect(r.Min.X+pad, r.Min.Y, r.Max.X-pad, r.Max.Y), "Nothing to set.", theme.Small, theme.Quiet, false)
		}})
	}
	if id == gfx.MeshInstanceComponentID && e.partsFixed() == nil && len(e.subjects()) < 2 && n.impostor == 0 && n.mesh.Mesh != (uuid.UUID{}) {
		if _, ok := e.store().Types().ByID(gfx.SceneImpostorComponentID); ok {
			rows = append(rows, partRow{ctlH + 6, func(p painter, r image.Rectangle) { e.paintImpostor(p, r, r.Min.Y+2, n) }})
		}
	}
	return rows
}

func (e *studio) groupHeading(key, group string, folded bool) partRow {
	return partRow{fieldH, func(p painter, r image.Rectangle) {
		head := r.Inset(2)
		icon := "chevron-down"
		if folded {
			icon = "chevron-right"
		}
		p.icon(icon, head.Min.X+pad+6, head.Min.Y+head.Dy()/2, 12, theme.Soft)
		p.text(image.Rect(head.Min.X+pad+18, head.Min.Y, head.Max.X-pad, head.Max.Y), group, theme.Small, theme.Bright, true)
		p.register(head, button{field: key, name: group, do: func() {
			if e.parts.groups == nil {
				e.parts.groups = map[string]bool{}
			}
			e.parts.groups[key] = !folded
		}})
	}}
}

// partMenuButton opens the menu of a component at the end of its heading.
func (e *studio) partMenuButton(p painter, r image.Rectangle, ct *world.ComponentType) {
	at := image.Rect(r.Max.X-pad-22, r.Max.Y-26, r.Max.X-pad, r.Max.Y-4)
	name := partName(ct.Name())
	p.iconButton(at, "more-options", 14, button{name: name + " menu", field: "part/" + ct.Name() + "/menu", tip: "Copy, paste, reset or remove " + strings.ToLower(name) + ".",
		do: func() { e.partMenu(ct, image.Pt(at.Min.X, at.Max.Y+2)) }})
}

// fieldRows are the lines of one field.
func (e *studio) fieldRows(ct *world.ComponentType, f *core.FieldSchema, s partState) []partRow {
	key := partKey{comp: ct.ID(), field: f.ID}
	if f.Kind == core.KindArray {
		return e.arrayRows(ct, f, s, key)
	}
	if partLanes(f.Kind) > 0 && !f.Colour {
		lines := 1
		if f.Kind == core.KindVec4 {
			lines = 2
		}
		return []partRow{{20 + lines*(fieldH+4) + 2, func(p painter, r image.Rectangle) {
			name := image.Rect(r.Min.X+pad, r.Min.Y, r.Max.X-pad, r.Min.Y+20)
			end := e.fieldName(p, name, ct, f, s, key)
			p.put(image.Rect(end+6, name.Min.Y, name.Max.X, name.Max.Y), unitWord(f), theme.Caption, theme.Quiet, false, alignRight)
			e.paintVector(p, image.Rect(name.Min.X, name.Max.Y, name.Max.X, r.Max.Y), ct, f, f, s, key)
		}}}
	}
	slider, slides := sliderFor(ct.Name(), f)
	h := fieldH + 4
	if slides {
		h += 18
	}
	return []partRow{{h, func(p painter, r image.Rectangle) {
		x0, x1 := r.Min.X+pad, r.Max.X-pad
		split := x0 + (x1-x0)*44/100
		e.fieldName(p, image.Rect(x0, r.Min.Y, split-4, r.Min.Y+fieldH), ct, f, s, key)
		e.paintValue(p, image.Rect(split, r.Min.Y, x1, r.Min.Y+fieldH), ct, f, f, s.value, s.mixed, key)
		if slides {
			e.paintPartSlider(p, image.Rect(x0, r.Min.Y+fieldH, x1, r.Max.Y-2), slider, ct, f, s, key)
		}
	}}}
}

// fieldName draws a field's name and, if it differs from its default, the
// button that resets it. It returns where they end.
func (e *studio) fieldName(p painter, r image.Rectangle, ct *world.ComponentType, f *core.FieldSchema, s partState, key partKey) int {
	label := fieldLabel(ct.Name(), f)
	p.tip(r, fieldTip(ct.Name(), f))
	text := r
	if s.changed {
		text.Max.X -= 20
	}
	ink, tip := uint32(theme.Soft), ""
	if s.prefab {
		ink, tip = theme.Bright, "Puts "+strings.ToLower(label)+" back to the value of the prefab."
		p.ownMark(image.Rect(r.Min.X-pad, r.Min.Y, r.Max.X, r.Max.Y))
	}
	end := p.text(text, label, theme.Small, ink, s.prefab)
	if s.changed {
		mid := (r.Min.Y + r.Max.Y) / 2
		at := image.Rect(end+2, mid-9, end+20, mid+9)
		p.reset(at, label, button{field: "part/" + ct.Name() + "/" + f.Name + "/reset", tip: tip, do: func() {
			e.goBack(ct, "Reset "+strings.ToLower(label), f.ID)
		}})
		end = at.Max.X
	}
	return end
}

// paintVector draws the numbers of a vector side by side, four in two lines.
func (e *studio) paintVector(p painter, r image.Rectangle, ct *world.ComponentType, whole, f *core.FieldSchema, s partState, key partKey) {
	n, columns := partLanes(f.Kind), partLanes(f.Kind)
	if n == 4 {
		columns = 2
	}
	for lane := range n {
		column, line := lane%columns, lane/columns
		w := r.Dx() + 4
		cell := image.Rect(r.Min.X+w*column/columns, r.Min.Y+line*(fieldH+4), r.Min.X+w*(column+1)/columns-4, r.Min.Y+line*(fieldH+4)+fieldH)
		key.lane = lane
		e.paintNumber(p, cell, ct, whole, f, s.value, s.lanes[lane], key, "XYZW"[lane:lane+1], []uint32{theme.AxisX, theme.AxisY, theme.AxisZ, theme.Soft}[lane])
	}
}

// paintNumber draws a number or a text that is typed or dragged.
func (e *studio) paintNumber(p painter, r image.Rectangle, ct *world.ComponentType, whole, f *core.FieldSchema, v core.Value, mixed bool, key partKey, axis string, tint uint32) {
	g := e.componentGesture()
	active := g != nil && g.part != nil && g.part.row == nil && g.part.slot == 0 && g.part.key == key
	typing := active && g.typing
	value := partText(&inspector.Field{Schema: *f, Lane: key.lane}, v)
	if mixed {
		value = "Mixed"
	}
	in := p.well(r, active)
	if axis != "" {
		p.text(image.Rect(r.Min.X+7, r.Min.Y, r.Min.X+19, r.Max.Y), axis, theme.Small, tint, true)
		in = image.Rect(r.Min.X+20, r.Min.Y, r.Max.X-4, r.Max.Y)
	}
	switch {
	case typing:
		value = g.line.shown()
		p.line(in, &g.line)
	default:
		u := unitSign(f)
		if axis != "" || mixed {
			u = ""
		}
		p.unitText(in, value, u)
	}
	name := fieldLabel(ct.Name(), whole)
	if key.item > 0 {
		name = fmt.Sprintf("%s %d", name, key.item)
	}
	if axis != "" {
		name += " " + axis
	}
	p.register(r, button{name: name, role: "textbox", field: partID(ct.Name(), whole, key), value: value, editing: typing, tip: fieldTip(ct.Name(), whole),
		begin: func(pt image.Point) { e.beginPart(key, pt, false, nil) },
		do:    func() { e.beginPart(key, image.Point{}, true, nil) }})
}

// unitText writes a value with its unit, if both fit.
func (p painter) unitText(r image.Rectangle, value, unit string) {
	x := p.text(r, value, theme.Small, theme.Bright, false)
	if unit == "" || p.width(value+" "+unit, theme.Small, false) > r.Dx() {
		return
	}
	if unit != "°" {
		x += 3
	}
	p.text(image.Rect(x, r.Min.Y, r.Max.X, r.Max.Y), unit, theme.Small, theme.Quiet, false)
}

// paintValue draws a value by its kind.
func (e *studio) paintValue(p painter, r image.Rectangle, ct *world.ComponentType, whole, f *core.FieldSchema, v core.Value, mixed bool, key partKey) {
	name, id, tip := fieldLabel(ct.Name(), whole), partID(ct.Name(), whole, key), fieldTip(ct.Name(), whole)
	if key.item > 0 {
		name = fmt.Sprintf("%s %d", name, key.item)
	}
	below := image.Pt(r.Min.X, r.Max.Y+2)
	// choose draws a value that is picked from a list.
	var fixed error // why the value cannot change here
	if f.Reference != "" {
		fixed = e.linkFixed(ct, whole)
	}
	choose := func(text string, do func()) {
		in := p.well(r, false)
		p.icon("chevron-down", in.Max.X-5, (r.Min.Y+r.Max.Y)/2, 10, theme.Quiet)
		if mixed {
			text = "Mixed"
		}
		ink := uint32(theme.Bright)
		if fixed != nil {
			ink = theme.Quiet
		}
		p.text(image.Rect(in.Min.X, in.Min.Y, in.Max.X-14, in.Max.Y), text, theme.Small, ink, false)
		p.register(r, button{name: name, role: "combobox", field: id, value: text, tip: tip, disabled: fixed != nil, unavailable: fixed, do: func() {
			if err := e.partsBlocked(); err != nil {
				e.fail(err)
				return
			}
			do()
			e.valuesMenu()
		}})
	}
	switch {
	case f.Kind == core.KindBool:
		on := v.Bool() && !mixed
		if mixed {
			p.text(image.Rect(r.Min.X, r.Min.Y, r.Max.X-48, r.Max.Y), "Mixed", theme.Small, theme.Bright, false)
		}
		p.switchControl(r, button{name: name, selected: on, field: id, tip: tip, do: func() {
			e.setPart(key, "", func(core.Value) (core.Value, error) { return core.BoolValue(!on), nil })
		}})
	case f.Colour:
		e.paintSwatch(p, r, ct, whole, f, v, mixed, key)
	case f.Enum != "" && f.Kind == core.KindUint:
		names := strings.Split(f.Enum, "|")
		text := fmt.Sprint(v.Uint())
		if v.Uint() < uint64(len(names)) {
			text = choiceLabel(names[v.Uint()])
		}
		choose(text, func() {
			var items []popupItem
			for i, n := range names {
				icon := noIcon
				if !mixed && uint64(i) == v.Uint() {
					icon = "check"
				}
				items = append(items, popupItem{action{icon: icon, label: choiceLabel(n)}, func() {
					e.setPart(key, "", func(core.Value) (core.Value, error) { return core.UintValue(uint64(i)), nil })
				}})
			}
			e.showMenu(name, below, items)
		})
	case f.Flags != "" && f.Kind == core.KindUint:
		choose(flagText(f, v.Uint()), func() { e.flagMenu(name, below, f, key) })
	case f.Kind == core.KindUUID && f.Reference != "":
		text := e.referenceText(f, v.UUID())
		if g := e.componentGesture(); g != nil && g.part != nil && g.loading && g.part.key == key {
			text = "Loading"
		}
		r = e.referenceButtons(p, r, name, id, f, key, v.UUID(), fixed == nil)
		choose(text, func() { e.referenceMenu(name, below, f, key, v.UUID()) })
	default:
		e.paintNumber(p, r, ct, whole, f, v, mixed, key, "", 0)
	}
}

// flagText names the bits that are on.
func flagText(f *core.FieldSchema, bits uint64) string {
	var on []string
	names := strings.Split(f.Flags, "|")
	for i, n := range names {
		if bits>>i&1 != 0 {
			on = append(on, choiceLabel(n))
		}
	}
	switch {
	case len(on) == 0:
		return "None"
	case len(on) == len(names):
		return "All"
	case len(on) > 2:
		return fmt.Sprintf("%d of %d", len(on), len(names))
	}
	return strings.Join(on, ", ")
}

// arrayRows are a list's heading and its items.
func (e *studio) arrayRows(ct *world.ComponentType, f *core.FieldSchema, s partState, key partKey) []partRow {
	label := fieldLabel(ct.Name(), f)
	id := "part/" + ct.Name() + "/" + f.Name
	values := arrayValues(s.value)
	set := func(what string, fn func([]core.Value) []core.Value) {
		e.setPart(key, what, func(old core.Value) (core.Value, error) { return makeArray(f, fn(arrayValues(old))) })
	}
	rows := []partRow{{fieldH + 4, func(p painter, r image.Rectangle) {
		x0, x1 := r.Min.X+pad, r.Max.X-pad
		end := e.fieldName(p, image.Rect(x0, r.Min.Y, x1-100, r.Min.Y+fieldH), ct, f, s, key)
		note := fmt.Sprintf("%d items", len(values))
		if len(values) == 1 {
			note = "1 item"
		}
		if s.mixed {
			note = "Mixed"
		}
		p.put(image.Rect(end+4, r.Min.Y, x1-30, r.Min.Y+fieldH), note, theme.Small, theme.Quiet, false, alignRight)
		p.iconButton(image.Rect(x1-24, r.Min.Y+3, x1, r.Min.Y+27), "add", 13, button{name: "Add to " + strings.ToLower(label), field: id + "/add", tip: "Adds an item at the end of the list.",
			do: func() {
				set("Add to "+strings.ToLower(label), func(v []core.Value) []core.Value { return append(v, newItem(f, v)) })
			}})
	}}}
	if s.mixed {
		return rows
	}
	element := f.ElementSchema()
	for i, v := range values {
		k := key
		k.item = i + 1
		vector := partLanes(element.Kind) > 0 && !element.Colour
		h := fieldH + 4
		if element.Kind == core.KindVec4 && vector {
			h += fieldH + 4
		}
		rows = append(rows, partRow{h, func(p painter, r image.Rectangle) {
			x0, x1 := r.Min.X+pad, r.Max.X-pad
			box := image.Rect(x0+18, r.Min.Y, x1-28, r.Min.Y+fieldH)
			indexBox := image.Rect(x0, r.Min.Y, box.Min.X, box.Max.Y)
			p.text(indexBox, fmt.Sprint(i+1), theme.Caption, theme.Quiet, false)
			p.register(indexBox, button{field: fmt.Sprintf("%s#%d/options", id, i+1), name: fmt.Sprintf("%s item %d", label, i+1), tip: "Move or duplicate this item", do: func() {
				change := func(label string, to int, duplicate bool) popupItem {
					disabled := to < 0 || to >= len(values) || duplicate && len(values) >= int(f.MaxItems)
					return popupItem{action{label: label, off: disabled}, func() {
						if disabled {
							return
						}
						set(label, func(v []core.Value) []core.Value {
							if !slices.Equal(values, v) {
								return v
							}
							if duplicate {
								return slices.Insert(v, i+1, v[i])
							}
							v[i], v[to] = v[to], v[i]
							return v
						})
					}}
				}
				e.showMenu(label, indexBox.Min, []popupItem{change("Move up", i-1, false), change("Move down", i+1, false), change("Duplicate item", i, true)})
			}})
			if vector {
				e.paintVector(p, image.Rect(box.Min.X, box.Min.Y, box.Max.X, r.Max.Y), ct, f, &element, partState{value: v}, k)
			} else {
				e.paintValue(p, box, ct, f, &element, v, false, k)
			}
			p.iconButton(image.Rect(x1-24, r.Min.Y+3, x1, r.Min.Y+27), "minus", 13, button{name: fmt.Sprintf("Remove %s %d", strings.ToLower(label), i+1), field: fmt.Sprintf("%s#%d/remove", id, i+1),
				do: func() {
					set("Remove from "+strings.ToLower(label), func(v []core.Value) []core.Value {
						if !slices.Equal(v, values) {
							return v // a second click before the list is painted again
						}
						return slices.Delete(v, i, i+1)
					})
				}})
		}})
	}
	return rows
}

// newItem repeats the last item, which is most often near what is wanted, or
// starts with an empty one inside the limits.
func newItem(f *core.FieldSchema, have []core.Value) core.Value {
	if len(have) > 0 {
		return have[len(have)-1]
	}
	low := float32(0)
	if f.HasMin {
		low = max(low, float32(f.Min))
	}
	switch f.Element {
	case core.KindBool:
		return core.BoolValue(false)
	case core.KindInt:
		return core.IntValue(int64(low))
	case core.KindUint:
		return core.UintValue(uint64(low))
	case core.KindFloat32:
		return core.Float32Value(low)
	case core.KindFloat64:
		return core.Float64Value(float64(low))
	case core.KindVec2:
		return core.Vec2Value([2]float32{low, low})
	case core.KindVec3:
		return core.Vec3Value([3]float32{low, low, low})
	case core.KindVec4:
		return core.Vec4Value([4]float32{low, low, low, max(low, 1)})
	case core.KindQuat:
		return core.QuatValue([4]float32{0, 0, 0, 1})
	case core.KindText:
		return core.TextValue(core.MustText(""))
	}
	return core.UUIDValue(uuid.UUID{})
}

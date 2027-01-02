package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Gestures on a component's own field and on the object's name are not in
// the fixed list of transform and mesh fields. They sort before all of it.
const (
	partField componentField = -1
	nameField componentField = -2
	noteField componentField = -3
)

// partKey names one number, switch or text of a component. item counts from
// 1 in a list and is 0 for a plain field; lane is the axis of a vector.
type partKey struct {
	comp       core.ComponentID
	field      core.FieldID
	item, lane int
}

// A partEdit changes one field of every selected object. Only the values in
// now move before the commit.
type partEdit struct {
	key      partKey
	ct       *world.ComponentType
	whole    core.FieldSchema // of the field
	f        inspector.Field  // of the value itself, which may be in a list
	ids      []uuid.UUID
	old, now map[uuid.UUID]core.Value             // whole fields
	slide    func(image.Point) error              // of a slider or a colour area
	row      *fieldRow                            // of the 2D inspector, which has rules of its own
	slot     componentField                       // which kind of asset is being read
	last     func(core.Value) (core.Value, error) // what try was given
	sent     map[uuid.UUID]bool                   // objects whose running copy has a preview
}

// partsBlocked says why no component can be edited now.
func (e *studio) partsBlocked() error {
	switch n := e.subject(); {
	case e.scene == nil || n.id == (uuid.UUID{}):
		return errors.New("select an object first")
	case e.program != nil && e.play == nil:
		return errors.New("this scene comes from code")
	case n.key != "":
		return errors.New("the graph places this object: change the graph instead")
	case e.conflict != nil || e.recording != nil || e.layout != nil || e.panelOpen || e.compare.run != nil ||
		e.game.host != nil || e.char.on || e.design.on:
		return errors.New("finish what is open first")
	}
	return nil
}

// newPartEdit reads a field of the whole selection.
func (e *studio) newPartEdit(key partKey) (*partEdit, error) {
	if err := e.partsBlocked(); err != nil {
		return nil, err
	}
	st := e.store()
	ct, ok := st.Types().ByID(key.comp)
	if !ok {
		return nil, errors.New("unknown component")
	}
	fs, ok := ct.Schema().Field(key.field)
	if !ok {
		return nil, errors.New("unknown field")
	}
	t := &partEdit{key: key, ct: ct, whole: *fs, ids: e.subjects(), old: map[uuid.UUID]core.Value{}, now: map[uuid.UUID]core.Value{}}
	t.f = inspector.Field{Component: key.comp, Schema: *fs, Lane: key.lane}
	if key.item > 0 {
		t.f.Schema = fs.ElementSchema()
	}
	for _, id := range t.ids {
		obj, err := e.editableObject(id)
		if err != nil {
			return nil, err
		}
		c := st.Get(obj, key.comp)
		if c == nil {
			return nil, errors.New("the selected objects do not all have this component")
		}
		if _, _, _, fixed := e.backValue(id, ct, fs, core.Value{}); fixed {
			return nil, errPrefabLink
		}
		v, _ := ct.GetField(c, key.field)
		t.old[id], t.now[id] = v, v
	}
	return t, nil
}

// editableObject finds an object whose components may change.
func (e *studio) editableObject(id uuid.UUID) (world.Entity, error) {
	st := e.store()
	obj, ok := st.Lookup(id)
	i := e.at(id)
	if !ok || i < 0 || e.nodes[i].key != "" {
		return obj, errors.New("select scene objects only")
	}
	if e.nodes[i].locked { // itself, or something above it
		return obj, errors.New("the selection contains a locked object")
	}
	return obj, nil
}

func (t *partEdit) component() string { return t.ct.Name() }
func (t *partEdit) label() string     { return fieldLabel(t.ct.Name(), &t.whole) }

// words reports whether the value is text, or an ID that stands for nothing
// Studio could list.
func (t *partEdit) words() bool {
	k := t.f.Schema.Kind
	return k == core.KindText || k == core.KindUUID
}

func (t *partEdit) item(v core.Value) (core.Value, error) {
	if t.key.item == 0 {
		return v, nil
	}
	a := v.Array()
	if t.key.item > a.Len() {
		return v, errors.New("the lists of the selected objects differ")
	}
	return a.At(t.key.item - 1), nil
}

func arrayValues(v core.Value) []core.Value {
	a := v.Array()
	out := make([]core.Value, a.Len())
	for i := range out {
		out[i] = a.At(i)
	}
	return out
}

// makeArray checks a list before it is stored, since stored lists are kept
// for as long as the program runs.
func makeArray(f *core.FieldSchema, values []core.Value) (core.Value, error) {
	if uint32(len(values)) > f.MaxItems {
		return core.Value{}, fmt.Errorf("this list holds up to %d items", f.MaxItems)
	}
	if err := f.ValidateArray(values); err != nil {
		return core.Value{}, err
	}
	a, err := core.NewArray(f.Element, values)
	return core.ArrayValue(a), err
}

// change computes the new value of every object from its old one.
func (t *partEdit) change(fn func(core.Value) (core.Value, error)) error {
	for id, old := range t.old {
		v, err := t.item(old)
		if err == nil {
			v, err = fn(v)
		}
		if err == nil && t.key.item > 0 {
			values := arrayValues(old)
			values[t.key.item-1] = v
			v, err = makeArray(&t.whole, values)
		}
		if err != nil {
			return err
		}
		t.now[id] = v
	}
	return nil
}

// try is change for a preview: it shows plain numbers in the view, and only
// checks what would be stored for good by trying.
func (e *studio) try(t *partEdit, fn func(core.Value) (core.Value, error)) error {
	t.last = fn
	if t.row != nil {
		return t.change(fn)
	}
	if t.key.item > 0 {
		for _, old := range t.old {
			v, err := t.item(old)
			if err == nil {
				_, err = fn(v)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	if err := t.change(fn); err != nil {
		return err
	}
	if g := e.componentGesture(); e.play != nil && (g == nil || !g.typing) {
		// The running copy takes a drag as it goes. Typing waits for Enter.
		cmds := t.commands()
		if t.sent == nil {
			t.sent = map[uuid.UUID]bool{}
		}
		for _, c := range cmds {
			t.sent[c.Field.Entity] = true
		}
		if err := e.setFields("", cmds...); err != nil {
			return err
		}
	}
	for i := range e.nodes {
		n := &e.nodes[i]
		v, ok := t.now[n.id]
		if !ok {
			continue
		}
		switch t.key.comp {
		case gfx.MeshInstanceComponentID:
			_ = n.mesh.SetField(t.key.field, v)
		case gfx.SceneLightComponentID:
			if n.light != nil {
				_ = n.light.SetField(t.key.field, v)
			}
		case gfx.SunComponentID:
			if n.sun != nil {
				_ = n.sun.SetField(t.key.field, v)
			}
		case gfx.SceneImpostorComponentID:
			n.impostor = v.Float32()
		}
	}
	e.redraw()
	return nil
}

// commands set the values that changed. A value that is back at its start
// still has to replace an earlier preview in the running copy.
func (t *partEdit) commands() []core.Command {
	var cmds []core.Command
	for _, id := range t.ids {
		if t.now[id] != t.old[id] || t.sent[id] {
			cmds = append(cmds, core.SetField(id, t.key.comp, t.key.field, t.now[id]))
		}
	}
	return cmds
}

// commitPart writes the changed values as one undo step.
func (e *studio) commitPart(t *partEdit, label string) {
	var err error
	if t.row != nil {
		for _, id := range t.ids {
			if t.now[id] != t.old[id] {
				err = errors.Join(err, e.setRow(id, *t.row, t.now[id]))
			}
		}
	} else {
		if cmds := t.commands(); len(cmds) > 0 {
			err = e.setFields(label, cmds...)
		}
	}
	e.partsDone(label, err)
}

// partsDone shows the document after an edit, or why there was none.
func (e *studio) partsDone(label string, err error) {
	e.drag = nil
	e.status = label
	if n := len(e.subjects()); n > 1 {
		e.status = fmt.Sprintf("%s    /    %d objects", label, n)
	}
	if e.play != nil {
		e.status += "    /    Only in the running copy"
	}
	if err != nil {
		e.fail(err)
	}
	e.refresh(e.current().id)
	e.remember()
	e.redraw()
}

// setPart changes a field of the whole selection at once.
func (e *studio) setPart(key partKey, label string, fn func(core.Value) (core.Value, error)) {
	t, err := e.newPartEdit(key)
	if err == nil {
		err = t.change(fn)
	}
	if err != nil {
		e.fail(err)
		e.painted = image.Point{}
		return
	}
	if label == "" {
		label = "Set " + strings.ToLower(t.label())
	}
	e.commitPart(t, label)
}

// beginPart starts to type or drag a value. slide makes the drag follow the
// pointer itself.
func (e *studio) beginPart(key partKey, pt image.Point, keyboard bool, set func(*partEdit)) {
	if e.drag != nil {
		return
	}
	t, err := e.newPartEdit(key)
	if err != nil {
		e.fail(err)
		e.painted = image.Point{}
		return
	}
	if set != nil {
		set(t)
	}
	g := &fieldGesture{scene: e.scene, ids: e.subjects(), revision: e.scene.Document.Revision(), field: partField, part: t, play: e.play, byHand: e.handBefore(),
		start: pt, size: e.size, out: e.lastOutput}
	e.leaveControls()
	e.drag = &drag{id: e.subject().id, field: g}
	e.painted = image.Point{}
	switch {
	case t.slide != nil:
		g.moved = true
		g.err = t.slide(pt)
	case keyboard:
		e.startTyping(g)
	}
}

// startTyping shows the value of a gesture as text to type over.
func (e *studio) startTyping(g *fieldGesture) {
	g.typing = true
	g.line = startLine(e.fieldStart(g))
	e.painted = image.Point{}
	e.status = "Type a value or a sum    /    Enter applies    /    Esc cancels"
	if g.words() {
		e.status = "Type    /    Enter applies    /    Esc cancels"
	}
}

// fieldStart is the text of a field before typing, or nothing when the
// selected objects differ.
func (e *studio) fieldStart(g *fieldGesture) string {
	n := e.subject()
	same := func(text func(node) string) string {
		s := text(n)
		for _, id := range g.ids {
			if other, ok := e.find(id); ok && text(other) != s {
				return ""
			}
		}
		return s
	}
	switch f := g.field; {
	case f == nameField:
		return n.name
	case f == noteField:
		return e.noteOf(n.id)
	case f == partField:
		s, first := "", true
		for _, id := range g.part.ids {
			v, err := g.part.item(g.part.old[id])
			if err != nil {
				return ""
			}
			text := partText(&g.part.f, v)
			if !first && text != s {
				return ""
			}
			s, first = text, false
		}
		return s
	case f < swatch:
		return same(func(n node) string { return laneNumber(e.laneValues(&n)[f]) })
	case f == swatch:
		return same(func(n node) string { return hexOf(n.mesh.Color[0], n.mesh.Color[1], n.mesh.Color[2]) })
	case f <= alphaChannel:
		return same(func(n node) string { return strconv.FormatFloat(float64(n.mesh.Color[f-redChannel]), 'g', 6, 32) })
	}
	return ""
}

// typed reports whether there is something to apply.
func (g *fieldGesture) typed() bool {
	return g.line.touched && (g.line.text != "" || g.field == noteField || g.part != nil && g.part.words())
}

// words reports whether the gesture types text and no number.
func (g *fieldGesture) words() bool {
	return g.field == nameField || g.field == noteField || g.part != nil && g.part.words()
}

// limit is how much text a field takes.
func (g *fieldGesture) limit() int {
	if g.field == nameField {
		return 200
	}
	if g.field == noteField {
		return noteMax
	}
	if g.part != nil && g.part.words() {
		return 2000
	}
	return inspector.MaxInput
}

// previewPart follows the pointer or the typed text.
func (e *studio) previewPart(g *fieldGesture) error {
	t := g.part
	e.painted = image.Point{}
	if !g.typing && t.row != nil {
		return e.try(t, e.rowDrag(t, g.dx))
	}
	if !g.typing {
		return e.try(t, func(old core.Value) (core.Value, error) { return partDrag(&t.f, old, g.dx) })
	}
	if t.f.Schema.Kind == core.KindText {
		return nil // text is stored for good, so it waits for Enter
	}
	return e.try(t, func(old core.Value) (core.Value, error) { return partParse(&t.f, old, g.line.text) })
}

func (e *studio) commitGesture(g *fieldGesture, ref uuid.UUID) {
	if g.field == nameField {
		e.drag = nil
		err := e.renameObject(g.scene.Document, g.ids[0], strings.TrimSpace(g.line.text))
		if err != nil {
			e.partsDone("Rename", err)
		}
		return
	}
	if g.field == noteField {
		e.drag = nil
		e.setNote(g.line.text)
		return
	}
	t := g.part
	var err error
	switch {
	case g.loading:
		err = t.change(func(core.Value) (core.Value, error) { return core.UUIDValue(ref), nil })
	case g.typing:
		err = t.change(func(old core.Value) (core.Value, error) { return partParse(&t.f, old, g.line.text) })
	case t.last != nil:
		err = t.change(t.last)
	}
	if err != nil {
		e.partsDone("", err)
		return
	}
	e.commitPart(t, "Set "+strings.ToLower(t.label()))
}

// partLane is one number of a value.
func partLane(v core.Value, lane int) float64 {
	switch v.Kind() {
	case core.KindInt:
		return float64(v.Int())
	case core.KindUint:
		return float64(v.Uint())
	case core.KindFloat32:
		return float64(v.Float32())
	case core.KindFloat64:
		return v.Float64()
	case core.KindVec2:
		return float64(v.Vec2()[lane])
	case core.KindVec3:
		return float64(v.Vec3()[lane])
	case core.KindVec4:
		return float64(v.Vec4()[lane])
	case core.KindQuat:
		q := v.Quat()
		return float64(inspector.Degrees(quatOf(q))[lane])
	}
	return 0
}

// partText shows a value, angles in degrees.
func partText(f *inspector.Field, v core.Value) string {
	switch v.Kind() {
	case core.KindBool:
		return map[bool]string{true: "On", false: "Off"}[v.Bool()]
	case core.KindText:
		return v.Text().String()
	case core.KindInt:
		return strconv.FormatInt(v.Int(), 10)
	case core.KindUint:
		return strconv.FormatUint(v.Uint(), 10)
	case core.KindUUID:
		if v.UUID() == (uuid.UUID{}) {
			return ""
		}
		return v.UUID().String()
	}
	return shortNumber(partLane(v, f.Lane) * unitScale(&f.Schema))
}

// partParse reads a typed value. Every number may be a sum.
func partParse(f *inspector.Field, old core.Value, text string) (core.Value, error) {
	s := &f.Schema
	if s.Kind == core.KindText || s.Kind == core.KindUUID {
		return f.Replace(old, text)
	}
	whole := s.Kind == core.KindInt || s.Kind == core.KindUint
	if whole {
		// A plain number keeps all of its digits.
		if v, err := f.Replace(old, strings.TrimSpace(text)); err == nil {
			return v, nil
		}
	}
	n, err := inspector.Float(text)
	if err != nil {
		return old, errors.New("Type a number or a sum such as 1.5*2")
	}
	k := unitScale(s)
	if whole && n != math.Trunc(n) {
		return old, errors.New("Type a whole number")
	}
	if s.Kind != core.KindQuat {
		lo, hi := s.Min*k, s.Max*k
		// 90° is a hair over the limit that the schema rounded.
		if s.HasMin && n < lo && n > lo-1e-4*k {
			n = lo
		}
		if s.HasMax && n > hi && n < hi+1e-4*k {
			n = hi
		}
		switch {
		case s.HasMin && s.HasMax && (n < lo || n > hi):
			return old, fmt.Errorf("Type a number from %s to %s", shortNumber(lo), shortNumber(hi))
		case s.HasMin && n < lo:
			return old, fmt.Errorf("Type %s or more", shortNumber(lo))
		case s.HasMax && n > hi:
			return old, fmt.Errorf("Type %s or less", shortNumber(hi))
		}
	}
	return f.Replace(old, partDigits(s, n/k))
}

// partDigits writes a stored number for Field.Replace.
func partDigits(s *core.FieldSchema, n float64) string {
	switch s.Kind {
	case core.KindInt, core.KindUint:
		return strconv.FormatFloat(n, 'f', 0, 64)
	case core.KindFloat64:
		return strconv.FormatFloat(n, 'g', -1, 64)
	}
	if s.HasMin {
		n = max(n, s.Min)
	}
	if s.HasMax {
		n = min(n, s.Max)
	}
	return strconv.FormatFloat(n, 'g', -1, 64)
}

// partDrag moves a value by dx points of the pointer, inside its limits.
func partDrag(f *inspector.Field, old core.Value, dx int) (core.Value, error) {
	s := &f.Schema
	k := unitScale(s)
	v := partLane(old, f.Lane) * k
	step := .01
	switch {
	case s.Kind == core.KindInt || s.Kind == core.KindUint:
		dx /= 8
		step = 1
	case s.Kind == core.KindQuat || k != 1:
		step = .5
	case s.HasMin && s.HasMax && s.Max-s.Min <= 10:
		step = (s.Max - s.Min) / 200
	case math.Abs(v) >= 10:
		step = math.Pow(10, math.Floor(math.Log10(math.Abs(v)))-2)
	}
	if dx == 0 {
		return old, nil
	}
	n := math.Round((v+float64(dx)*step)*1000) / 1000
	return partSet(f, old, n/k)
}

// partSet stores a number after moving it inside the limits.
func partSet(f *inspector.Field, old core.Value, n float64) (core.Value, error) {
	s := &f.Schema
	if s.Kind != core.KindQuat {
		if s.HasMin {
			n = max(n, s.Min)
		}
		if s.HasMax {
			n = min(n, s.Max)
		}
	}
	if s.Kind == core.KindUint {
		n = max(0, n)
	}
	return f.Replace(old, partDigits(s, n))
}

// nextPart types on in the next field of the list after Tab.
func (e *studio) nextPart(g *fieldGesture) {
	if e.drag != nil || g.part.row != nil {
		return // the value was refused
	}
	dir := 1
	if e.access.shift {
		dir = -1
	}
	from := partID(g.part.component(), &g.part.whole, g.part.key)
	for range 64 { // fields of a long list
		e.paintAt(e.size, e.lastOutput)
		at := -1
		var fields []button
		for _, b := range e.buttons {
			if b.role == "textbox" && strings.HasPrefix(b.field, "part/") {
				if b.field == from {
					at = len(fields)
				}
				fields = append(fields, b)
			}
		}
		if next := at + dir; at >= 0 && next >= 0 && next < len(fields) {
			fields[next].do()
			return
		}
		if !e.rollParts(dir) {
			return
		}
	}
}

// pickAsset reads a file of the project in the background and puts what it
// holds into a reference.
func (e *studio) pickAsset(key partKey, slot componentField, it browser.Item) {
	e.beginPart(key, image.Point{}, false, func(t *partEdit) { t.slot = slot })
	if g := e.componentGesture(); g != nil && g.part != nil {
		g.item = it
		e.bakeField(g)
	}
}

// slideKey moves a slider that has the keyboard focus with the left and
// right arrows. Each press is an edit of its own.
func (e *studio) slideKey(key platform.Key) bool {
	if key != platform.KeyLeft && key != platform.KeyRight || e.access.focus == "" || e.access.browsing || e.menu != nil || e.drag != nil ||
		e.char.draft != nil || e.panelOpen || e.closing != nil {
		return false
	}
	e.controlOrder()
	at := e.focusedControl()
	if at < 0 || e.buttons[e.access.order[at]].slide == nil {
		return false
	}
	if e.painted.X != 0 { // a repeat waits for the new value
		e.buttons[e.access.order[at]].slide(map[platform.Key]int{platform.KeyLeft: -1, platform.KeyRight: 1}[key])
		e.painted = image.Point{}
	}
	return true
}

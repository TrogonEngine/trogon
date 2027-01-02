package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A partClip holds one copied component. Pasting it writes its values.
type partClip struct {
	doc  *document.Document // where it came from
	part world.SceneComponent
}

// registerParts makes the bodies and joints of the physics plugin known, as
// the map plugin does for its colliders. Studio does not run them itself.
func registerParts(a *core.App) error {
	return world.Register(a, world.Define[Note](Note{}), world.Define[physics.RigidBody](physics.DefaultRigidBody()), world.Define[physics.Joint](physics.DefaultJoint()))
}

// needs says which component works only beside another one. Adding the first
// brings the second along, and the second stays while the first is there.
var needs = map[string]string{
	"gameplay.material_response": "gfx.mesh_instance",
	"physics.body":               "physics.collider",
	"gfx.impostor":               "gfx.mesh_instance",
}

// addable reports whether the menu offers a component. The others are for
// the 2D view, for the terrain and the graph, which have ways of their own,
// or only the engine writes them.
func addable(ct *world.ComponentType) bool {
	name := ct.Name()
	return !hiddenPart(name) && editablePart(ct) && !strings.HasPrefix(name, "map2d.") && !strings.HasPrefix(name, "worlds.") &&
		!strings.HasPrefix(name, "gameplay.") && name != "physics.compound"
}

// onlyOne reports whether a scene has a single one of a component.
func (e *studio) onlyOne(id core.ComponentID) bool {
	return id == gfx.SunComponentID || id == gfx.SceneFogComponentID
}

func (e *studio) sceneHas(id core.ComponentID) bool {
	st := e.store()
	for i := range st.Len() {
		if st.Has(st.At(i), id) {
			return true
		}
	}
	return false
}

// addPartMenu lists what the selection can still get.
func (e *studio) addPartMenu(at image.Point) {
	if err := e.partsFixed(); err != nil {
		e.fail(err)
		return
	}
	if e.canNewComponent() == nil {
		e.refreshComponents(false)
	}
	st, objects := e.store(), e.selectedObjects()
	l := &listBox{hint: "Search components", none: "No component with this name", index: 0}
	// The picker validates the source first. Adding a default script
	// component would leave an empty file reference in the scene.
	if e.canEntityScript() == nil && slices.ContainsFunc(e.subjects(), func(id uuid.UUID) bool { return e.linkedScript(id) == "" }) {
		l.items = append(l.items, listItem{icon: "text", label: "Entity script (.tmod)", note: "Gameplay", words: "script tmod controller", do: e.entityScripts})
	}
	for i := range st.Types().Len() {
		ct := st.Types().At(i)
		if !addable(ct) || e.onlyOne(ct.ID()) && (len(objects) > 1 || e.sceneHas(ct.ID())) ||
			!slices.ContainsFunc(objects, func(o world.Entity) bool { return !st.Has(o, ct.ID()) }) {
			continue
		}
		l.items = append(l.items, listItem{icon: partIcon(ct.Name()), label: partName(ct.Name()), note: partOwner(ct.Name()), words: ct.Name(),
			do: func() { e.addPart(ct) }})
	}
	slices.SortStableFunc(l.items, func(a, b listItem) int { return strings.Compare(a.label, b.label) })
	l.items = append(l.items, listItem{icon: "add", label: "New Go component", note: "Your code", words: "code script own", do: e.askNewComponent})
	e.showBody("Add component", at, l)
}

// changeParts rewrites the components of every selected object in one undo
// step.
func (e *studio) changeParts(label string, fn func(w entityEdit) error) {
	ids := e.subjects()
	err := e.partsFixed()
	d := e.scene.Document
	var entities []world.SceneEntity
	if err == nil {
		entities, err = d.Capture(ids)
	}
	if err == nil {
		for _, id := range ids {
			if err = fn(entityParts(entities, id)); err != nil {
				break
			}
		}
	}
	if err == nil {
		err = d.Replace(label, ids, entities)
	}
	e.partsDone(label, err)
}

func (w entityEdit) has(component string) bool {
	return slices.ContainsFunc(*w.parts, func(c world.SceneComponent) bool { return c.Name == component })
}

func (w entityEdit) put(c world.SceneComponent) {
	c.Fields = slices.Clone(c.Fields)
	for i := range *w.parts {
		if (*w.parts)[i].Name == c.Name {
			(*w.parts)[i] = c
			return
		}
	}
	*w.parts = append(*w.parts, c)
}

// newPart is a component with its defaults, or with what makes it visible.
func (e *studio) newPart(name string) world.SceneComponent {
	c := world.SceneComponent{Name: name}
	switch name {
	case "gfx.mesh_instance":
		c.Fields = []world.SceneField{{ID: 1, Value: core.UUIDValue(basicShapes[0].mesh)}}
	case "gfx.impostor":
		n := e.subject()
		c.Fields = []world.SceneField{{ID: 1, Value: core.Float32Value(impostorAt(n, e.view.meshes.get(n.mesh.Mesh).half))}}
	}
	return c
}

func (e *studio) addPart(ct *world.ComponentType) {
	delete(e.parts.folded, ct.ID())
	e.parts.search = partSearch{}
	name := ct.Name()
	e.changeParts("Add "+strings.ToLower(partName(name)), func(w entityEdit) error {
		if need := needs[name]; need != "" && !w.has(need) {
			w.put(e.newPart(need))
		}
		if !w.has(name) {
			w.put(e.newPart(name))
		}
		return nil
	})
	e.showPart(ct)
}

// showPart scrolls the list to a component at the next paint.
func (e *studio) showPart(ct *world.ComponentType) {
	rows := 5 // of the transform
	for _, other := range e.sharedParts() {
		if other.ID() == ct.ID() {
			e.parts.shown, e.parts.top = e.subjects(), rows
			return
		}
		rows += len(e.sectionRows(other))
	}
}

func (e *studio) removePart(ct *world.ComponentType) {
	name := ct.Name()
	e.changeParts("Remove "+strings.ToLower(partName(name)), func(w entityEdit) error {
		if name == "world.transform" {
			return errors.New("every object needs its transform")
		}
		for who, need := range needs {
			if need == name && w.has(who) {
				return fmt.Errorf("%s needs %s: remove %s first", partName(who), strings.ToLower(partName(name)), strings.ToLower(partName(who)))
			}
		}
		w.drop(name)
		return nil
	})
}

// copyPart takes the values as they are now, also from a prefab's object or
// the running copy.
func (e *studio) copyPart(ct *world.ComponentType) {
	st := e.store()
	obj, _ := st.Lookup(e.subject().id)
	from, defaults := st.Get(obj, ct.ID()), ct.New()
	if from == nil {
		e.fail(errors.New("select an object first"))
		return
	}
	c := world.SceneComponent{Name: ct.Name()}
	for _, f := range ct.Schema().Fields {
		v, _ := ct.GetField(from, f.ID)
		if standard, _ := ct.GetField(defaults, f.ID); f.Class.Revisioned() && v != standard {
			c.Fields = append(c.Fields, world.SceneField{ID: f.ID, Value: v})
		}
	}
	e.parts.clip = &partClip{e.scene.Document, c}
	e.status = "Copied " + strings.ToLower(partName(c.Name)) + "    /    Paste it from the menu of a component"
	e.painted = image.Point{}
}

// canPastePart says why the copied component cannot go on the selection.
func (e *studio) canPastePart() error {
	c := e.parts.clip
	if c == nil {
		return errors.New("copy a component first")
	}
	st := e.store()
	ct, ok := st.Types().ByName(c.part.Name)
	if !ok {
		return errors.New("this scene does not know the component")
	}
	if e.onlyOne(ct.ID()) {
		obj, ok := st.Lookup(e.subject().id)
		if len(e.subjects()) > 1 || e.sceneHas(ct.ID()) && !(ok && st.Has(obj, ct.ID())) {
			return fmt.Errorf("a scene has one %s", strings.ToLower(partName(c.part.Name)))
		}
	}
	return nil
}

// pastePart gives the selection the copied component, with its values, over
// the one it has. Links to objects of another scene are left out.
func (e *studio) pastePart() {
	if err := e.canPastePart(); err != nil {
		e.fail(err)
		return
	}
	c := e.parts.clip
	ct, _ := e.store().Types().ByName(c.part.Name)
	part := c.part
	if c.doc != e.scene.Document {
		part.Fields = slices.DeleteFunc(slices.Clone(part.Fields), func(f world.SceneField) bool {
			s, ok := ct.Schema().Field(f.ID)
			return ok && s.Reference == "entity"
		})
	}
	e.changeParts("Paste "+strings.ToLower(partName(part.Name)), func(w entityEdit) error {
		if need := needs[part.Name]; need != "" && !w.has(need) {
			w.put(e.newPart(need))
		}
		w.put(part)
		return nil
	})
}

// resetPart puts every field back to its prefab or its default.
func (e *studio) resetPart(ct *world.ComponentType) {
	e.goBack(ct, "Reset "+strings.ToLower(partName(ct.Name())))
}

// partMenu is the menu of one component.
func (e *studio) partMenu(ct *world.ComponentType, at image.Point) {
	name := partName(ct.Name())
	off, fixed := e.partsBlocked() != nil, e.partsFixed() != nil
	paste, reset, top := "Paste", "Reset all", "Keep on top"
	if c := e.parts.clip; c != nil {
		paste = "Paste " + strings.ToLower(partName(c.part.Name))
	}
	if e.play == nil && e.anyPrefab(e.subjects()) {
		reset = "Back to the prefab"
	}
	if slices.Contains(e.parts.first, ct.ID()) {
		top = "Back to its usual place"
	}
	e.showMenu(name, at, []popupItem{
		{action{icon: "import-asset", label: "Copy", off: off || ct.Name() == "gameplay.graph"}, func() { e.copyPart(ct) }},
		{action{icon: "add", label: paste, off: fixed || e.canPastePart() != nil}, e.pastePart},
		{action{icon: "undo", label: reset, off: off || ct.Name() == "gameplay.graph" || ct.Name() == "gameplay.script" || ct.ID() == gfx.SceneImpostorComponentID}, func() { e.resetPart(ct) }},
		{action{icon: "selection", label: top, off: ct.ID() == world.TransformComponentID}, func() { e.keepOnTop(ct) }},
		{action{icon: "trash", label: "Remove", off: fixed || ct.ID() == world.TransformComponentID}, func() { e.removePart(ct) }},
	})
	e.valuesMenu()
}

// flagMenu switches the flags of a field one by one and stays open.
func (e *studio) flagMenu(name string, at image.Point, f *core.FieldSchema, key partKey) {
	l := &listBox{hint: "Search", none: "Nothing with this name", stay: true}
	var fill func()
	fill = func() {
		l.items = l.items[:0]
		var bits uint64
		if t, err := e.newPartEdit(key); err == nil {
			if v, err := t.item(t.old[e.subject().id]); err == nil {
				bits = v.Uint()
			}
		}
		for i, n := range strings.Split(f.Flags, "|") {
			mask := uint64(1) << i
			on := bits&mask != 0
			l.items = append(l.items, listItem{label: choiceLabel(n), on: on, do: func() {
				e.setPart(key, "", func(old core.Value) (core.Value, error) {
					if on {
						return core.UintValue(old.Uint() &^ mask), nil
					}
					return core.UintValue(old.Uint() | mask), nil
				})
				fill()
			}})
		}
	}
	fill()
	e.showBody(name, at, l)
}

// referenceText names what a reference points to.
func (e *studio) referenceText(f *core.FieldSchema, id uuid.UUID) string {
	if id == (uuid.UUID{}) {
		return "None"
	}
	if f.Reference == "entity" {
		if n, ok := e.find(id); ok {
			return strings.TrimLeft(n.name, "~*! ")
		}
		return "Missing object"
	}
	for _, s := range basicShapes {
		if s.mesh == id {
			return s.name
		}
	}
	if e.library != nil {
		if name, ok := e.library.sourceNames[id]; ok {
			return name
		}
	}
	return "ID " + id.String()[28:]
}

// referenceMenu lists what a reference can point to.
func (e *studio) referenceMenu(name string, at image.Point, f *core.FieldSchema, key partKey, now uuid.UUID) {
	set := func(id uuid.UUID) func() {
		return func() { e.setPart(key, "", func(core.Value) (core.Value, error) { return core.UUIDValue(id), nil }) }
	}
	l := &listBox{hint: "Search, or paste an ID", none: "Nothing with this name"}
	l.typed = func(s string) (listItem, bool) {
		id, err := uuid.Parse(s)
		return listItem{icon: "import-asset", label: "Use this ID", do: set(id)}, err == nil && len(s) >= 32
	}
	l.items = append(l.items, listItem{label: "None", on: now == (uuid.UUID{}), do: set(uuid.UUID{})})
	slot := componentField(0)
	switch f.Reference {
	case "entity":
		for _, n := range e.nodes {
			if n.key != "" {
				continue
			}
			icon, label, _, _ := n.look(e.flat)
			l.items = append(l.items, listItem{icon: icon, label: label, note: e.what(n), on: now == n.id, do: set(n.id)})
		}
	case "asset:mesh":
		slot = meshSlot
		for _, s := range basicShapes {
			l.items = append(l.items, listItem{icon: noIcon, shape: s.mesh, label: s.name, note: "Built in", on: now == s.mesh, do: set(s.mesh)})
		}
	case "asset:material":
		slot = materialSlot
	}
	if e.library != nil && e.library.baker != nil && slot != 0 {
		e.readPictures()
		want := map[componentField]string{meshSlot: "gltf", materialSlot: "material"}[slot]
		for _, it := range e.library.items {
			if it.Importer == want {
				l.items = append(l.items, listItem{icon: noIcon, file: "assets/" + it.Path, label: it.Path, on: e.library.sourceNames[now] == it.Path && now != (uuid.UUID{}),
					do: func() { e.pickAsset(key, slot, it) }})
			}
		}
	}
	e.showBody(name, at, l)
	if i := slices.IndexFunc(l.items, func(it listItem) bool { return it.on }); i >= 0 {
		l.index, l.top = i, max(0, i-listRows/2)
	}
}

// paintPartSlider draws the slider under a number.
func (e *studio) paintPartSlider(p painter, r image.Rectangle, s slideRange, ct *world.ComponentType, f *core.FieldSchema, state partState, key partKey) {
	k := unitScale(f)
	value := partLane(state.value, 0)
	set := func(share float64) func(core.Value) (core.Value, error) {
		return func(old core.Value) (core.Value, error) {
			return partSet(&inspector.Field{Schema: *f}, old, s.round(s.at(share), k))
		}
	}
	share := s.share(value)
	if state.mixed {
		share = -1
	}
	name := fieldLabel(ct.Name(), f)
	p.slider(r, share, button{name: name + " slider", field: partID(ct.Name(), f, key) + "/slider", value: shortNumber(value*k) + unitSign(f), tip: fieldTip(ct.Name(), f),
		begin: func(pt image.Point) {
			e.beginPart(key, pt, false, func(t *partEdit) {
				t.slide = func(pt image.Point) error { return e.try(t, set(sliderShare(r, pt))) }
			})
		},
		do: func() { e.beginPart(key, image.Point{}, true, nil) },
		slide: func(dir int) {
			at := s.share(value) + float64(dir)/50
			e.setPart(key, "", func(old core.Value) (core.Value, error) {
				v, err := set(at)(old)
				if f.Kind == core.KindUint || f.Kind == core.KindInt {
					v, err = partSet(&inspector.Field{Schema: *f}, old, partLane(old, 0)+float64(dir))
				}
				return v, err
			})
		}})
}

const sliderPad = 7 // half of the knob

func sliderShare(r image.Rectangle, pt image.Point) float64 {
	return max(0, min(1, float64(pt.X-r.Min.X-sliderPad)/float64(r.Dx()-2*sliderPad)))
}

// slider draws a track with its knob at share, or without one below 0.
func (p painter) slider(r image.Rectangle, share float64, b button) {
	mid := (r.Min.Y + r.Max.Y) / 2
	x0, x1 := r.Min.X+sliderPad, r.Max.X-sliderPad
	p.box(image.Rect(x0, mid-2, x1, mid+2), 2, theme.Coal, theme.Seam)
	if share >= 0 {
		x := x0 + int(share*float64(x1-x0)+.5)
		if x > x0+2 {
			p.box(image.Rect(x0, mid-2, x, mid+2), 2, theme.Jade, theme.Jade)
		}
		fill := uint32(theme.Soft)
		if p.over(r) || p.e.sliding(b.field) {
			fill = theme.Bright
		}
		p.box(image.Rect(x-6, mid-6, x+6, mid+6), 6, fill, theme.Edge)
	}
	b.role = "slider"
	p.register(r, b)
}

// sliding reports whether the pointer drags a slider now.
func (e *studio) sliding(field string) bool {
	g := e.componentGesture()
	return g != nil && g.part != nil && g.part.slide != nil && g.part.row == nil &&
		partID(g.part.component(), &g.part.whole, g.part.key)+"/slider" == field
}

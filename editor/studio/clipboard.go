package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
)

// An objectClip holds copied objects with everything under them. It is
// detached from the scene, so it can be pasted into another one, or after
// the originals are gone.
type objectClip struct {
	doc       *document.Document // where the objects came from
	entities  []world.SceneEntity
	roots     []clipRoot
	anchor    int // the root that goes to the pointer
	sun, land bool
	text      string // as the clipboard of the desktop has it
}

type clipRoot struct {
	id, parent uuid.UUID
	name       string
	pose       world.GlobalTransform
	lift       float32 // over the floor or the terrain
}

// clipboardKey runs Ctrl+C, Ctrl+X or Ctrl+V and returns the object to select.
func (e *studio) clipboardKey(key platform.Key) (uuid.UUID, error) {
	switch key {
	case platform.KeyC:
		return e.current().id, e.copyObjects()
	case platform.KeyX:
		return e.cutObjects()
	}
	return e.pasteObjects(nil)
}

// withParts lists the picked objects and everything under them in the order
// of the store. sun and land tell whether the one of the scene is among them.
func (e *studio) withParts(picked []uuid.UUID) (ids []uuid.UUID, set map[uuid.UUID]bool, sun, land bool) {
	st := e.store()
	set = make(map[uuid.UUID]bool)
	for _, id := range picked {
		set[id] = true
	}
	// A child can come before its parent, so repeat until nothing is new.
	for grew := true; grew; {
		grew = false
		for i := range st.Len() {
			obj := st.At(i)
			p, ok := st.Get(obj, world.ParentComponentID).(*world.Parent)
			if ok && set[p.Entity] && !set[st.ID(obj)] {
				set[st.ID(obj)], grew = true, true
			}
		}
	}
	find := e.lookup()
	for i := range st.Len() {
		obj := st.At(i)
		if id := st.ID(obj); set[id] {
			n, _ := find(id)
			sun = sun || st.Has(obj, gfx.SunComponentID)
			land = land || n.land != nil
			ids = append(ids, id)
		}
	}
	return ids, set, sun, land
}

// freeNames returns a function that numbers names the scene already uses,
// and those it has handed out itself. A copy of "Cube 2" is "Cube 3".
func (e *studio) freeNames() func(string) string {
	used := make(map[string]bool, len(e.nodes))
	for i := range e.nodes {
		used[e.nodes[i].name] = true
	}
	// next is the number to try after a taken name, so that many copies do
	// not each walk over the names of all others.
	next := make(map[string]int)
	var walked []string
	return func(base string) string {
		name, i := base, 2
		if at := strings.LastIndexByte(base, ' '); at > 0 && used[base] {
			if n, err := strconv.Atoi(base[at+1:]); err == nil && n > 1 && n < 1_000_000 {
				base, i = base[:at], n+1
			}
		}
		walked = walked[:0]
		for used[name] {
			walked = append(walked, name)
			i = max(i, next[name])
			name = base + " " + strconv.Itoa(i)
			i++
		}
		for _, taken := range walked {
			next[taken] = i
		}
		used[name] = true
		return name
	}
}

func (e *studio) captureClip() (*objectClip, error) {
	if err := e.canEditObjects(); err != nil {
		return nil, err
	}
	picked := e.selection()
	ids, set, sun, land := e.withParts(picked)
	c := &objectClip{doc: e.scene.Document, sun: sun, land: land}
	var err error
	if c.entities, err = c.doc.Capture(ids); err != nil {
		return nil, err
	}
	var middle vec
	find := e.lookup()
	for _, id := range picked {
		n, ok := find(id)
		if !ok || set[n.parent] {
			continue
		}
		h, ok := e.floorHeight(n.pose.Position[0], n.pose.Position[2])
		if !ok {
			h = floorLevel
		}
		c.roots = append(c.roots, clipRoot{n.id, n.parent, n.name, n.pose, n.pose.Position[1] - h})
		middle = middle.Add(n.pose.Position)
	}
	if len(c.roots) == 0 {
		return nil, errors.New("these objects hold each other")
	}
	middle = middle.Mul(1 / float32(len(c.roots)))
	best := float32(math.MaxFloat32)
	for i, r := range c.roots {
		if d := r.pose.Position.Sub(middle).Len(); d < best {
			c.anchor, best = i, d
		}
	}
	return c, nil
}

// label names what the clip holds.
func (c *objectClip) label() string {
	if len(c.roots) == 1 {
		return c.roots[0].name
	}
	return fmt.Sprintf("%d objects", len(c.roots))
}

func (e *studio) copyObjects() error {
	c, err := e.captureClip()
	if err != nil {
		return err
	}
	e.clip = c
	e.shareClip(c)
	e.status = "Copied " + c.label() + "    /    Ctrl+V pastes, also in another scene or window"
	return nil
}

// cutObjects copies the selection and deletes it. What cannot be deleted
// stays, and so does what was copied before.
func (e *studio) cutObjects() (uuid.UUID, error) {
	c, err := e.captureClip()
	if err != nil {
		return e.current().id, err
	}
	id, err := e.deleteObjects()
	if err != nil {
		return id, err
	}
	e.clip = c
	e.shareClip(c)
	e.status = "Cut " + c.label() + "    /    Ctrl+V pastes, also in another scene or window"
	return id, nil
}

// pasteObjects adds the copied objects with new IDs, as one undo step, and
// selects them. They go to the place under at. Without one they go under
// the pointer, or to the middle of the view if the pointer is elsewhere.
func (e *studio) pasteObjects(at *image.Point) (uuid.UUID, error) {
	e.fetchClip()
	id, c := e.current().id, e.clip
	switch {
	case e.play != nil:
		return id, errors.New("stop Play before editing the document")
	case e.program != nil:
		return id, errors.New("this scene comes from code")
	case c == nil:
		return id, errors.New("copy an object first")
	case c.sun && e.hasSun():
		return id, errors.New("a scene has one sun")
	case c.land && slices.ContainsFunc(e.nodes, func(n node) bool { return n.land != nil }):
		return id, errors.New("a scene has one terrain")
	}
	view := e.viewRect(e.size)
	if at == nil && !e.logicCanvas() {
		at = &e.mouse
	}
	if at != nil && !at.In(view) {
		at = nil // the menu of a row in the hierarchy, for example
	}
	step := e.pasteStep(c, at)
	sc := world.Scene{Entities: c.entities}
	fresh, err := sc.RemintChecked(uuid.NewV7, nil)
	if err != nil {
		return id, err
	}
	unguard(sc.Entities)
	st, name := e.store(), e.freeNames()
	for _, r := range c.roots {
		pose := r.pose
		pose.Position = pose.Position.Add(step)
		parts := entityParts(sc.Entities, fresh[r.id])
		if p, ok := st.Lookup(r.parent); ok {
			parent, _ := world.WorldTransform(st, p)
			local, _, err := world.KeepWorld(parent, pose)
			if err != nil {
				return id, err
			}
			parts.set("world.transform", 1, core.Vec3Value(local.Position))
		} else if r.parent == (uuid.UUID{}) {
			parts.set("world.transform", 1, core.Vec3Value(pose.Position))
		} else {
			// Its parent is gone or in another scene. Keep how it looks.
			parts.drop("world.parent")
			parts.transform(nil, world.Transform(pose))
		}
		parts.set("world.name", 1, core.TextValue(core.MustText(name(r.name))))
	}
	if err := e.scene.Document.Insert("Paste", c.doc, sc.Entities); err != nil {
		return id, err
	}
	e.group = nil
	if len(c.roots) > 1 {
		for _, r := range c.roots {
			e.group = append(e.group, fresh[r.id])
		}
	}
	e.status = "Pasted " + c.label() + "    /    Drag it into place"
	if len(c.roots) > 1 {
		e.status = "Pasted " + c.label() + "    /    Drag them into place"
	}
	return fresh[c.roots[c.anchor].id], nil
}

// pasteStep is the way from where the objects were to where they go. They
// keep their height over the floor.
func (e *studio) pasteStep(c *objectClip, at *image.Point) vec {
	from := c.roots[c.anchor]
	to := e.view.focus
	if at != nil {
		if e.flat {
			to = e.plane(e.viewRect(e.size), *at)
		} else if p, ok := e.floorAt(e.viewRect(e.size), *at); ok {
			to = p
		}
	}
	place := func(x float32) vec {
		if e.flat {
			return vec{x, e.snap(to[1]), from.pose.Position[2]}
		}
		return e.lifted(vec{x, 0, e.snap(to[2])}, from.lift)
	}
	p := place(e.snap(to[0]))
	for range e.nodes {
		if !slices.ContainsFunc(e.nodes, func(n node) bool { return n.land == nil && n.pose.Position.Sub(p).Len() < .5 }) {
			break
		}
		p = place(p[0] + 1.5)
	}
	return p.Sub(from.pose.Position)
}

// entityEdit changes a captured entity, which leaves out the fields that
// have their default.
type entityEdit struct{ parts *[]world.SceneComponent }

func entityParts(es []world.SceneEntity, id uuid.UUID) entityEdit {
	for i := range es {
		if es[i].ID == id {
			return entityEdit{&es[i].Components}
		}
	}
	return entityEdit{new([]world.SceneComponent)}
}

func (w entityEdit) set(component string, id core.FieldID, v core.Value) {
	for i := range *w.parts {
		c := &(*w.parts)[i]
		if c.Name != component {
			continue
		}
		at := slices.IndexFunc(c.Fields, func(f world.SceneField) bool { return f.ID >= id })
		switch {
		case at < 0:
			c.Fields = append(c.Fields, world.SceneField{ID: id, Value: v})
		case c.Fields[at].ID == id:
			c.Fields[at].Value = v
		default:
			c.Fields = slices.Insert(c.Fields, at, world.SceneField{ID: id, Value: v})
		}
	}
}

func (w entityEdit) drop(component string) {
	*w.parts = slices.DeleteFunc(*w.parts, func(c world.SceneComponent) bool { return c.Name == component })
}

// transform writes the fields of to that differ from those of from, or all
// of them without a from.
func (w entityEdit) transform(from *world.Transform, to world.Transform) {
	for _, f := range to.Schema().Fields {
		v, _ := to.GetField(f.ID)
		if from != nil {
			if old, _ := from.GetField(f.ID); old == v {
				continue
			}
		}
		w.set("world.transform", f.ID, v)
	}
}

// clipItems are the menu's rows for copied objects. A paste goes to at.
func (e *studio) clipItems(at image.Point, objects bool) []popupItem {
	var items []popupItem
	run := func(fn func() (uuid.UUID, error)) func() {
		return func() {
			id, err := fn()
			if err != nil {
				e.fail(err)
			}
			e.refresh(id)
		}
	}
	if objects {
		off := e.canEditObjects() != nil
		items = append(items,
			popupItem{action{icon: "copy", label: "Copy", key: "Ctrl+C", off: off}, run(func() (uuid.UUID, error) { return e.clipboardKey(platform.KeyC) })},
			popupItem{action{icon: "minus", label: "Cut", key: "Ctrl+X", off: off}, run(e.cutObjects)})
	}
	return append(items, popupItem{action{icon: "import-asset", label: "Paste here", key: "Ctrl+V", off: e.clip == nil && e.win == nil}, run(func() (uuid.UUID, error) { return e.pasteObjects(&at) })})
}

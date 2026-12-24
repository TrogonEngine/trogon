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

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/editor/map2d"
	"github.com/trogonengine/render/testscene"
)

// The engine's own meshes, which every game can draw. They reach 1 m from
// their centre, so that a scale of one half makes a cube of 1 m.
var shapes = []struct {
	name string
	mesh uuid.UUID
	size vec
	lift float32 // of the centre over the floor
}{
	{"Cube", uuid.UUID(testscene.MeshGUID(testscene.ShapeCube)), vec{.5, .5, .5}, .5},
	{"Sphere", uuid.UUID(testscene.MeshGUID(testscene.ShapeSphere)), vec{.5, .5, .5}, .5},
	{"Floor", uuid.UUID(testscene.MeshGUID(testscene.ShapeFloor)), vec{5, 1, 5}, 0},
}

var roleNames = map[map2d.Role]string{map2d.Solid: "Tile", map2d.Goal: "Goal", map2d.Player: "Player", map2d.Unsupported: "Unsupported collider"}

// floorLevel is the top of the viewport's grid. An object of 1 m at the
// origin stands on it.
const floorLevel = -.5

// openMenu shows what can be done with node i, or with the place at pt if i
// is negative.
func (e *studio) openMenu(i int, pt image.Point) {
	if !e.canMenu() {
		return
	}
	if i < 0 {
		e.showMenu("Add here", pt, append(e.addItems(&pt), e.viewItems(pt)...))
		return
	}
	if !e.marked(e.nodes[i].id) {
		e.pick(i, false)
	} else {
		e.selected = i
	}
	e.redraw()
	n, ids := e.current(), e.selection()
	title := strings.TrimLeft(n.name, "~*! ")
	if len(ids) > 1 {
		title = fmt.Sprintf("%d objects", len(ids))
	}
	items := []popupItem{{action{icon: "selection", label: "Frame in view", key: "F"}, e.frame}}
	if n.key != "" {
		if n.kind != generated {
			items = append(items, popupItem{action{icon: "undo", label: "Give back to the graph", key: "Del"}, func() { e.execute(platform.KeyDelete, false) }})
		}
		e.showMenu(title, pt, items)
		return
	}
	fixed := e.canEditObjects() != nil
	items = append(items,
		popupItem{action{icon: "settings", label: "Rename", off: fixed || len(ids) > 1}, e.beginRename},
		popupItem{action{icon: "add", label: "Duplicate", key: "Ctrl+D", off: fixed}, func() { e.execute(platform.KeyD, true) }},
		popupItem{action{icon: "minus", label: "Delete", key: "Del", off: fixed}, func() { e.execute(platform.KeyDelete, false) }})
	if e.win != nil {
		items = append(items, popupItem{action{icon: "import-asset", label: "Copy ID"}, func() {
			e.status = "Copied ID    /    " + n.id.String()
			if err := e.win.ClipboardWrite(n.id.String()); err != nil {
				e.fail(err)
			}
		}})
	}
	e.showMenu(title, pt, items)
}

// addMenu opens the list of new objects next to its button.
func (e *studio) addMenu(at image.Point) { e.showMenu("Add to the scene", at, e.addItems(nil)) }

// addItems lists the objects Studio can add. They go to the place under at,
// or without one to a free place in the middle of the view.
func (e *studio) addItems(at *image.Point) []popupItem {
	var items []popupItem
	if e.flat {
		for _, it := range []struct {
			icon, key string
			role      map2d.Role
		}{{"tile", "Ctrl+N", map2d.Solid}, {"flag", "Ctrl+G", map2d.Goal}, {"person", "Ctrl+P", map2d.Player}} {
			name := roleNames[it.role]
			items = append(items, popupItem{action{icon: it.icon, label: name, key: it.key}, func() {
				focus := e.view.focus
				if at != nil {
					e.view.focus = e.plane(e.viewRect(e.size), *at)
				}
				id, err := e.addPiece(it.role)
				e.view.focus = focus
				e.added(id, name, err)
			}})
		}
		return items
	}
	add := func(icon, name string, lift float32, parts func(vec) []world.SceneComponent) popupItem {
		return popupItem{action{icon: icon, label: name}, func() {
			p, err := e.placeFor(at, lift)
			if err == nil {
				var id uuid.UUID
				id, err = e.scene.Document.Spawn("Add "+strings.ToLower(name), append([]world.SceneComponent{
					{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(e.freeName(name)))}}},
				}, parts(p)...))
				e.added(id, name, err)
				return
			}
			e.fail(err)
		}}
	}
	placed := func(p, scale vec, turn mgl32.Quat) world.SceneComponent {
		return world.SceneComponent{Name: "world.transform", Fields: []world.SceneField{
			{ID: 1, Value: core.Vec3Value(p)}, {ID: 2, Value: core.QuatValue(turn.V.Vec4(turn.W))}, {ID: 3, Value: core.Vec3Value(scale)}}}
	}
	one, ahead := vec{1, 1, 1}, mgl32.QuatIdent()
	down := mgl32.QuatRotate(-math.Pi/2, vec{1, 0, 0})
	for i, s := range shapes {
		items = append(items, add([]string{"cube", "cube", "grid"}[i], s.name, s.lift, func(p vec) []world.SceneComponent {
			return []world.SceneComponent{placed(p, s.size, ahead), {Name: "gfx.mesh_instance", Fields: []world.SceneField{
				{ID: 1, Value: core.UUIDValue(s.mesh)}, {ID: 3, Value: core.Vec4Value([4]float32{.7, .7, .7, 1})}}}}
		}))
	}
	light := func(name string, kind uint64, lift, strength float32, turn mgl32.Quat) popupItem {
		it := add("light", name, lift, func(p vec) []world.SceneComponent {
			return []world.SceneComponent{placed(p, one, turn), {Name: "gfx.light", Fields: []world.SceneField{
				{ID: 1, Value: core.UintValue(kind)}, {ID: 3, Value: core.Float32Value(strength)}}}}
		})
		_, known := e.store().Types().ByID(gfx.SceneLightComponentID)
		it.off = !known
		return it
	}
	items = append(items, light("Point light", 0, 2.5, 8, ahead), light("Spot light", 1, 4, 30, down))
	sun := add("light", "Sun", 4, func(p vec) []world.SceneComponent {
		slant := mgl32.QuatBetweenVectors(vec{0, 0, -1}, vec{-.4, -1, -.3}.Normalize())
		return []world.SceneComponent{placed(p, one, slant), {Name: "gfx.sun", Fields: []world.SceneField{{ID: 3, Value: core.BoolValue(true)}}}}
	})
	sun.off = e.hasSun()
	marker := add("selection", "Empty marker", .5, func(p vec) []world.SceneComponent {
		return []world.SceneComponent{placed(p, one, ahead)}
	})
	marker.key = "Ctrl+N"
	land := popupItem{action{icon: "grid", label: "Terrain", off: !e.canAddLand()}, e.addLand}
	return append(items, sun, marker, land)
}

func (e *studio) added(id uuid.UUID, name string, err error) {
	if err != nil {
		e.fail(err)
		return
	}
	e.group = nil
	e.refresh(id)
	e.status = "Added " + strings.ToLower(name) + "    /    Drag it, or type its position"
}

// hasSun reports whether the scene has its one sun.
func (e *studio) hasSun() bool {
	st := e.store()
	for i := range st.Len() {
		if st.Has(st.At(i), gfx.SunComponentID) {
			return true
		}
	}
	return false
}

// freeName numbers a name that the scene already uses.
func (e *studio) freeName(base string) string {
	used := make(map[string]bool, len(e.nodes))
	for _, n := range e.nodes {
		used[n.name] = true
	}
	name := base
	for i := 2; used[name]; i++ {
		name = base + " " + strconv.Itoa(i)
	}
	return name
}

// placeFor is where a new object goes: lift above the floor under at, or
// without at above the first free place from the middle of the view.
func (e *studio) placeFor(at *image.Point, lift float32) (vec, error) {
	if at != nil {
		p, ok := e.floorAt(e.viewRect(e.size), *at)
		if ok {
			p[0], p[2] = e.snap(p[0]), e.snap(p[2])
			return e.lifted(p, lift), nil
		}
		// The sky: fall back to the middle of the view.
	}
	taken := func(p vec) bool {
		return slices.ContainsFunc(e.nodes, func(n node) bool { return n.land == nil && n.pose.Position.Sub(p).Len() < .5 })
	}
	p := vec{e.snap(e.view.focus[0]), 0, e.snap(e.view.focus[2])}
	for range len(e.nodes) + 1 {
		if q := e.lifted(p, lift); !taken(q) {
			return q, nil
		}
		p[0] += 1.5
	}
	return e.lifted(p, lift), nil
}

func (e *studio) lifted(p vec, lift float32) vec {
	h, ok := e.floorHeight(p[0], p[2])
	if !ok {
		h = floorLevel
	}
	p[1] = h + lift
	return p
}

func (e *studio) floorHeight(x, z float32) (float32, bool) {
	if m, ok := e.view.terrain(); ok {
		return m.Height(x, z)
	}
	return floorLevel, true
}

// floorAt finds the floor or the terrain under pt.
func (e *studio) floorAt(r image.Rectangle, pt image.Point) (vec, bool) {
	if p, ok := e.levelFloor(r, pt); ok {
		return p, true
	}
	y := float32(floorLevel)
	var at vec
	for range 6 {
		p, ok := e.view.ground(r, pt, y)
		if !ok || e.view.sight(p) > 200 {
			return vec{}, false
		}
		h, ok := e.floorHeight(p[0], p[2])
		if !ok {
			return vec{}, false
		}
		at = p
		if math.Abs(float64(h-y)) < .01 {
			break
		}
		y = h
	}
	return at, true
}

// canEditObjects says why the selection cannot be renamed, copied or deleted.
func (e *studio) canEditObjects() error {
	ids := e.selection()
	switch {
	case len(ids) == 0:
		return errors.New("select an object first")
	case e.play != nil:
		return errors.New("stop Play before editing the document")
	case e.program != nil:
		return errors.New("this scene comes from code")
	}
	for _, id := range ids {
		n, ok := e.find(id)
		switch {
		case !ok || n.key != "":
			return errors.New("the graph places this object: change the graph instead")
		case n.piece != nil:
			return errors.New("the room layout owns this object")
		case e.graph != nil && id == e.graph.host:
			return errors.New("this object holds the scene's graph")
		case e.scene.Document.IsInstance(id):
			return errors.New("this object belongs to a prefab")
		}
	}
	return nil
}

// deleteObjects removes the selection and everything under it, as one undo
// step, and selects what is next in the hierarchy.
func (e *studio) deleteObjects() (uuid.UUID, error) {
	id := e.current().id
	if err := e.canEditObjects(); err != nil {
		return id, err
	}
	name := e.current().name
	at := e.selected
	count, err := e.scene.Document.Delete(e.selection())
	if err != nil {
		return id, err
	}
	e.group = nil
	e.selected = at
	e.refresh(uuid.UUID{})
	e.status = "Deleted " + name + "    /    Ctrl+Z brings it back"
	if count > 1 {
		e.status = fmt.Sprintf("Deleted %d objects    /    Ctrl+Z brings them back", count)
	}
	return e.current().id, nil
}

// duplicateObjects copies the selection with everything under it, as one
// undo step. The copies stand beside the originals and become the selection.
func (e *studio) duplicateObjects() (uuid.UUID, error) {
	id := e.current().id
	if err := e.canEditObjects(); err != nil {
		return id, err
	}
	st := e.store()
	picked := e.selection()
	set := make(map[uuid.UUID]bool)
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
	var ids []uuid.UUID
	for i := range st.Len() {
		obj := st.At(i)
		if !set[st.ID(obj)] {
			continue
		}
		if st.Has(obj, gfx.SunComponentID) {
			return id, errors.New("a scene has one sun")
		}
		if n, ok := e.find(st.ID(obj)); ok && n.land != nil {
			return id, errors.New("a scene has one terrain")
		}
		ids = append(ids, st.ID(obj))
	}
	entities, err := e.scene.Document.Capture(ids)
	if err != nil {
		return id, err
	}
	step := e.besides(picked)
	sc := world.Scene{Entities: entities}
	fresh, err := sc.RemintChecked(uuid.NewV4, nil)
	if err != nil {
		return id, err
	}
	for i := range sc.Entities {
		old := ids[slices.IndexFunc(ids, func(id uuid.UUID) bool { return fresh[id] == sc.Entities[i].ID })]
		n, _ := e.find(old)
		if !slices.Contains(picked, old) || n.parent != (uuid.UUID{}) && set[n.parent] {
			continue
		}
		local := n.local.Add(step)
		if p, ok := e.find(n.parent); ok {
			// The step is in world axes; the position is not.
			by := p.pose.Rotation.Conjugate().Rotate(step)
			for axis := range 3 {
				if s := p.pose.Scale[axis]; s != 0 {
					by[axis] /= s
				}
			}
			local = n.local.Add(by)
		}
		parts := sc.Entities[i].Components
		for j := range parts {
			switch parts[j].Name {
			case "world.name":
				setFirst(&parts[j], core.TextValue(core.MustText(e.freeName(n.name))))
			case "world.transform":
				setFirst(&parts[j], core.Vec3Value(local))
			}
		}
	}
	if err := e.scene.Document.Replace("Duplicate", nil, sc.Entities); err != nil {
		return id, err
	}
	e.group = nil
	if len(picked) > 1 {
		for _, id := range picked {
			e.group = append(e.group, fresh[id])
		}
	}
	e.status = "Duplicated    /    Drag the copy into place"
	return fresh[id], nil
}

// setFirst sets field 1 of a captured component, which leaves out the fields
// that have their default.
func setFirst(c *world.SceneComponent, v core.Value) {
	for i, f := range c.Fields {
		if f.ID == 1 {
			c.Fields[i].Value = v
			return
		}
	}
	c.Fields = slices.Insert(c.Fields, 0, world.SceneField{ID: 1, Value: v})
}

// besides is the way from the selection to a free place at its side.
func (e *studio) besides(ids []uuid.UUID) vec {
	if e.flat {
		width := float64(1)
		for _, id := range ids {
			if n, ok := e.find(id); ok {
				width = max(width, float64(n.box.MaxX-n.box.MinX))
			}
		}
		return vec{float32(width), 0, 0}
	}
	lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	for _, id := range ids {
		if i := e.at(id); i >= 0 {
			a, b := e.view.bounds(&e.nodes[i])
			lo, hi = min(lo, a[0]), max(hi, b[0])
		}
	}
	return vec{float32(math.Ceil(float64(max(.5, hi-lo)*4)-.01)) / 4, 0, 0}
}

// beginRename asks for a name of the selected object.
func (e *studio) beginRename() {
	if err := e.canEditObjects(); err != nil {
		e.fail(err)
		return
	}
	doc, n := e.scene.Document, e.current()
	d := &dialogueDraft{label: strings.ToLower(e.what(n)), note: "Shown in the hierarchy. Links to this object stay."}
	d.values[0] = n.name
	d.rename = func(name string) error {
		if name == "" {
			return errors.New("Type a name.")
		}
		text, err := core.NewText(name)
		if err != nil {
			return err
		}
		if e.scene.Document != doc {
			return errors.New("The scene changed. Close this and try again.")
		}
		st := e.store()
		obj, ok := st.Lookup(n.id)
		if !ok {
			return errors.New("The object is gone.")
		}
		if st.Has(obj, world.NameComponentID) {
			err = doc.Edit("Rename", core.SetField(n.id, world.NameComponentID, 1, core.TextValue(text)))
		} else {
			var es []world.SceneEntity
			if es, err = doc.Capture([]uuid.UUID{n.id}); err == nil {
				es[0].Components = append(es[0].Components, world.SceneComponent{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(text)}}})
				err = doc.Replace("Rename", []uuid.UUID{n.id}, es)
			}
		}
		if err != nil {
			return err
		}
		e.status = "Renamed    /    " + name
		e.refresh(n.id)
		e.remember()
		e.redraw()
		return nil
	}
	d.focus(0)
	e.char.draft = d
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

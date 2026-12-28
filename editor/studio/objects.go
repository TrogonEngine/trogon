package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/map2d"
	"github.com/trogonengine/trogon/render/shapes"
)

// The engine's own meshes, which every game can draw. They reach 1 m from
// their centre, so that a scale of one half makes a cube of 1 m.
var basicShapes = []struct {
	name string
	mesh uuid.UUID
	size vec
	lift float32 // of the centre over the floor
	tone [4]float32
}{
	{"Cube", uuid.UUID(shapes.MeshGUID(shapes.Cube)), vec{.5, .5, .5}, .5, [4]float32{.7, .7, .7, 1}},
	{"Sphere", uuid.UUID(shapes.MeshGUID(shapes.Sphere)), vec{.5, .5, .5}, .5, [4]float32{.7, .7, .7, 1}},
	{"Floor", uuid.UUID(shapes.MeshGUID(shapes.Floor)), vec{5, 1, 5}, 0, [4]float32{.2, .21, .22, 1}}, // as in a new scene: a lighter one is white in the sun
}

var roleNames = map[map2d.Role]string{map2d.Solid: "Tile", map2d.Goal: "Goal", map2d.Player: "Player", map2d.Unsupported: "Unsupported collider"}

// floorLevel is the top of the viewport's grid: height 0, so that Y of an
// object tells how high it is.
const floorLevel = 0

// openMenu shows what can be done with node i, or with the place at pt if i
// is negative.
func (e *studio) openMenu(i int, pt image.Point) {
	if !e.canMenu() {
		return
	}
	if i < 0 {
		items := append(e.addItems(&pt), e.viewItems(pt)...)
		if e.clip != nil {
			items = append(e.clipItems(pt, false), items...)
		}
		e.showAdd("Add here", pt, items)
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
		e.menu.raw = len(ids) < 2
		return
	}
	fixed := e.editObjects(true) != nil
	items = append(items,
		popupItem{action{icon: "text", label: "Rename", key: "F2", off: fixed}, e.beginRename},
		popupItem{action{icon: "copy", label: "Duplicate", key: "Ctrl+D", off: fixed}, func() { e.runByID("edit.duplicate") }})
	items = append(items, e.clipItems(pt, true)...)
	items = append(items, e.arrangeItems(pt)...)
	if solid, falls := e.solidParts(); !e.flat && !fixed && !n.camera && n.light == nil && n.sun == nil {
		if !solid && len(e.withMesh(ids)) > 0 {
			items = append(items, popupItem{action{icon: "cube", label: "Make it solid"}, func() { e.runByID("object.solid") }})
		}
		if !falls && len(e.withMesh(ids)) > 0 {
			items = append(items, popupItem{action{icon: "import-asset", label: "Make it fall"}, func() { e.runByID("object.fall") }})
		}
	}
	items = append(items, e.treeItems()...)
	items = append(items, e.prefabItems()...)
	items = append(items,
		popupItem{action{icon: "trash", label: "Delete", key: "Del", off: fixed || e.deletable() != nil}, func() { e.execute(platform.KeyDelete, false) }})
	items = append(items, popupItem{action{icon: "more-options", label: "More", rule: true}, func() { e.moreObjectMenu(pt) }})
	e.showMenu(title, pt, items)
	e.menu.raw = len(ids) < 2
}

// addMenu opens the list of new objects next to its button.
func (e *studio) addMenu(at image.Point) { e.showAdd(addTitle, at, e.addItems(nil)) }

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
		return append(items, popupItem{action{icon: "grid", label: "Tile map", key: "Ctrl+M"}, func() {
			id, err := e.addTileMap()
			e.added(id, "Tile map", err)
		}})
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
	for i, s := range basicShapes {
		items = append(items, add([]string{"cube", "cube", "grid"}[i], s.name, s.lift, func(p vec) []world.SceneComponent {
			return []world.SceneComponent{placed(p, s.size, ahead), {Name: "gfx.mesh_instance", Fields: []world.SceneField{
				{ID: 1, Value: core.UUIDValue(s.mesh)}, {ID: 3, Value: core.Vec4Value(s.tone)}}}}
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
	marker := add("selection", "Empty", .5, func(p vec) []world.SceneComponent {
		return []world.SceneComponent{placed(p, one, ahead)}
	})
	marker.key = "Ctrl+N"
	land := popupItem{action{icon: "grid", label: "Terrain", off: !e.canAddLand()}, e.addLand}
	return append(items, sun, e.cameraItem(at), e.playerItem(at), marker, land)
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
func (e *studio) freeName(base string) string { return e.freeNames()(base) }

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
func (e *studio) canEditObjects() error { return e.editObjects(false) }

// editObjects is canEditObjects, and with prefabs it also allows a prefab
// that is selected as a whole.
func (e *studio) editObjects(prefabs bool) error {
	ids := e.selection()
	switch {
	case len(ids) == 0:
		return errors.New("select an object first")
	case e.play != nil:
		return errors.New("stop Play before editing the document")
	case e.program != nil:
		return errors.New("this scene comes from code")
	}
	find := e.lookup()
	for _, id := range ids {
		n, ok := find(id)
		switch {
		case !ok || n.key != "":
			return errors.New("the graph places this object: change the graph instead")
		case n.piece != nil:
			return errors.New("the room layout owns this object")
		case e.graph != nil && id == e.graph.host:
			return errors.New("this object holds the scene's graph")
		case e.scene.Document.IsInstance(id) && !(prefabs && e.isPrefabRoot(id)):
			return errors.New("this object belongs to a prefab")
		}
	}
	return nil
}

// deleteObjects removes the selection and everything under it, as one undo
// step, and selects what is next in the hierarchy.
func (e *studio) deleteObjects() (uuid.UUID, error) {
	id := e.current().id
	if err := e.editObjects(true); err != nil {
		return id, err
	}
	if err := e.deletable(); err != nil {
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
	if e.anyPrefab(e.selection()) {
		return e.duplicatePrefabs()
	}
	if err := e.canEditObjects(); err != nil {
		return id, err
	}
	picked := e.selection()
	ids, set, sun, land := e.withParts(picked)
	switch {
	case sun:
		return id, errors.New("a scene has one sun")
	case land:
		return id, errors.New("a scene has one terrain")
	}
	entities, err := e.scene.Document.Capture(ids)
	if err != nil {
		return id, err
	}
	step := e.besides(picked)
	sc := world.Scene{Entities: entities}
	fresh, err := sc.RemintChecked(uuid.NewV7, nil)
	if err != nil {
		return id, err
	}
	unguard(sc.Entities)
	freeName, find := e.freeNames(), e.lookup()
	from, chosen := make(map[uuid.UUID]uuid.UUID, len(ids)), make(map[uuid.UUID]bool, len(picked))
	for _, id := range ids {
		from[fresh[id]] = id
	}
	for _, id := range picked {
		chosen[id] = true
	}
	for i := range sc.Entities {
		old := from[sc.Entities[i].ID]
		n, _ := find(old)
		if !chosen[old] || n.parent != (uuid.UUID{}) && set[n.parent] {
			continue
		}
		local := n.local.Add(step)
		if p, ok := find(n.parent); ok {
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
				setFirst(&parts[j], core.TextValue(core.MustText(freeName(n.name))))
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
	find := e.lookup()
	if e.flat {
		width := float64(1)
		for _, id := range ids {
			if n, ok := find(id); ok {
				width = max(width, float64(n.box.MaxX-n.box.MinX))
			}
		}
		return vec{float32(width), 0, 0}
	}
	lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	for _, id := range ids {
		if n, ok := find(id); ok {
			a, b := e.view.bounds(&n)
			lo, hi = min(lo, a[0]), max(hi, b[0])
		}
	}
	return vec{float32(math.Ceil(float64(max(.5, hi-lo)*4)-.01)) / 4, 0, 0}
}

// beginRename asks for a name of the selected object.
func (e *studio) beginRename() {
	if err := e.editObjects(true); err != nil {
		e.fail(err)
		return
	}
	if len(e.selection()) > 1 {
		e.renameSeveral()
		return
	}
	doc, n := e.scene.Document, e.current()
	d := &dialogueDraft{label: strings.ToLower(e.what(n)), note: "Shown in the hierarchy. Links to this object stay."}
	d.values[0] = n.name
	d.rename = func(name string) error {
		return e.renameObject(doc, n.id, name)
	}
	d.focus(0)
	e.char.draft = d
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

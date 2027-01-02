package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// commonState belongs to the shortcuts for common work.
type commonState struct {
	again func() // what Repeat does
	what  string // in words
	array arrayBody
}

// repeatable notes what Repeat does the next time.
func (e *studio) repeatable(what string, do func()) { e.common.again, e.common.what = do, what }

func (e *studio) canRepeat() error {
	switch {
	case e.common.again == nil:
		return errors.New("do something first, such as adding an object")
	case e.play != nil:
		return errors.New("stop Play first")
	}
	return nil
}

func (e *studio) repeatLast() {
	what := e.common.what
	e.status = ""
	before := e.failed
	e.common.again()
	if e.status == "" || e.failed == before && e.status != e.failed {
		e.status = "Repeated: " + strings.ToLower(what)
	}
	e.remember()
	e.redraw()
}

// repeats lists the commands that Repeat may run again. The others look at
// something, or undo.
func repeats(c *command) bool {
	switch c.group {
	case "Add", "Move", "Objects":
		return c.id != "add.open" && c.id != "object.repeat"
	}
	return c.id == "edit.duplicate" || c.id == "edit.paste" || c.id == "edit.drop"
}

// edited ends an edit of objects: it selects id and reports err.
func (e *studio) edited(id uuid.UUID, err error, status string) {
	if err != nil {
		e.fail(err)
	} else {
		e.status = status
	}
	e.refresh(id)
	e.remember()
	e.redraw()
}

// withMesh lists what has a mesh of its own in ids and under them.
func (e *studio) withMesh(ids []uuid.UUID) []uuid.UUID {
	all, _, _, _ := e.withParts(ids)
	return slices.DeleteFunc(all, func(id uuid.UUID) bool {
		n, ok := e.find(id)
		return !ok || n.mesh.Mesh == (uuid.UUID{}) || e.scene.Document.IsInstance(id)
	})
}

// fit is a collider with the shape of a mesh. What may fall cannot have the
// shape of any mesh, so it gets the hull around it.
func (e *studio) fit(n node, falls bool) world.SceneComponent {
	field := func(id core.FieldID, v core.Value) world.SceneField { return world.SceneField{ID: id, Value: v} }
	c := world.SceneComponent{Name: "physics.collider"}
	center, half := vec{}, vec{1, 1, 1}
	s := e.view.meshes.get(n.mesh.Mesh)
	if s.ok {
		center, half = s.center, s.half
	} else if n.mesh.Mesh == basicShapes[2].mesh {
		half[1] = 0
	}
	thin := false
	for k := range 3 {
		thin = thin || half[k] < .01
	}
	switch {
	case n.mesh.Mesh == basicShapes[1].mesh:
		c.Fields = []world.SceneField{field(1, core.UintValue(uint64(physics.ShapeSphere))), field(4, core.Float32Value(1))}
	case n.mesh.Mesh == basicShapes[0].mesh || thin:
		for k := range 3 {
			if half[k] < .01 {
				// The top stays where it is drawn.
				size := max(1e-3, float32(1))
				if a := n.pose.Scale[k]; a != 0 {
					size = max(1e-3, a)
				}
				center[k], half[k] = center[k]-.05/size, .05/size
			}
		}
		c.Fields = []world.SceneField{field(1, core.UintValue(uint64(physics.ShapeBox))), field(2, core.Vec3Value(center)), field(3, core.Vec3Value(half))}
	default:
		shape := physics.ShapeMesh
		if falls {
			shape = physics.ShapeHull
		}
		c.Fields = []world.SceneField{field(1, core.UintValue(uint64(shape))), field(10, core.UUIDValue(n.mesh.Mesh))}
	}
	return c
}

// around is a box collider around everything that ids draws, in the space of
// n.
func (e *studio) boxAround(n node, ids []uuid.UUID) world.SceneComponent {
	back := n.pose.Rotation.Conjugate()
	var lo, hi vec
	for i, id := range ids {
		m, _ := e.find(id)
		for j, p := range e.view.solid(&m).points() {
			q := back.Rotate(p.Sub(n.pose.Position))
			for k := range 3 {
				if s := n.pose.Scale[k]; s != 0 {
					q[k] /= s
				}
				if i == 0 && j == 0 {
					lo[k], hi[k] = q[k], q[k]
				}
				lo[k], hi[k] = min(lo[k], q[k]), max(hi[k], q[k])
			}
		}
	}
	half := hi.Sub(lo).Mul(.5)
	for k := range 3 {
		half[k] = max(half[k], .01)
	}
	return world.SceneComponent{Name: "physics.collider", Fields: []world.SceneField{
		{ID: 1, Value: core.UintValue(uint64(physics.ShapeBox))}, {ID: 2, Value: core.Vec3Value(lo.Add(hi).Mul(.5))}, {ID: 3, Value: core.Vec3Value(half)}}}
}

// collide puts a collider on a captured entity. The layers and the motion of
// one that is there stay.
func (w entityEdit) collide(c world.SceneComponent) {
	for _, old := range *w.parts {
		if old.Name != c.Name {
			continue
		}
		for _, f := range old.Fields {
			if f.ID >= 6 && f.ID <= 9 {
				c.Fields = append(c.Fields, f)
			}
		}
	}
	slices.SortFunc(c.Fields, func(a, b world.SceneField) int { return int(a.ID) - int(b.ID) })
	w.put(c)
}

// editEntities rewrites ids as one undo step.
func (e *studio) editEntities(label string, ids []uuid.UUID, fn func(id uuid.UUID, w entityEdit) error) error {
	doc := e.scene.Document
	entities, err := doc.Capture(ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := fn(id, entityParts(entities, id)); err != nil {
			return err
		}
	}
	return doc.Replace(label, ids, entities)
}

func (e *studio) makeSolid() {
	id, err := e.current().id, e.canEditObjects()
	var ids []uuid.UUID
	if err == nil {
		if ids = e.withMesh(e.selection()); len(ids) == 0 {
			err = errors.New("select something with a mesh first")
		}
	}
	if err == nil {
		err = e.lockedAmong(ids)
	}
	if err == nil {
		err = e.editEntities("Make solid", ids, func(id uuid.UUID, w entityEdit) error {
			n, _ := e.find(id)
			w.collide(e.fit(n, w.has("physics.body")))
			return nil
		})
	}
	e.edited(id, err, "Solid    /    "+count(len(ids))+" now stops players and bodies")
}

func (e *studio) makeFall() {
	id, err := e.current().id, e.canEditObjects()
	ids := e.topmost(e.selection())
	if err == nil {
		err = e.lockedAmong(ids)
	}
	if err == nil {
		err = e.editEntities("Make it fall", ids, func(id uuid.UUID, w entityEdit) error {
			n, _ := e.find(id)
			meshes := e.withMesh([]uuid.UUID{id})
			switch {
			case n.mesh.Mesh != (uuid.UUID{}):
				w.collide(e.fit(n, true))
			case len(meshes) > 0:
				w.collide(e.boxAround(n, meshes))
			case !w.has("physics.collider"):
				return fmt.Errorf("%s has no mesh to give it a shape", n.name)
			}
			if !w.has("physics.body") {
				w.put(world.SceneComponent{Name: "physics.body"})
			}
			return nil
		})
	}
	status := "It falls in Play    /    What it lands on must be solid too"
	if len(ids) > 1 {
		status = "They fall in Play    /    What they land on must be solid too"
	}
	e.edited(id, err, status)
}

// solidParts reports whether each mesh of the selection has a collider, and
// whether each object has a body.
func (e *studio) solidParts() (solid, falls bool) {
	st, ids := e.store(), e.selection()
	has := func(ids []uuid.UUID, c core.ComponentID) bool {
		return len(ids) > 0 && !slices.ContainsFunc(ids, func(id uuid.UUID) bool {
			obj, ok := st.Lookup(id)
			return !ok || !st.Has(obj, c)
		})
	}
	return has(e.withMesh(ids), physics.ColliderComponentID), has(ids, physics.RigidBodyComponentID)
}

func (e *studio) hasPlayer3D() bool {
	st := e.store()
	for i := range st.Len() {
		if st.Has(st.At(i), physics.CharacterBodyComponentID) {
			return true
		}
	}
	return false
}

// addPlayer3D adds somebody to walk through the scene: a body, how it moves
// and a camera at its eyes. The floor below becomes solid with it.
func (e *studio) addPlayer3D(at *image.Point) (uuid.UUID, error) {
	id := e.current().id
	switch {
	case e.play != nil:
		return id, errors.New("stop Play before editing the document")
	case e.program != nil:
		return id, errors.New("this scene comes from code")
	case e.flat:
		return id, errors.New("this player is for the 3D view")
	case e.hasPlayer3D():
		return id, errors.New("the scene has a player already")
	}
	p, err := e.placeFor(at, 0)
	if err != nil {
		return id, err
	}
	b := physics.DefaultCharacterBody()
	tall := b.Height + 2*b.Radius
	var floor uuid.UUID
	top, _, _ := e.surfaceUnder(span{p.Sub(vec{b.Radius, 0, b.Radius}), p.Add(vec{b.Radius, tall, b.Radius})}, func(uuid.UUID) bool { return false })
	p[1] = max(p[1], top)
	st := e.store()
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.mesh.Mesh == (uuid.UUID{}) || n.key != "" || n.piece != nil || n.hidden || n.locked || e.scene.Document.IsInstance(n.id) {
			continue
		}
		lo, hi := e.view.bounds(n)
		if obj, ok := st.Lookup(n.id); !ok || st.Has(obj, physics.ColliderComponentID) || p[0] < lo[0] || p[0] > hi[0] || p[2] < lo[2] || p[2] > hi[2] {
			continue
		}
		if h, ok := e.view.solid(n).top(p[0]-.01, p[0]+.01, p[2]-.01, p[2]+.01); ok && h > p[1]-.05 && h < p[1]+.05 {
			floor = n.id
		}
	}
	name := func(s string) world.SceneComponent {
		return world.SceneComponent{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(e.freeName(s)))}}}
	}
	turn := mgl32.QuatRotate(e.view.yaw, vec{0, 1, 0})
	player, eyes := uuid.NewV7(), uuid.NewV7()
	entities := []world.SceneEntity{
		{ID: player, Components: []world.SceneComponent{name("Player"),
			{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(p)}, {ID: 2, Value: core.QuatValue(turn.V.Vec4(turn.W))}}},
			{Name: "physics.character"}, {Name: "map2d.movement"}}},
		{ID: eyes, Components: []world.SceneComponent{name("Player camera"),
			{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(vec{0, tall * .9, 0})}}},
			{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(player)}}},
			{Name: "gfx.camera"}}},
	}
	var out []uuid.UUID
	e.status = "Added player    /    Press Play and walk with W A S D"
	if floor != (uuid.UUID{}) {
		more, err := e.scene.Document.Capture([]uuid.UUID{floor})
		if err != nil {
			return id, err
		}
		n, _ := e.find(floor)
		entityParts(more, floor).collide(e.fit(n, false))
		entities, out = append(entities, more...), []uuid.UUID{floor}
		e.status = "Added player, and made " + n.name + " solid to stand on    /    Press Play and walk with W A S D"
	} else if _, land := e.view.terrain(); !land && !e.standsOnSolid(p) {
		e.status = "Added player    /    There is nothing solid below: select a floor and choose Make it solid"
	}
	if err := e.scene.Document.Replace("Add player", out, entities); err != nil {
		return id, err
	}
	e.group = nil
	return player, nil
}

func (e *studio) standsOnSolid(p vec) bool {
	st := e.store()
	for i := range e.nodes {
		n := &e.nodes[i]
		if obj, ok := st.Lookup(n.id); ok && st.Has(obj, physics.ColliderComponentID) {
			if lo, hi := e.view.bounds(n); p[0] >= lo[0] && p[0] <= hi[0] && p[2] >= lo[2] && p[2] <= hi[2] && lo[1] <= p[1]+.1 {
				return true
			}
		}
	}
	return false
}

func (e *studio) playerItem(at *image.Point) popupItem {
	return popupItem{action{icon: "person", label: "Player", off: e.hasPlayer3D()}, func() {
		id, err := e.addPlayer3D(at)
		e.edited(id, err, e.status)
	}}
}

// replaceMenu asks for what stands in for the selected objects.
func (e *studio) replaceMenu(at image.Point) {
	if err := e.canReplace(); err != nil {
		e.fail(err)
		return
	}
	l := &listBox{hint: "Search", none: "Nothing by that name"}
	for i, s := range basicShapes {
		l.items = append(l.items, listItem{icon: []string{"cube", "cube", "grid"}[i], label: s.name, words: addWords[s.name], do: func() {
			do := func() { e.replaceWithShape(i) }
			e.repeatable("Replace with "+s.name, do)
			do()
		}})
	}
	if e.library != nil {
		for _, m := range e.library.models {
			l.items = append(l.items, listItem{icon: "cube", label: modelName(m), note: path.Dir(m), do: func() {
				do := func() { e.replaceWithModel(m) }
				e.repeatable("Replace with "+modelName(m), do)
				do()
			}})
		}
		for _, it := range e.library.prefabs {
			name := prefabFileName(it.Path)
			l.items = append(l.items, listItem{icon: assetKinds[prefabKind].icon, label: name, note: "Prefab", do: func() {
				do := func() { e.replaceWithPrefab(it) }
				e.repeatable("Replace with "+name, do)
				do()
			}})
		}
	}
	e.showBody("Replace "+count(len(e.selection()))+" with", at, l)
}

func (e *studio) canReplace() error {
	if err := e.canEditObjects(); err != nil {
		return err
	}
	return e.deletable()
}

func (e *studio) replaceWithShape(i int) {
	err := e.canReplace()
	ids := e.topmost(e.selection())
	if err == nil {
		s := basicShapes[i]
		err = e.editEntities("Replace", ids, func(id uuid.UUID, w entityEdit) error {
			if !w.has("gfx.mesh_instance") {
				w.set("world.transform", 3, core.Vec3Value(s.size))
			}
			w.put(world.SceneComponent{Name: "gfx.mesh_instance", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(s.mesh)}, {ID: 3, Value: core.Vec4Value(s.tone)}}})
			return nil
		})
	}
	e.edited(e.current().id, err, "Replaced "+count(len(ids))+" with "+basicShapes[i].name)
}

// replaceWithModel reads the model first, off the UI thread.
func (e *studio) replaceWithModel(file string) {
	if err := e.canReplace(); err != nil {
		e.fail(err)
		return
	}
	scene, ids := e.scene, e.topmost(e.selection())
	lib, post := e.library, e.view.w.App().Post
	e.status = "Loading " + path.Base(file)
	if err := lib.group.Go("replace", func(ctx context.Context) error {
		m, err := lib.load(ctx, file)
		return post(func() {
			if err == nil && e.scene != scene {
				err = errors.New("the scene changed before the model was ready")
			}
			if err == nil {
				err = e.replaceWith(ids, m.name, func() []world.SceneEntity { return modelEntities(m.name, m.model, vec{}) })
			}
			e.edited(e.current().id, err, "Replaced "+count(len(ids))+" with "+m.name)
		})
	}); err != nil {
		e.fail(err)
	}
}

// replaceWithPrefab puts a copy of a prefab where each object stood.
func (e *studio) replaceWithPrefab(item browser.Item) {
	if err := e.canReplace(); err != nil {
		e.fail(err)
		return
	}
	m, _, err := e.readPrefab(item)
	ids := e.topmost(e.selection())
	var first uuid.UUID
	if err == nil && (m.prefab.sun || m.prefab.land) {
		err = fmt.Errorf("%s has the sun or the terrain of a scene: drag it in instead", m.name)
	}
	if err == nil {
		gone, _, _, _ := e.withParts(ids)
		in := make([]world.Instance, len(ids))
		for i, id := range ids {
			n, _ := e.find(id)
			in[i] = world.Instance{ID: uuid.NewV7(), Prefab: m.prefab.id, Parent: n.parent}
			for root, own := range m.prefab.roots {
				document.SetOverride(&in[i], root, "world.transform", "position", core.Vec3Value(n.local.Add(n.turn.Rotate(own))))
				if len(m.prefab.roots) == 1 {
					document.SetOverride(&in[i], root, "world.transform", "rotation", core.QuatValue(n.turn.V.Vec4(n.turn.W)))
				}
			}
		}
		err = e.scene.Document.ReplaceWithInstances("Replace with "+m.name, gone, in)
		if err == nil {
			for _, id := range e.scene.Document.InstanceMembers(in[0].ID) {
				if e.isPrefabRoot(id) {
					first = id
				}
			}
		}
	}
	if err != nil {
		first = e.current().id
	}
	e.edited(first, err, "Replaced "+count(len(ids))+" with "+m.name)
}

// replaceWith puts what fresh makes in the places of ids. The new objects
// take over their IDs and names, so that links to them stay.
func (e *studio) replaceWith(ids []uuid.UUID, name string, fresh func() []world.SceneEntity) error {
	if err := e.canReplace(); err != nil {
		return err
	}
	gone, _, _, _ := e.withParts(ids)
	old, err := e.scene.Document.Capture(ids)
	if err != nil {
		return err
	}
	var entities []world.SceneEntity
	for _, id := range ids {
		parts := fresh()
		if len(parts) == 0 {
			return fmt.Errorf("%s holds no meshes or lights", name)
		}
		root := parts[0].ID
		for i := range parts {
			if parts[i].ID == root {
				parts[i].ID = id
			}
			w := entityEdit{&parts[i].Components}
			for _, c := range parts[i].Components {
				if c.Name == "world.parent" && len(c.Fields) > 0 && c.Fields[0].Value.UUID() == root {
					w.set("world.parent", 1, core.UUIDValue(id))
				}
			}
		}
		was, now := entityParts(old, id), entityEdit{&parts[0].Components}
		for _, c := range *was.parts {
			switch c.Name {
			case "world.name", "world.parent", "world.sibling_order", "world.editor_info":
				now.put(c)
			}
		}
		// A shape of Studio is a mesh made small; its scale means nothing for
		// a model, which has the size of its file.
		n, _ := e.find(id)
		now.set("world.transform", 1, core.Vec3Value(n.local))
		now.set("world.transform", 2, core.QuatValue(n.turn.V.Vec4(n.turn.W)))
		if n.mesh.Mesh != basicShapes[0].mesh && n.mesh.Mesh != basicShapes[1].mesh && n.mesh.Mesh != basicShapes[2].mesh {
			now.set("world.transform", 3, core.Vec3Value(n.size))
		}
		entities = append(entities, parts...)
	}
	return e.scene.Document.Replace("Replace", gone, entities)
}

// pastePose gives the selected objects the position, the turn or the size of
// the copied one.
func (e *studio) pastePose(what string) {
	id, err := e.current().id, e.canEditObjects()
	switch {
	case err != nil:
	case e.clip == nil:
		err = errors.New("copy an object first")
	default:
		err = e.lockedAmong(e.selection())
	}
	if err == nil {
		from, ids := e.clip.roots[e.clip.anchor].pose, e.selection()
		picked, after := idSet(ids), make(map[uuid.UUID]world.GlobalTransform)
		// pose is where an object is after the paste: one above it may be in
		// the selection too, and takes it along.
		var pose func(id uuid.UUID) world.GlobalTransform
		pose = func(id uuid.UUID) world.GlobalTransform {
			if to, ok := after[id]; ok {
				return to
			}
			n, _ := e.find(id)
			to := n.pose
			after[id] = to // should the parents form a loop
			if up, ok := e.find(n.parent); ok {
				if now := pose(n.parent); now != up.pose {
					to = world.Compose(now, world.Transform{Position: n.local, Rotation: n.turn, Scale: n.size})
				}
			}
			if picked[id] {
				switch what {
				case "position":
					to.Position = from.Position
				case "rotation":
					to.Rotation = from.Rotation
				case "scale":
					to.Scale = from.Scale
				}
			}
			after[id] = to
			return to
		}
		err = e.editEntities("Paste "+what, ids, func(id uuid.UUID, w entityEdit) error {
			n, _ := e.find(id)
			to := pose(id)
			local := world.Transform(to)
			if _, ok := e.find(n.parent); ok {
				var err error
				if local, _, err = world.KeepWorld(pose(n.parent), to); err != nil {
					return err
				}
			}
			field := map[string]core.FieldID{"position": 1, "rotation": 2, "scale": 3}[what]
			v, _ := local.GetField(field)
			w.set("world.transform", field, v)
			return nil
		})
	}
	e.edited(id, err, "Pasted the "+what+" of "+e.clipLabel())
}

func (e *studio) clipLabel() string {
	if e.clip == nil {
		return ""
	}
	return e.clip.roots[e.clip.anchor].name
}

// inOrder sorts ids as the hierarchy shows them.
func (e *studio) inOrder(ids []uuid.UUID) []uuid.UUID {
	order, _ := e.sceneOrder()
	set := idSet(ids)
	var out []uuid.UUID
	for _, i := range order {
		if set[e.nodes[i].id] {
			out = append(out, e.nodes[i].id)
		}
	}
	return out
}

// renameSeveral asks for one name and numbers it down the hierarchy.
func (e *studio) renameSeveral() {
	ids := e.inOrder(e.selection())
	doc := e.scene.Document
	d := &dialogueDraft{heading: "Rename " + count(len(ids)), note: "They get a number each, in the order of the hierarchy."}
	base := strings.TrimRight(e.current().name, "0123456789")
	if d.values[0] = strings.TrimSpace(base); d.values[0] == "" {
		d.values[0] = "Object"
	}
	d.rename = func(name string) error {
		if name == "" {
			return errors.New("Type a name.")
		}
		if e.scene.Document != doc {
			return errors.New("The scene changed. Close this and try again.")
		}
		i := 0
		err := e.editEntities("Rename", ids, func(_ uuid.UUID, w entityEdit) error {
			i++
			text, err := core.NewText(name + " " + strconv.Itoa(i))
			if err == nil {
				w.put(world.SceneComponent{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(text)}}})
			}
			return err
		})
		if err == nil {
			e.edited(e.current().id, nil, fmt.Sprintf("Renamed    /    %s 1 to %s %d", name, name, len(ids)))
		}
		return err
	}
	d.focus(0)
	e.char.draft = d
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

// sameMenu lists what the current object has that others may have too.
func (e *studio) sameMenu(at image.Point) {
	n, st := e.current(), e.store()
	obj, ok := st.Lookup(n.id)
	if !ok || e.none() {
		e.fail(errors.New("select an object first"))
		return
	}
	l := &listBox{hint: "Search", none: "Nothing by that name"}
	add := func(icon, label, status string, test func(world.Entity) bool) {
		var ids []uuid.UUID
		for _, m := range e.nodes {
			if o, ok := st.Lookup(m.id); ok && test(o) {
				ids = append(ids, m.id)
			}
		}
		l.items = append(l.items, listItem{icon: icon, label: label, note: strconv.Itoa(len(ids)), do: func() {
			e.selectIDs(ids)
			e.status = "Selected " + count(len(ids)) + " with " + status
		}})
	}
	mesh := func(o world.Entity) *gfx.MeshInstance {
		m, _ := st.Get(o, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		return m
	}
	if m := mesh(obj); m != nil {
		want := *m
		add("cube", "Same mesh", "the same mesh", func(o world.Entity) bool { m := mesh(o); return m != nil && m.Mesh == want.Mesh })
		add("shaded-lit", "Same material", "the same material", func(o world.Entity) bool {
			m := mesh(o)
			return m != nil && m.Material == want.Material && (want.Material != (uuid.UUID{}) || m.Color == want.Color)
		})
	}
	for i := range st.Types().Len() {
		ct := st.Types().At(i)
		switch ct.ID() {
		case world.TransformComponentID, world.GlobalTransformComponentID, world.NameComponentID, world.EditorInfoComponentID, world.SiblingOrderComponentID, world.ParentComponentID:
			continue
		}
		if st.Has(obj, ct.ID()) {
			name := partName(ct.Name())
			add("settings", "Has "+strings.ToLower(name), name, func(o world.Entity) bool { return st.Has(o, ct.ID()) })
		}
	}
	if len(l.items) == 0 {
		e.fail(errors.New("this object has no mesh and no components to look for"))
		return
	}
	e.showBody("Select all with", at, l)
}

// selectIDs makes ids the selection, the last one current.
func (e *studio) selectIDs(ids []uuid.UUID) {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return e.at(id) < 0 })
	if len(ids) == 0 {
		return
	}
	e.group = nil
	if len(ids) > 1 {
		e.group = ids
	}
	e.refresh(ids[len(ids)-1])
	e.tree.reveal = true
	e.remember()
	e.redraw()
}

// moreObjectMenu holds what the menu of an object has no room for.
func (e *studio) moreObjectMenu(at image.Point) {
	fixed := e.canEditObjects() != nil
	items := []popupItem{
		{action{icon: "copy", label: "Duplicate in a row or grid", off: fixed || e.flat}, func() { e.arrayMenu(at) }},
		{action{icon: "refresh", label: "Replace with", off: fixed}, func() { e.replaceMenu(at) }},
		{action{icon: "selection", label: "Select all with the same"}, func() { e.sameMenu(at) }},
		{action{icon: "favorite", label: "Named selections"}, func() { e.setsMenu(at) }},
		{action{icon: "flag", label: "Colour mark", off: fixed}, func() { e.colourMenu(at) }},
	}
	for i, what := range []string{"position", "rotation", "scale"} {
		items = append(items, popupItem{action{icon: []string{"move-tool", "rotate-tool", "scale-tool"}[i], label: "Paste only the " + what, off: fixed || e.clip == nil, rule: i == 0}, func() {
			e.repeatable("Paste only the "+what, func() { e.pastePose(what) })
			e.pastePose(what)
		}})
	}
	if e.win != nil && len(e.selection()) == 1 {
		n := e.current()
		items = append(items, popupItem{action{icon: "copy", label: "Copy ID", rule: true}, func() {
			e.status = "Copied ID    /    " + n.id.String()
			if err := e.win.ClipboardWrite(n.id.String()); err != nil {
				e.fail(err)
			}
		}})
	}
	e.showMenu("More", at, items)
}

func (e *studio) menuCorner() image.Point {
	if e.mouse.In(e.viewRect(e.size)) {
		return e.mouse
	}
	r := e.viewRect(e.size)
	return image.Pt((r.Min.X+r.Max.X)/2-130, r.Min.Y+60)
}

// An arrayBody asks how many copies go along each axis, and how far apart.
type arrayBody struct {
	count [3]int
	step  [3]float32
	at    int    // the field that takes the keys: axis*2, and 1 more for the distance
	typed string // over the field
	bad   string
}

const maxArray = 1000

func (e *studio) arrayMenu(at image.Point) {
	if err := e.canEditObjects(); err != nil {
		e.fail(err)
		return
	}
	a := &e.common.array
	if a.count == ([3]int{}) {
		a.count = [3]int{3, 1, 1}
	}
	// The distance is the size of the selection, so that copies stand side by
	// side.
	var lo, hi vec
	for i, id := range e.withMesh(e.selection()) {
		n, _ := e.find(id)
		l, h := e.view.bounds(&n)
		for k := range 3 {
			if i == 0 {
				lo[k], hi[k] = l[k], h[k]
			}
			lo[k], hi[k] = min(lo[k], l[k]), max(hi[k], h[k])
		}
	}
	for k := range 3 {
		if a.step[k] = float32(int((hi[k]-lo[k])*100+.5)) / 100; a.step[k] < .01 {
			a.step[k] = 1
		}
	}
	a.at, a.typed, a.bad = 0, "", ""
	e.showBody("Duplicate in a row or grid", at, a)
}

func (a *arrayBody) total() int { return a.count[0] * a.count[1] * a.count[2] }

// take reads what was typed over the current field.
func (a *arrayBody) take() bool {
	if a.typed == "" {
		return true
	}
	text := a.typed
	k := a.at / 2
	if a.at%2 == 0 {
		v, err := strconv.Atoi(text)
		if err != nil || v < 1 || v > maxArray {
			a.bad = fmt.Sprintf("Type a whole number from 1 to %d", maxArray)
			return false
		}
		a.count[k] = v
	} else {
		v, err := strconv.ParseFloat(strings.Replace(text, ",", ".", 1), 32)
		if err != nil || !(v > -10000 && v < 10000) {
			a.bad = "Type a distance in metres"
			return false
		}
		a.step[k] = float32(v)
	}
	a.typed, a.bad = "", ""
	return true
}

func (a *arrayBody) nudge(by int) {
	if !a.take() {
		return
	}
	k := a.at / 2
	if a.at%2 == 0 {
		a.count[k] = max(1, min(maxArray, a.count[k]+by))
	} else {
		a.step[k] += .25 * float32(by)
	}
}

func (a *arrayBody) key(e *studio, key platform.Key, _ bool) {
	switch key {
	case platform.KeyEnter, platform.KeyNumpadEnter:
		e.runArray()
	case platform.KeyTab, platform.KeyDown, platform.KeyUp:
		if a.take() {
			step := 1
			if key == platform.KeyUp {
				step = -2
			} else if key == platform.KeyDown {
				step = 2
			}
			a.at = (a.at + step + 6) % 6
		}
	case platform.KeyLeft:
		a.nudge(-1)
	case platform.KeyRight:
		a.nudge(1)
	case platform.KeyBackspace:
		if a.typed != "" {
			a.typed = a.typed[:len(a.typed)-1]
		}
		a.bad = ""
	}
}

func (a *arrayBody) text(_ *studio, r rune) {
	if (r >= '0' && r <= '9' || r == '-' || r == '.' || r == ',') && len(a.typed) < 8 {
		a.typed += string(r)
		a.bad = ""
	}
}

func (a *arrayBody) leave(*studio) {}

func (a *arrayBody) paint(e *studio, p painter, m *popup) {
	r := p.sheet(m, image.Pt(270, 22+3*(ctlH+6)+26+ctlH))
	mid := r.Min.X + 28 + (r.Dx()-28)/2
	p.text(image.Rect(r.Min.X+28, r.Min.Y, mid, r.Min.Y+18), "Number", theme.Small, theme.Quiet, false)
	p.text(image.Rect(mid+4, r.Min.Y, r.Max.X, r.Min.Y+18), "Distance", theme.Small, theme.Quiet, false)
	y := r.Min.Y + 22
	for k, axis := range []string{"X", "Y", "Z"} {
		p.text(image.Rect(r.Min.X+4, y, r.Min.X+28, y+ctlH), axis, theme.Body, []uint32{theme.Danger, theme.Good, theme.Jade}[k], true)
		for j := range 2 {
			field := k*2 + j
			box := image.Rect(r.Min.X+28, y, mid-4, y+ctlH)
			value := strconv.Itoa(a.count[k])
			if j == 1 {
				box, value = image.Rect(mid+4, y, r.Max.X, y+ctlH), shortNumber(float64(a.step[k]))+" m"
			}
			on := a.at == field
			if on && a.typed != "" {
				value = a.typed + "|"
			}
			p.well(box, on)
			p.text(image.Rect(box.Min.X+10, box.Min.Y, box.Max.X-50, box.Max.Y), value, theme.Small, theme.Bright, false)
			name := []string{"Number along ", "Distance along "}[j] + axis
			id := fmt.Sprintf("menu/array/%d", field)
			p.register(image.Rect(box.Min.X, box.Min.Y, box.Max.X-48, box.Max.Y), button{name: name, role: "textbox", field: id, value: value, editing: on, do: func() {
				if a.take() {
					a.at = field
				}
			}})
			for s, icon := range []string{"minus", "add"} {
				cell := image.Rect(box.Max.X-48+24*s, box.Min.Y, box.Max.X-24+24*s, box.Max.Y)
				p.iconButton(cell, icon, 12, button{name: []string{"Less: ", "More: "}[s] + name, field: fmt.Sprintf("%s/%d", id, s), do: func() {
					if a.take() {
						a.at = field
						a.nudge(2*s - 1)
					}
				}})
			}
		}
		y += ctlH + 6
	}
	note, ink := fmt.Sprintf("%d in all, with the one that is there", a.total()), uint32(theme.Quiet)
	switch {
	case a.bad != "":
		note, ink = a.bad, theme.Danger
	case a.total() > maxArray:
		note, ink = fmt.Sprintf("At most %d in all", maxArray), theme.Danger
	}
	p.text(image.Rect(r.Min.X+4, y, r.Max.X, y+20), note, theme.Small, ink, false)
	y += 26
	p.button(image.Rect(r.Min.X, y, r.Max.X, y+ctlH), action{icon: "copy", label: "Duplicate"}, button{field: "menu/array/run", disabled: a.total() < 2 || a.total() > maxArray, do: e.runArray})
}

func (e *studio) runArray() {
	a := &e.common.array
	if !a.take() || a.total() < 2 || a.total() > maxArray {
		e.painted = image.Point{}
		return
	}
	e.closeMenu()
	number, step := a.count, a.step
	do := func() {
		id, err := e.duplicateArray(number, step)
		e.edited(id, err, e.status)
	}
	e.repeatable("Duplicate in a row or grid", do)
	do()
}

// duplicateArray copies the selection to the places of a grid, as one undo
// step. Everything of the grid becomes the selection.
func (e *studio) duplicateArray(number [3]int, step [3]float32) (uuid.UUID, error) {
	id := e.current().id
	if err := e.canEditObjects(); err != nil {
		return id, err
	}
	tops := e.topmost(e.selection())
	ids, _, sun, land := e.withParts(tops)
	copies := number[0]*number[1]*number[2] - 1
	switch {
	case sun:
		return id, errors.New("a scene has one sun")
	case land:
		return id, errors.New("a scene has one terrain")
	case copies*len(ids) > 20000:
		return id, errors.New("these are too many objects at once")
	}
	doc := e.scene.Document
	freeName := e.freeNames()
	var all []world.SceneEntity
	group := slices.Clone(tops)
	for z := range number[2] {
		for y := range number[1] {
			for x := range number[0] {
				if x+y+z == 0 {
					continue
				}
				entities, err := doc.Capture(ids)
				if err != nil {
					return id, err
				}
				sc := world.Scene{Entities: entities}
				fresh, err := sc.RemintChecked(uuid.NewV7, nil)
				if err != nil {
					return id, err
				}
				unguard(sc.Entities)
				by := vec{float32(x) * step[0], float32(y) * step[1], float32(z) * step[2]}
				for _, top := range tops {
					n, _ := e.find(top)
					pose := n.pose
					pose.Position = pose.Position.Add(by)
					local := pose.Position
					if up, ok := e.find(n.parent); ok {
						to, _, err := world.KeepWorld(up.pose, pose)
						if err != nil {
							return id, err
						}
						local = to.Position
					}
					w := entityParts(sc.Entities, fresh[top])
					w.set("world.transform", 1, core.Vec3Value(local))
					w.set("world.name", 1, core.TextValue(core.MustText(freeName(n.name))))
					w.drop("world.sibling_order")
					group = append(group, fresh[top])
				}
				all = append(all, sc.Entities...)
			}
		}
	}
	if err := doc.Replace("Duplicate in a grid", nil, all); err != nil {
		return id, err
	}
	e.group = group
	e.status = "Added " + count(copies*len(tops)) + "    /    Ctrl+Z takes them away"
	return id, nil
}

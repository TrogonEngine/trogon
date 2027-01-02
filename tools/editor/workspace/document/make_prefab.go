package document

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// MakePrefab moves objects, with everything under them, into a new prefab
// file and puts an instance of it in their place, as one undo step. name is
// the file, relative to the project. Undo brings the objects back and keeps
// the file, so that redo and other scenes can use it.
//
// Objects keep their old IDs inside the prefab, so references among them
// stay as they are, and references from the rest of the scene are pointed at
// the instance. A prefab cannot refer to an object of one scene: MakePrefab
// refuses objects that refer to something they leave behind. Several objects
// get a new parent named after the file, because a prefab is placed as one.
//
// It returns the object that now heads the prefab in the scene.
func (d *Document) MakePrefab(name string, ids []uuid.UUID) (uuid.UUID, error) {
	var none uuid.UUID
	if d.preview {
		return none, ErrPreview
	}
	if d.root == "" {
		return none, errors.New("the scene is not part of a project")
	}
	if path.Ext(name) != ".prefab" || !filepath.IsLocal(name) || path.Clean(name) != name {
		return none, fmt.Errorf("invalid prefab name %q", name)
	}
	if len(ids) == 0 {
		return none, errors.New("select an object first")
	}
	st, _ := world.StoreOf(d.w)
	taken, tops, err := d.subtrees(ids)
	if err != nil {
		return none, err
	}
	all := make([]uuid.UUID, 0, len(taken))
	for i := range st.Len() {
		if id := st.ID(st.At(i)); taken[id] {
			all = append(all, id)
		}
	}
	own, nested, err := d.wholeInstances(all)
	if err != nil {
		return none, err
	}
	if len(tops) == 1 && d.IsInstance(tops[0]) {
		return none, errors.New("this object is a prefab already")
	}
	parent := parentID(st, tops[0])
	for _, id := range tops[1:] {
		if parentID(st, id) != parent {
			return none, errors.New("these objects have different parents: move them under one first")
		}
	}
	for _, id := range all {
		obj, _ := st.Lookup(id)
		if isLocked(st, obj) {
			return none, fmt.Errorf("%s is locked", entityName(st, id))
		}
	}

	sc := &world.Scene{}
	if len(own) > 0 {
		if sc, err = d.capture(own); err != nil {
			return none, err
		}
		for i := range sc.Entities {
			sc.Entities[i] = cloneEntity(sc.Entities[i])
		}
	}
	if sc.Instances, err = d.collapsed(nested); err != nil {
		return none, err
	}
	sc.Links = nil
	title, err := core.NewText(prefabTitle(name))
	if err != nil {
		return none, err
	}
	in := world.Instance{ID: uuid.NewV7(), Parent: parent}
	root := d.headPrefab(sc, tops, &in, title)
	index, owner, err := d.references()
	if err != nil {
		return none, err
	}
	for _, id := range world.EntityTargets(sc, st.Types()) {
		if _, held := index.Scene(id); !held || taken[id] {
			continue
		}
		if _, here := st.Lookup(id); !here {
			return none, errors.New("one of these objects refers to an object of another scene: clear that reference first")
		}
		return none, fmt.Errorf("the prefab would refer to %s, which is not in it: select that too, or clear the reference", entityName(st, id))
	}
	commands, err := d.pointAtInstance(index, owner, taken, in.ID)
	if err != nil {
		return none, err
	}

	meta := bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.GUID(uuid.New()), Importer: "world.prefab"}
	in.Prefab = meta.GUID.UUID()
	sc.Sort()
	data, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return none, err
	}
	if data, err = canonicalScene(data); err != nil {
		return none, err
	}
	side, err := meta.Marshal()
	if err != nil {
		return none, err
	}
	remove, err := writePrefab(d.root, name, data, side)
	if err != nil {
		return none, err
	}
	// Only the step that adds the instance can still fail, and without it
	// nobody knows the file.
	if err := d.exchange("Make prefab", own, nested, &world.Scene{Instances: []world.Instance{in}}, commands); err != nil {
		if _, placed := d.instance(in.ID); placed {
			return world.SubID(in.ID, root), err // the journal failed, the scene has it
		}
		return none, errors.Join(err, remove())
	}
	return world.SubID(in.ID, root), nil
}

func (d *Document) instance(id uuid.UUID) (world.Instance, bool) {
	for _, in := range d.original.Instances {
		if in.ID == id {
			return in, true
		}
	}
	return world.Instance{}, false
}

func entityName(st world.Store, id uuid.UUID) string {
	if obj, ok := st.Lookup(id); ok {
		if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
			return n.Text.String()
		}
	}
	return "an object without a name"
}

// subtrees returns ids with everything under them, and those of ids that
// have no other one above them, in the order given.
func (d *Document) subtrees(ids []uuid.UUID) (taken map[uuid.UUID]bool, tops []uuid.UUID, err error) {
	st, _ := world.StoreOf(d.w)
	children := map[uuid.UUID][]uuid.UUID{}
	for i := range st.Len() {
		id := st.ID(st.At(i))
		if p := parentID(st, id); p != (uuid.UUID{}) {
			children[p] = append(children[p], id)
		}
	}
	taken = map[uuid.UUID]bool{}
	below := map[uuid.UUID]bool{}
	queue := slices.Clone(ids)
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if _, ok := st.Lookup(id); !ok {
			return nil, nil, core.Codef(core.CodeNotFound, "entity %s does not exist", id)
		}
		if i >= len(ids) {
			below[id] = true
		}
		if taken[id] {
			continue
		}
		taken[id] = true
		queue = append(queue, children[id]...)
	}
	for _, id := range ids {
		if !below[id] && !slices.Contains(tops, id) {
			tops = append(tops, id)
		}
	}
	return taken, tops, nil
}

func prefabTitle(name string) string {
	base := path.Base(name)
	return base[:len(base)-len(path.Ext(base))]
}

// headPrefab gives the prefab one root that stands at its origin, and moves
// the place it had in the scene to the instance. It returns the root's ID in
// the prefab.
func (d *Document) headPrefab(sc *world.Scene, tops []uuid.UUID, in *world.Instance, title core.Text) uuid.UUID {
	st, _ := world.StoreOf(d.w)
	entity := func(id uuid.UUID) *world.SceneEntity {
		for i := range sc.Entities {
			if sc.Entities[i].ID == id {
				return &sc.Entities[i]
			}
		}
		return nil
	}
	component := func(e *world.SceneEntity, name string) int {
		return slices.IndexFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == name && c.Known() })
	}
	drop := func(e *world.SceneEntity, name string) {
		e.Components = slices.DeleteFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == name && c.Known() })
	}
	place := func(e *world.SceneEntity, at [3]float32) {
		i := component(e, "world.transform")
		if i < 0 {
			return
		}
		c := &e.Components[i]
		c.Fields = slices.DeleteFunc(c.Fields, func(f world.SceneField) bool { return f.ID == 1 })
		if at != ([3]float32{}) {
			c.Fields = append(c.Fields, world.SceneField{ID: 1, Value: core.Vec3Value(at)})
		}
	}
	stand := func(id uuid.UUID, at [3]float32) {
		if at != ([3]float32{}) {
			in.Overrides = append(in.Overrides, world.Override{Entity: id, Component: "world.transform", Field: "position", Value: core.Vec3Value(at)})
		}
	}
	at := func(id uuid.UUID) ([3]float32, bool) {
		obj, _ := st.Lookup(id)
		if t, ok := st.Get(obj, world.TransformComponentID).(*world.Transform); ok {
			return t.Position, true
		}
		return [3]float32{}, false
	}
	if len(tops) == 1 {
		e := entity(tops[0])
		drop(e, "world.parent")
		if p, ok := at(tops[0]); ok {
			stand(tops[0], p)
			place(e, [3]float32{})
		}
		return tops[0]
	}
	// The new parent stands in the middle of its objects, at the height of
	// the lowest, so that the prefab is placed on the ground as they were.
	var low, high [3]float32
	found := false
	for _, id := range tops {
		p, ok := at(id)
		if !ok {
			continue
		}
		if !found {
			low, high, found = p, p, true
		}
		for a := range 3 {
			low[a], high[a] = min(low[a], p[a]), max(high[a], p[a])
		}
	}
	centre := [3]float32{(low[0] + high[0]) / 2, low[1], (low[2] + high[2]) / 2}
	root := uuid.NewV7()
	for _, id := range tops {
		p, ok := at(id)
		for a := range 3 {
			p[a] -= centre[a]
		}
		if e := entity(id); e != nil {
			drop(e, "world.parent")
			e.Components = append(e.Components, parentComponent(root))
			if ok {
				place(e, p)
			}
			continue
		}
		// A prefab among the objects stays one inside the new prefab.
		l := d.leaves[id]
		i := slices.IndexFunc(sc.Instances, func(n world.Instance) bool { return n.ID == d.original.Instances[l.instance].ID })
		sc.Instances[i].Parent = root
		if ok && l.base != nil {
			SetOverride(&sc.Instances[i], l.base.ID, "world.transform", "position", core.Vec3Value(p))
		}
	}
	sc.Entities = append(sc.Entities, world.SceneEntity{ID: root, Components: []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(title)}}},
		{Name: "world.transform", Fields: []world.SceneField{}},
	}})
	stand(root, centre)
	return root
}

// pointAtInstance returns the writes that make the rest of the scene refer
// to the instance's members instead of the objects that become them.
func (d *Document) pointAtInstance(index *world.RefIndex, owner uuid.UUID, taken map[uuid.UUID]bool, instance uuid.UUID) ([]core.Command, error) {
	st, _ := world.StoreOf(d.w)
	target := st.(core.CommandTarget)
	seen := map[core.FieldRef]bool{}
	var out []core.Command
	for id := range taken {
		for _, r := range index.RefsTo(id) {
			if taken[r.From.ID] && r.From.Scene == owner {
				continue
			}
			if r.From.Scene != owner {
				return nil, fmt.Errorf("an object of another scene refers to %s: clear that reference first", entityName(st, id))
			}
			if d.IsInstance(r.From.ID) {
				return nil, fmt.Errorf("%s belongs to a prefab and refers to %s, which would get lost", entityName(st, r.From.ID), entityName(st, id))
			}
			ct, _ := st.Types().ByName(r.Component)
			fields := ct.Schema().Fields
			i := slices.IndexFunc(fields, func(f core.FieldSchema) bool { return f.Name == r.Field })
			if i < 0 {
				return nil, fmt.Errorf("unknown field %s.%s", r.Component, r.Field)
			}
			ref := core.FieldRef{Entity: r.From.ID, Component: ct.ID(), Field: fields[i].ID}
			if seen[ref] {
				continue
			}
			seen[ref] = true
			v, err := target.ReadField(ref)
			if err != nil {
				return nil, err
			}
			v, err = world.RemapUUIDs(v, func(old uuid.UUID) (uuid.UUID, bool) { return world.SubID(instance, old), taken[old] })
			if err != nil {
				return nil, err
			}
			out = append(out, core.Command{Field: ref, Value: v})
		}
	}
	slices.SortFunc(out, func(a, b core.Command) int {
		return cmp.Or(a.Field.Entity.Compare(b.Field.Entity), cmp.Compare(a.Field.Component, b.Field.Component), cmp.Compare(a.Field.Field, b.Field.Field))
	})
	return out, nil
}

// writePrefab writes a prefab and its sidecar, which must both be new. It
// returns how to take them away again.
func writePrefab(dir, name string, data, meta []byte) (remove func() error, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return nil, err
	}
	create := func(name string, data []byte) error {
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s exists already", name)
		}
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return errors.Join(err, root.Remove(name))
		}
		return nil
	}
	if _, err := root.Lstat(name); err == nil {
		return nil, fmt.Errorf("%s exists already", name)
	}
	// The sidecar comes first: a prefab without one has no identity.
	if err := create(name+bake.MetaExt, meta); err != nil {
		return nil, err
	}
	if err := create(name, data); err != nil {
		return nil, errors.Join(err, root.Remove(name+bake.MetaExt))
	}
	return func() error {
		file := filepath.Join(dir, filepath.FromSlash(name))
		return errors.Join(os.Remove(file), os.Remove(file+bake.MetaExt))
	}, nil
}

package document

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// MoveTo transfers whole subtrees between edit worlds without minting IDs.
// Fields keep bare UUIDs; each room's links table (Scene.Links) qualifies
// references across rooms. The moved entities carry links for what they
// refer to in the room they leave, and that room links them to their new
// room. Scenes that are not open and refer to them are stale until the
// caller rewrites them: see world.RefIndex.StaleLinks and world.RelinkScene.
func (d *Document) MoveTo(dst *Document, ids []uuid.UUID, index *world.RefIndex, failOnRefs bool) error {
	if d == dst || d.w.App() != dst.w.App() || len(ids) == 0 || index == nil {
		return fmt.Errorf("invalid room move")
	}
	st, _ := world.StoreOf(d.w)
	target, _ := world.StoreOf(dst.w)
	children := map[uuid.UUID][]uuid.UUID{}
	parents := map[uuid.UUID]uuid.UUID{}
	transforms := 0
	for i := range st.Len() {
		obj := st.At(i)
		if st.Has(obj, world.TransformComponentID) {
			transforms++
		}
		if p, ok := st.Get(obj, world.ParentComponentID).(*world.Parent); ok && p.Entity != (uuid.UUID{}) {
			id := st.ID(obj)
			parents[id] = p.Entity
			children[p.Entity] = append(children[p.Entity], id)
		}
	}
	moving := map[uuid.UUID]bool{}
	queue := slices.Clone(ids)
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if moving[id] {
			continue
		}
		obj, ok := st.Lookup(id)
		if !ok || d.IsInstance(id) {
			return fmt.Errorf("cannot move missing or prefab member %s", id)
		}
		if _, exists := target.Lookup(id); exists {
			return fmt.Errorf("UUID %s already in destination", id)
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return fmt.Errorf("locked entity %s", id)
		}
		if st.Has(obj, world.TransformComponentID) {
			transforms--
		}
		moving[id] = true
		queue = append(queue, children[id]...)
	}
	if transforms == 0 {
		return fmt.Errorf("move would leave no editable transforms")
	}
	data, err := d.Snapshot()
	if err != nil {
		return err
	}
	sc, err := world.ParseScene(data, st.Types(), world.SceneMigrations())
	if err != nil {
		return err
	}
	sc.Instances = nil
	sc.Entities = slices.DeleteFunc(sc.Entities, func(e world.SceneEntity) bool { return !moving[e.ID] })
	if len(sc.Entities) != len(moving) {
		return fmt.Errorf("selection contains generated entities")
	}
	var refs []world.Reference
	for _, e := range sc.Entities {
		if failOnRefs {
			for _, r := range index.RefsTo(e.ID) {
				if !moving[r.From.ID] {
					refs = append(refs, r)
				}
			}
		}
	}
	if len(refs) > 0 {
		return fmt.Errorf("move has referrers %v", refs)
	}
	before, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return err
	}
	for i := range sc.Entities {
		e := &sc.Entities[i]
		parent := parents[e.ID]
		if parent == (uuid.UUID{}) || moving[parent] {
			continue
		}
		obj, _ := st.Lookup(e.ID)
		placed, ok := world.WorldTransform(st, obj)
		if !ok {
			return fmt.Errorf("cannot detach %s without transform", e.ID)
		}
		local, _, err := world.KeepWorld(world.IdentityGlobal(), placed)
		if err != nil {
			return err
		}
		e.Components = slices.DeleteFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == "world.parent" })
		for j := range e.Components {
			c := &e.Components[j]
			if c.Name != "world.transform" {
				continue
			}
			c.Fields = nil
			for _, field := range local.Schema().Fields {
				value, _ := local.GetField(field.ID)
				c.Fields = append(c.Fields, world.SceneField{ID: field.ID, Value: value})
			}
		}
	}
	// Qualify what the moved entities refer to in the room they leave
	// (or that room's own links), and record where they went for the
	// references left behind (blueprint §9; Scene.Links).
	srcScene, dstScene := d.scene, dst.scene
	if srcScene == (uuid.UUID{}) {
		srcScene, _ = index.Scene(ids[0])
	}
	if dstScene == (uuid.UUID{}) && target.Len() > 0 {
		dstScene, _ = index.Scene(target.ID(target.At(0)))
	}
	world.QualifyLinks(sc, target.Types(), func(id uuid.UUID) (uuid.UUID, bool) {
		var scene uuid.UUID
		if _, ok := st.Lookup(id); ok {
			scene = srcScene
		} else if s, ok := d.links[id]; ok {
			scene = s
		} else if s, ok := index.Scene(id); ok {
			scene = s
		}
		return scene, scene != (uuid.UUID{}) && scene != dstScene
	})
	after, err := world.MarshalScene(sc, target.Types())
	if err != nil {
		return err
	}
	var left map[uuid.UUID]uuid.UUID
	if dstScene != (uuid.UUID{}) {
		left = make(map[uuid.UUID]uuid.UUID, len(moving))
		for id := range moving {
			left[id] = dstScene
		}
	}
	order := d.nextOrder()
	from := record{Order: order, Peer: dst.w.Name(), Label: "Move to room", Entities: before, Remove: true, Links: left}
	to := record{Order: order, Peer: d.w.Name(), Label: "Move to room", Entities: after}
	return transfer(d, dst, from, to, 0, order)
}

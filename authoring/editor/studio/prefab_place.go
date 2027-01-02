package studio

import (
	"context"
	"errors"
	"fmt"
	"math"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// prefabToPlace is what the scene needs to know of a prefab before it stands
// there. Its size is in the loadedModel that holds it.
type prefabToPlace struct {
	id    uuid.UUID
	roots map[uuid.UUID]vec // objects without a parent, with their place
	sun   bool
	land  bool
}

// prefabMesh is one mesh of a prefab, where it stands in it.
type prefabMesh struct {
	id   uuid.UUID
	pose world.GlobalTransform
}

// readPrefab reads a prefab as the scene would place it. The size of a mesh
// the view has not loaded yet is still open.
func (e *studio) readPrefab(item browser.Item) (loadedModel, []prefabMesh, error) {
	m := loadedModel{name: prefabFileName(item.Path)}
	if item.ID.IsZero() {
		return m, nil, errors.New("this prefab has no .meta file")
	}
	sc, err := e.scene.Document.PrefabContents(item.ID.UUID())
	if err != nil {
		return m, nil, err
	}
	if len(sc.Entities) == 0 {
		return m, nil, fmt.Errorf("%s is empty", m.name)
	}
	st := store.NewStore(e.store().Types())
	if _, err := world.Instantiate(st, sc, core.ScenePersist); err != nil {
		return m, nil, err
	}
	m.prefab = &prefabToPlace{id: item.ID.UUID(), roots: map[uuid.UUID]vec{}}
	var meshes []prefabMesh
	for i := range st.Len() {
		obj := st.At(i)
		m.prefab.sun = m.prefab.sun || st.Has(obj, gfx.SunComponentID)
		m.prefab.land = m.prefab.land || st.Has(obj, terrain.TerrainComponentID)
		if p, ok := st.Get(obj, world.ParentComponentID).(*world.Parent); !ok || p.Entity == (uuid.UUID{}) {
			if t, ok := st.Get(obj, world.TransformComponentID).(*world.Transform); ok {
				m.prefab.roots[st.ID(obj)] = t.Position
			}
		}
		g, placed := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		if mesh, ok := st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance); ok && placed && mesh.Mesh != (uuid.UUID{}) {
			meshes = append(meshes, prefabMesh{mesh.Mesh, *g})
		}
	}
	return m, meshes, nil
}

// loadPrefab reads a prefab and measures it, the meshes in the background,
// and calls done on the app thread.
func (e *studio) loadPrefab(item browser.Item, done func(loadedModel, error)) {
	m, meshes, err := e.readPrefab(item)
	if err != nil {
		done(m, err)
		return
	}
	boxes := map[uuid.UUID]contract.AABB{}
	var open []uuid.UUID
	for _, one := range meshes {
		if s := e.view.meshes.loaded[one.id]; s != nil && s.ok {
			boxes[one.id] = contract.AABB{Min: s.center.Sub(s.half), Max: s.center.Add(s.half)}
		} else {
			open = append(open, one.id)
		}
	}
	if len(open) == 0 || e.library == nil || e.library.group == nil {
		m.measure(meshes, boxes)
		done(m, nil)
		return
	}
	lib, post := e.library, e.view.w.App().Post
	if err := lib.group.Go("prefab", func(ctx context.Context) error {
		for _, id := range open {
			// A mesh that is missing or broken still gets a place: the view
			// shows a stand-in for it, too.
			if data, err := lib.Open(ctx, contract.GUID(id)); err == nil {
				if _, mesh, err := contract.DecodeMesh(data, contract.DefaultLimits()); err == nil {
					boxes[id] = mesh.Bounds
				}
			}
		}
		m.measure(meshes, boxes)
		return post(func() { done(m, nil) })
	}); err != nil {
		done(m, err)
	}
}

// measure finds the box around the meshes of a prefab.
func (m *loadedModel) measure(meshes []prefabMesh, boxes map[uuid.UUID]contract.AABB) {
	m.lo, m.hi = vec{-.25, 0, -.25}, vec{.25, .5, .25} // of lights alone
	for i, one := range meshes {
		if i == 0 {
			m.lo = vec{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
			m.hi = m.lo.Mul(-1)
		}
		box, ok := boxes[one.id]
		if !ok {
			box = contract.AABB{Min: vec{-.5, -.5, -.5}, Max: vec{.5, .5, .5}}
		}
		for corner := range 8 {
			p := vec(box.Min)
			for k := range 3 {
				if corner>>k&1 == 1 {
					p[k] = box.Max[k]
				}
				p[k] *= one.pose.Scale[k]
			}
			q := one.pose.Position.Add(one.pose.Rotation.Rotate(p))
			for k := range 3 {
				m.lo[k], m.hi[k] = min(m.lo[k], q[k]), max(m.hi[k], q[k])
			}
		}
	}
}

// placePrefab puts a prefab at the spot once it is read.
func (e *studio) placePrefab(item browser.Item, s spot) {
	e.status = "Loading " + prefabFileName(item.Path)
	e.loadPrefab(item, func(m loadedModel, err error) {
		if err == nil {
			err = e.addModels(s, []loadedModel{m})
		}
		if err != nil {
			e.fail(err)
		}
		e.redraw()
	})
}

// placeSelectedPrefab is the Place button of a prefab.
func (e *studio) placeSelectedPrefab() {
	item, ok := e.assetPanel.item(e.assetPanel.file)
	switch {
	case !ok:
	case !e.canMenu():
		e.fail(errors.New("stop Play before editing the scene"))
	case e.flat || e.char.on || e.design.on || e.logicCanvas():
		e.fail(errors.New("open the 3D view to put it into the scene"))
	default:
		at, err := e.placeFor(nil, 0)
		if err != nil {
			e.fail(err)
			return
		}
		e.placePrefab(item, spot{scene: e.scene, at: at, normal: vec{0, 1, 0}, right: vec{1, 0, 0}})
	}
}

// addPrefab puts one prefab into the scene as one undo step. addModels has
// checked that the scene can be edited.
func (e *studio) addPrefab(s spot, m loadedModel) error {
	switch {
	case e.program != nil:
		return errors.New("this scene comes from code")
	case m.prefab.sun && e.hasSun():
		return fmt.Errorf("cannot add %s: a scene has one sun", m.name)
	case m.prefab.land:
		for _, n := range e.nodes {
			if n.land != nil {
				return fmt.Errorf("cannot add %s: a scene has one terrain", m.name)
			}
		}
	}
	doc := s.scene.Document
	in := world.Instance{ID: uuid.NewV7(), Prefab: m.prefab.id}
	at := e.seat(s, m.lo, m.hi)
	for id, own := range m.prefab.roots {
		document.SetOverride(&in, id, "world.transform", "position", core.Vec3Value(at.Add(own)))
	}
	if err := doc.AddInstances("Place "+m.name, []world.Instance{in}); err != nil {
		return err
	}
	var first uuid.UUID
	for _, id := range doc.InstanceMembers(in.ID) {
		if e.isPrefabRoot(id) {
			first = id
			break
		}
	}
	e.group = nil
	e.refresh(first)
	e.remember()
	e.status = "Placed " + m.name
	return nil
}

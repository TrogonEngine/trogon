package studio

import (
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Only roots of the selection receive field commands. Descendants, including
// selected ones, keep their local transforms and follow the same propagation
// rules as the document. Intervening ancestors can be hidden in this view.
type transformRoot struct {
	id           uuid.UUID
	from, to     world.Transform
	pose, parent world.GlobalTransform
	parented     bool
	sent         map[core.FieldID]bool // fields with a preview in the running copy
}

type transformPreview struct {
	id     uuid.UUID
	parent int // earlier entry, or -1 for a selection root
	root   int
	local  world.Transform
	pose   world.GlobalTransform
}

type transformEdit struct {
	play     *project.Preview // the running copy it changes, or nil for the scene
	revision uint64
	roots    []transformRoot
	order    []transformPreview
	byID     map[uuid.UUID]int
}

func (e *studio) transformSelection() (*transformEdit, error) {
	return e.transformObjects(e.selection())
}

func (e *studio) transformObjects(ids []uuid.UUID) (*transformEdit, error) {
	st := e.store()
	edit := &transformEdit{revision: e.scene.Document.Revision(), play: e.play, byID: make(map[uuid.UUID]int)}
	selected := make(map[uuid.UUID]bool)
	for _, id := range ids {
		n, ok := e.find(id)
		if !ok || n.key != "" || n.land != nil {
			return nil, fmt.Errorf("select editable scene objects together")
		}
		if n.locked {
			return nil, fmt.Errorf("%s is locked", n.name)
		}
		obj, ok := st.Lookup(id)
		if !ok || !st.Has(obj, world.TransformComponentID) {
			return nil, fmt.Errorf("missing selection transform")
		}
		selected[id] = true
	}

	// Resolve each chain once. A negative index denotes an unaffected node.
	const outside, visiting = -1, -2
	var visit func(uuid.UUID) (int, error)
	visit = func(id uuid.UUID) (int, error) {
		if i, ok := edit.byID[id]; ok {
			if i == visiting {
				return outside, fmt.Errorf("cannot transform a cyclic hierarchy")
			}
			return i, nil
		}
		obj, ok := st.Lookup(id)
		if !ok {
			return outside, nil
		}
		tr, ok := st.Get(obj, world.TransformComponentID).(*world.Transform)
		if !ok {
			return outside, nil
		}
		edit.byID[id] = visiting
		parent := outside
		link, _ := st.Get(obj, world.ParentComponentID).(*world.Parent)
		if link != nil && link.Entity != (uuid.UUID{}) {
			var err error
			parent, err = visit(link.Entity)
			if err != nil {
				return outside, err
			}
		}
		if parent == outside && !selected[id] {
			edit.byID[id] = outside
			return outside, nil
		}
		item := transformPreview{id: id, parent: parent, local: *tr}
		if parent == outside {
			root := transformRoot{id: id, from: *tr, to: *tr}
			root.pose, _ = world.WorldTransform(st, obj)
			if link != nil && link.Entity != (uuid.UUID{}) {
				if p, found := st.Lookup(link.Entity); found {
					root.parent, root.parented = world.WorldTransform(st, p)
				}
				if !root.parented {
					return outside, fmt.Errorf("missing parent transform")
				}
			}
			item.root = len(edit.roots)
			edit.roots = append(edit.roots, root)
		}
		i := len(edit.order)
		edit.order = append(edit.order, item)
		edit.byID[id] = i
		return i, nil
	}
	for _, n := range e.nodes {
		if _, err := visit(n.id); err != nil {
			return nil, err
		}
	}
	if len(edit.roots) == 0 {
		return nil, fmt.Errorf("select an object first")
	}
	return edit, nil
}

// A gesture is always evaluated against the original snapshot, never the
// previous frame. Preserve unedited local fields bit-for-bit across inversion.
func (t *transformEdit) preview(nodes []node, pivot, delta vec, turn mgl32.Quat, factor float32) error {
	rotate := turn != mgl32.QuatIdent()
	for i := range t.roots {
		r := &t.roots[i]
		pose := r.pose
		if rotate || factor != 1 {
			pose.Position = pivot.Add(turn.Rotate(pose.Position.Sub(pivot)).Mul(factor))
			if rotate {
				pose.Rotation = turn.Mul(pose.Rotation).Normalize()
			}
			if factor != 1 {
				pose.Scale = pose.Scale.Mul(factor)
			}
		}
		pose.Position = pose.Position.Add(delta)
		local := world.Transform(pose)
		if r.parented && pose != r.pose {
			var err error
			local, _, err = world.KeepWorld(r.parent, pose)
			if err != nil {
				return err
			}
		}
		r.to = r.from
		if pose.Position != r.pose.Position {
			r.to.Position = local.Position
		}
		if rotate {
			r.to.Rotation = local.Rotation.Normalize()
		}
		if factor != 1 {
			r.to.Scale = r.from.Scale.Mul(factor)
		}
		for _, v := range []vec{r.to.Position, r.to.Scale, r.to.Rotation.V, {r.to.Rotation.W}} {
			for _, x := range v {
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					return fmt.Errorf("non-finite transform")
				}
			}
		}
	}
	t.show(nodes)
	return nil
}

// show propagates a preview from its selected roots without writing to the store.
func (t *transformEdit) show(nodes []node) {
	for i := range t.order {
		p := &t.order[i]
		if p.parent >= 0 {
			p.pose = world.Compose(t.order[p.parent].pose, p.local)
			continue
		}
		r := &t.roots[p.root]
		p.local = r.to
		p.pose = world.GlobalTransform(r.to)
		if r.parented {
			p.pose = world.Compose(r.parent, r.to)
		}
	}
	for i := range nodes {
		n := &nodes[i]
		if j, ok := t.byID[n.id]; ok && j >= 0 {
			p := &t.order[j]
			n.local, n.turn, n.size, n.pose = p.local.Position, p.local.Rotation, p.local.Scale, p.pose
		}
	}
}

func (t *transformEdit) commit(e *studio, label string) error {
	doc := e.scene.Document
	if doc.Revision() != t.revision || e.play != t.play || e.conflict != nil {
		return fmt.Errorf("scene changed during transform")
	}
	var cmds []core.Command
	for i := range t.roots {
		r := &t.roots[i]
		for _, field := range r.to.Schema().Fields {
			old, _ := r.from.GetField(field.ID)
			next, _ := r.to.GetField(field.ID)
			// A value back at its start still replaces an earlier preview.
			if old != next || r.sent[field.ID] {
				cmds = append(cmds, core.SetField(r.id, world.TransformComponentID, field.ID, next))
				if e.play != nil {
					if r.sent == nil {
						r.sent = map[core.FieldID]bool{}
					}
					r.sent[field.ID] = true
				}
			}
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return e.setFields(label, cmds...)
}

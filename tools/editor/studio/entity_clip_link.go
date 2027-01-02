package studio

import (
	"errors"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func (d *clipDesk) playbackLink() gameplay.Animation {
	st := d.e.store()
	if h, ok := st.Lookup(d.edit.roots[0].id); ok {
		if a, ok := st.Get(h, gameplay.AnimationComponentID).(*gameplay.Animation); ok {
			return *a
		}
	}
	return gameplay.Animation{}
}

func (d *clipDesk) link() string { return d.playbackLink().Clip.String() }

func (d *clipDesk) attach(loop, remove bool) error {
	e, id := d.e, d.edit.roots[0].id
	if d.changed {
		return errors.New("save or discard your edits first")
	}
	if e.play != nil || e.conflict != nil || e.scene.Document.Revision() != d.edit.revision {
		return errors.New("the scene changed. Reopen the animation first")
	}
	h, err := e.ownObject(id)
	if err != nil {
		return err
	}
	ct, ok := e.store().Types().ByID(gameplay.AnimationComponentID)
	if !ok {
		return errors.New("this host has no animation player")
	}
	ids := []uuid.UUID{id}
	entities, err := e.scene.Document.Capture(ids)
	if err != nil {
		return err
	}
	edit := entityParts(entities, id)
	label := "Detach animation"
	if remove {
		edit.drop(ct.Name())
	} else {
		if err = d.file.Check(e.root); err != nil {
			return err
		}
		if err = d.bound.CheckTarget(e.store(), h); err != nil {
			return err
		}
		label = "Attach animation " + d.file.Name()
		edit.put(world.SceneComponent{Name: ct.Name(), Fields: []world.SceneField{
			{ID: 1, Value: core.TextValue(core.MustText(d.file.Name()))},
			{ID: 2, Value: core.BoolValue(loop)},
			{ID: 4, Value: core.BoolValue(d.pingPong)},
			{ID: 5, Value: core.TextValue(core.MustText(d.targetName()))},
		}})
	}
	if err = e.scene.Document.Replace(label, ids, entities); err != nil {
		return err
	}
	d.edit.revision = e.scene.Document.Revision()
	e.closeSheet()
	e.partsDone(label, nil)
	return nil
}

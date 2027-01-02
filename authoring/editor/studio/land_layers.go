package studio

import (
	"errors"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
)

// Only streaming settings travel in a profile. A different view budget
// must never copy the seed, road layout, collision layer or painted strokes.
type terrainProfile struct {
	Patch   int32   `json:"patch_size"`
	View    float32 `json:"view_distance"`
	Physics float32 `json:"physics_distance"`
}

type landscapeState struct {
	layers  []terrain.Layer
	profile terrainProfile
}

type landscapeEdit struct {
	landscapeState
	e          *studio
	doc        *document.Document
	id         uuid.UUID
	revision   uint64
	original   terrain.Terrain
	undo, redo []landscapeState
}

func (e *studio) canEditLandscape() error {
	n := e.current()
	if e.flat || e.char.on || e.design.on || e.layout != nil || e.conflict != nil || len(e.selection()) != 1 || n.land == nil || n.hidden || n.locked {
		return errors.New("select one visible, unlocked 3D terrain")
	}
	return e.canEditObjects()
}

func (e *studio) newLandscapeEdit() (*landscapeEdit, error) {
	if err := e.canEditLandscape(); err != nil {
		return nil, err
	}
	n := e.current()
	layers, err := terrain.DecodeLandscape(n.land.Landscape)
	if err != nil {
		return nil, err
	}
	d := &landscapeEdit{e: e, doc: e.scene.Document, id: n.id, revision: e.scene.Document.Revision(), original: *n.land}
	d.layers = layers
	d.profile = terrainProfile{Patch: n.land.PatchSize, View: n.land.ViewDistance, Physics: n.land.PhysicsDistance}
	return d, nil
}

func (d *landscapeEdit) check() error {
	if d.e.scene.Document != d.doc || d.doc.Revision() != d.revision || d.e.current().id != d.id {
		return errors.New("scene changed. Reopen Terrain layers")
	}
	return d.e.canEditLandscape()
}

func (d *landscapeEdit) preview(layers []terrain.Layer) error {
	return d.previewState(landscapeState{layers: layers, profile: d.profile})
}

// Only the viewport copy changes. Use the running terrain generator so
// crossings, plugin defaults and the brush limit match the game.
func (d *landscapeEdit) previewState(next landscapeState) error {
	if err := d.check(); err != nil {
		return err
	}
	data, err := terrain.EncodeLandscape(next.layers)
	if err != nil {
		return err
	}
	e := d.e
	t := e.current().land
	before := *t
	t.PatchSize, t.ViewDistance, t.PhysicsDistance = next.profile.Patch, next.profile.View, next.profile.Physics
	t.Landscape = data
	e.redraw()
	m, ok := e.view.terrain()
	if !ok {
		err = errors.New("terrain unavailable")
	} else if problem := m.Err(); problem != nil {
		err = errors.New(landProblem(problem))
	}
	if err != nil {
		*t = before
		e.redraw()
	}
	return err
}

func (d *landscapeEdit) revert() {
	if d.e.scene.Document == d.doc {
		d.e.refresh(d.id)
		d.e.redraw()
	}
}

// Published slices and their points are immutable. Each edit copies just
// the layers it touches and the history can share the others.
func (d *landscapeEdit) change(next []terrain.Layer) error {
	return d.changeState(landscapeState{layers: next, profile: d.profile})
}

func (d *landscapeEdit) changeState(next landscapeState) error {
	if err := d.previewState(next); err != nil {
		return err
	}
	d.undo = append(d.undo, d.landscapeState)
	if len(d.undo) > 64 {
		d.undo = slices.Delete(d.undo, 0, 1)
	}
	d.landscapeState, d.redo = next, nil
	return nil
}

func (d *landscapeEdit) restore(redo bool) error {
	src, dst := &d.undo, &d.redo
	if redo {
		src, dst = dst, src
	}
	if len(*src) == 0 {
		return nil
	}
	last := len(*src) - 1
	next := (*src)[last]
	if err := d.previewState(next); err != nil {
		return err
	}
	*dst = append(*dst, d.landscapeState)
	*src = (*src)[:last]
	d.landscapeState = next
	return nil
}

func (d *landscapeEdit) apply() error {
	if err := d.preview(d.layers); err != nil {
		return err
	}
	var edits []core.Command
	for _, field := range []core.FieldID{2, 3, 4, terrain.LandscapeFieldID} {
		old, _ := d.original.GetField(field)
		value, _ := d.e.current().land.GetField(field)
		if old != value {
			edits = append(edits, core.SetField(d.id, terrain.TerrainComponentID, field, value))
		}
	}
	if len(edits) > 0 {
		if err := d.doc.Edit("Edit terrain layers", edits...); err != nil {
			return err
		}
		d.e.remember()
	}
	d.e.closeSheet()
	return nil
}

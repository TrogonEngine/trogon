package studio

import (
	"errors"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/worlds/terrain"
)

type landscapeEdit struct {
	e          *studio
	doc        *document.Document
	id         uuid.UUID
	revision   uint64
	original   core.Array
	layers     []terrain.Layer
	undo, redo [][]terrain.Layer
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
	d := &landscapeEdit{e: e, doc: e.scene.Document, id: n.id, revision: e.scene.Document.Revision(), original: n.land.Landscape, layers: layers}
	return d, nil
}

func (d *landscapeEdit) check() error {
	if d.e.scene.Document != d.doc || d.doc.Revision() != d.revision || d.e.current().id != d.id {
		return errors.New("scene changed. Reopen Terrain layers")
	}
	return d.e.canEditLandscape()
}

// Only the viewport copy changes. Use the running terrain generator so
// crossings, plugin defaults and the brush limit match the game.
func (d *landscapeEdit) preview(layers []terrain.Layer) error {
	if err := d.check(); err != nil {
		return err
	}
	data, err := terrain.EncodeLandscape(layers)
	if err != nil {
		return err
	}
	e := d.e
	t := e.current().land
	before := t.Landscape
	t.Landscape = data
	e.redraw()
	m, ok := e.view.terrain()
	if !ok {
		err = errors.New("terrain unavailable")
	} else if problem := m.Err(); problem != nil {
		err = errors.New(landProblem(problem))
	}
	if err != nil {
		t.Landscape = before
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
	if err := d.preview(next); err != nil {
		return err
	}
	d.undo = append(d.undo, d.layers)
	if len(d.undo) > 64 {
		d.undo = slices.Delete(d.undo, 0, 1)
	}
	d.layers, d.redo = next, nil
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
	if err := d.preview(next); err != nil {
		return err
	}
	*dst = append(*dst, d.layers)
	*src = (*src)[:last]
	d.layers = next
	return nil
}

func (d *landscapeEdit) apply() error {
	if err := d.preview(d.layers); err != nil {
		return err
	}
	data := d.e.current().land.Landscape
	if data != d.original {
		if err := d.doc.Edit("Edit terrain layers", core.SetField(d.id, terrain.TerrainComponentID, terrain.LandscapeFieldID, core.ArrayValue(data))); err != nil {
			return err
		}
		d.e.remember()
	}
	d.e.closeSheet()
	return nil
}

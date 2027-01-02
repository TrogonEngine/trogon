package studio

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type componentField int

const (
	positionX componentField = iota
	positionY
	positionZ
	rotationX
	rotationY
	rotationZ
	scaleX
	scaleY
	scaleZ
	swatch // the first field of the mesh, after those of the transform
	redChannel
	greenChannel
	blueChannel
	alphaChannel
	meshSlot
	materialSlot
)

var fieldNames = [...]string{"Position X", "Position Y", "Position Z", "Rotation X", "Rotation Y", "Rotation Z", "Scale X", "Scale Y", "Scale Z", "Colour", "Red", "Green", "Blue", "Alpha", "Mesh", "Material"}

// Keep a snapshot for the entire press, including any background bake. Only
// the preview nodes change before commit. Store pointers cannot survive edits.
type fieldGesture struct {
	scene                         *project.Scene
	play                          *project.Preview // whose values change, or nil
	byHand                        map[core.FieldRef]bool
	revision                      uint64
	ids                           []uuid.UUID
	size, out, start              image.Point
	field                         componentField
	transform                     *transformEdit
	colors                        map[uuid.UUID]mgl32.Vec4
	angles                        map[uuid.UUID]typedAngles // before the gesture
	item                          browser.Item
	line                          lineEdit
	part                          *partEdit // for partField
	dx                            int       // how far the pointer went
	moved, typing, hover, loading bool
	err                           error
}

func (e *studio) componentGesture() *fieldGesture {
	if e.drag == nil {
		return nil
	}
	return e.drag.field
}

func (e *studio) fieldCurrent(g *fieldGesture) bool {
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if w <= 0 || h <= 0 || image.Pt(w, h) != g.out || e.displaySize(w, h, e.win.ScaleFactor()) != g.size {
			return false
		}
	}
	open := e.canOpenFields() && e.componentFields || g.field < swatch
	if g.field < 0 {
		open = e.partsBlocked() == nil
	} else {
		open = open && e.canShowFields()
	}
	return e.componentGesture() == g && open && !e.access.inactive && e.play == g.play &&
		e.scene == g.scene && g.revision == e.scene.Document.Revision() && slices.Equal(g.ids, e.subjects())
}

func (e *studio) beginField(f componentField, pt image.Point, item browser.Item, keyboard bool) {
	if f >= swatch && !(e.componentFields && e.canOpenFields()) || !e.canShowFields() || e.drag != nil {
		return
	}
	e.painted = image.Point{}
	g := &fieldGesture{scene: e.scene, ids: e.subjects(), revision: e.scene.Document.Revision(), field: f, play: e.play, byHand: e.handBefore(),
		start: pt, size: e.size, out: e.lastOutput, item: item}
	st := e.store()
	for _, id := range g.ids {
		obj, ok := st.Lookup(id)
		if !ok || f >= swatch && e.scene.Document.IsInstance(id) {
			e.fail(fmt.Errorf("Select authored objects outside prefab instances"))
			return
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked && e.play == nil {
			e.fail(fmt.Errorf("Selection contains a locked object"))
			return
		}
		if f >= swatch {
			m, ok := st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
			if !ok {
				e.fail(fmt.Errorf("Select objects with mesh instances"))
				return
			}
			if f >= meshSlot {
				continue
			}
			if g.colors == nil {
				g.colors = make(map[uuid.UUID]mgl32.Vec4)
			}
			g.colors[id] = m.Color
		}
	}
	if f < swatch {
		t, err := e.transformObjects(g.ids)
		if err != nil {
			e.fail(err)
			return
		}
		g.transform = t
	}
	e.leaveControls()
	e.drag = &drag{id: e.subject().id, field: g}
	if f >= meshSlot {
		e.status = "Drop " + item.Path + " on " + fieldNames[f]
		if keyboard {
			g.hover = true
			e.releaseField(g)
		}
	} else if keyboard {
		e.startTyping(g)
	}
}

func (e *studio) moveField(g *fieldGesture, pt, size image.Point) {
	if !e.fieldCurrent(g) || g.size != size {
		e.cancelDrag()
		return
	}
	if g.loading || g.typing || g.field < partField || g.part != nil && g.part.slide == nil && g.part.words() {
		return
	}
	if g.part != nil && g.part.slide != nil {
		g.err = g.part.slide(pt)
		return
	}
	if g.field >= meshSlot {
		g.hover = false
		g.err = nil
		for _, b := range e.buttons {
			if !pt.In(b.bounds) {
				continue
			}
			if b.field == slotID(g.field) {
				g.hover = true
			} else if b.field == slotID(meshSlot) || b.field == slotID(materialSlot) {
				g.err = fmt.Errorf("%s needs a %s field", g.item.Path, fieldNames[g.field])
			}
		}
		e.painted = image.Point{}
		return
	}
	dx := pt.X - g.start.X
	if !g.moved && dx > -3 && dx < 3 {
		return
	}
	g.moved, g.dx = true, dx
	g.err = e.previewField(g, float32(dx)/100)
}

// Numeric and swatch drags are relative to each original value. Typed
// values are absolute. Hex edits leave HDR strength and alpha alone.
func (e *studio) previewField(g *fieldGesture, delta float32) (err error) {
	// An incomplete expression must not leave the previous valid preview on screen.
	if g.typing {
		defer func() {
			if err != nil {
				e.refresh(e.current().id)
				e.redraw()
			}
		}()
	}
	if g.field < partField {
		e.painted = image.Point{}
		return nil
	}
	if g.part != nil {
		return e.previewPart(g)
	}
	e.painted = image.Point{}
	var number float32
	var rgb [3]float32
	if g.typing {
		if g.field == swatch {
			var ok bool
			rgb, ok = material.ParseHex(g.line.text)
			if !ok {
				return fmt.Errorf("Enter six hex digits, for example #F0A050")
			}
		} else {
			lo := float32(0)
			if g.field < swatch {
				lo = -math.MaxFloat32
			}
			number, err = inspector.Number(g.line.text, lo, math.MaxFloat32, "")
			if err != nil {
				return err
			}
		}
	}
	if t := g.transform; t != nil {
		for i := range t.roots {
			r := &t.roots[i]
			r.to = r.from
			if err := e.setLane(g, r, number, delta); err != nil {
				return err
			}
		}
		if e.play != nil && !g.typing {
			if err := t.commit(e, ""); err != nil {
				return err
			}
		}
		t.show(e.nodes)
	} else {
		for i := range e.nodes {
			n := &e.nodes[i]
			c, ok := g.colors[n.id]
			if !ok {
				continue
			}
			if g.field == swatch {
				strength := max(1, c[0], c[1], c[2])
				for j := range 3 {
					if !g.typing {
						c[j] = max(0, c[j]+delta)
					} else if material.SRGB(c[j]/strength) != material.SRGB(rgb[j]) {
						c[j] = rgb[j] * strength
					}
				}
			} else {
				j := g.field - redChannel
				if g.typing {
					c[j] = number
				} else {
					c[j] = max(0, c[j]+delta)
				}
			}
			n.mesh.Color = c
		}
	}
	e.redraw()
	return nil
}

func (e *studio) fieldText(r rune) bool {
	if e.bodyText(r) || e.partSearchText(r) {
		return true
	}
	g := e.componentGesture()
	if g == nil {
		return false
	}
	words := g.words()
	if g.typing && e.fieldCurrent(g) && r >= ' ' && (r < 127 || words) {
		if g.err = g.line.insert(string(r), g.limit()); g.err != nil {
			e.fail(g.err)
			e.painted = image.Point{}
			return true
		}
		g.err = e.previewField(g, 0)
	}
	return true
}

func (e *studio) fieldKey(key platform.Key, ctrl bool) bool {
	if e.pointKey(key) || e.partSearchKey(key, ctrl) || e.slideKey(key) {
		return true
	}
	g := e.componentGesture()
	if g == nil {
		return false
	}
	if key == platform.KeyEscape || !e.fieldCurrent(g) {
		e.cancelDrag()
		e.status = "Field edit cancelled"
		return true
	}
	if !g.typing {
		return true
	}
	switch key {
	default:
		was := g.line.text
		if _, err := e.lineKey(&g.line, key, ctrl, g.limit()); err != nil {
			e.fail(err)
		}
		if g.line.text != was {
			g.err = e.previewField(g, 0)
		}
		e.painted = image.Point{}
	case platform.KeyEnter, platform.KeyNumpadEnter, platform.KeyTab:
		if key == platform.KeyTab && g.part != nil {
			defer e.nextPart(g)
		} else if key == platform.KeyTab && g.field >= 0 && g.field < swatch {
			defer e.nextLane(g)
		}
		if !g.typed() {
			e.cancelDrag()
			e.status = "Inspector"
		} else if g.err != nil {
			e.fail(g.err)
			e.painted = image.Point{}
		} else {
			e.commitField(g, uuid.UUID{})
		}
	}
	return true
}

func (e *studio) releaseField(g *fieldGesture) {
	if !e.fieldCurrent(g) {
		e.cancelDrag()
		return
	}
	if g.loading || g.typing {
		return
	}
	if g.err != nil {
		e.cancelDrag()
		e.fail(g.err)
		return
	}
	if g.field >= meshSlot {
		if !g.hover {
			e.cancelDrag()
			e.status = "Assignment cancelled"
			return
		}
		e.bakeField(g)
		return
	}
	if !g.moved {
		e.startTyping(g)
		return
	}
	e.commitField(g, uuid.UUID{})
}

func (e *studio) commitField(g *fieldGesture, ref uuid.UUID) {
	if !e.fieldCurrent(g) {
		return
	}
	if err := e.freshen(g); err != nil {
		e.partsDone("", err)
		return
	}
	if g.field < 0 {
		e.commitGesture(g, ref)
		return
	}
	label := "Set " + fieldNames[g.field]
	var err error
	if g.transform != nil {
		err = g.transform.commit(e, label)
	} else {
		var cmds []core.Command
		for _, id := range g.ids {
			n, ok := e.find(id)
			if !ok {
				e.cancelDrag()
				return
			}
			var field core.FieldID
			var value core.Value
			switch g.field {
			case meshSlot:
				if n.mesh.Mesh == ref {
					continue
				}
				field, value = 1, core.UUIDValue(ref)
			case materialSlot:
				if n.mesh.Material == ref {
					continue
				}
				field, value = 2, core.UUIDValue(ref)
			default:
				if n.mesh.Color == g.colors[id] {
					continue
				}
				field, value = 3, core.Vec4Value(n.mesh.Color)
			}
			cmds = append(cmds, core.SetField(id, gfx.MeshInstanceComponentID, field, value))
		}
		if len(cmds) > 0 {
			err = g.scene.Document.Edit(label, cmds...)
		}
	}
	e.partsDone(label, err)
}

func (e *studio) bakeField(g *fieldGesture) {
	lib, slot := e.library, g.field
	if g.part != nil {
		slot = g.part.slot
	}
	g.loading = true
	e.status = "Checking " + g.item.Path + "    /    Esc cancels"
	e.painted = image.Point{}
	post := e.view.w.App().Post
	err := lib.group.Go("inspector reference", func(ctx context.Context) error {
		ref, err := lib.fieldReference(ctx, g.item, slot)
		return post(func() {
			if e.componentGesture() != g {
				return
			}
			if !e.fieldCurrent(g) || !slices.Contains(lib.items, g.item) {
				e.cancelDrag()
				e.status = "Selection or source changed"
				return
			}
			if err != nil {
				e.cancelDrag()
				e.fail(err)
				return
			}
			e.commitField(g, ref)
		})
	})
	if err != nil {
		e.cancelDrag()
		e.fail(err)
	}
}

func (l *library) fieldReference(ctx context.Context, item browser.Item, field componentField) (uuid.UUID, error) {
	l.importMu.Lock()
	defer l.importMu.Unlock()
	root, err := os.OpenRoot(l.baker.WatchRoot())
	if err != nil {
		return uuid.UUID{}, err
	}
	defer root.Close()
	items, err := browser.ListContext(ctx, root)
	if err != nil {
		return uuid.UUID{}, err
	}
	if !slices.Contains(items, item) {
		return uuid.UUID{}, fmt.Errorf("Source changed: %s", item.Path)
	}
	r, err := l.baker.Bake(ctx, item.Path)
	if err != nil {
		return uuid.UUID{}, err
	}
	if r.GUID == item.ID {
		for _, o := range r.Outputs {
			if field == meshSlot && item.Importer == "gltf" && o.Kind == assets.KindMesh && o.Name == "mesh/0" ||
				field == materialSlot && item.Importer == "material" && o.Kind == assets.KindMaterial && o.GUID == item.ID {
				return o.GUID.UUID(), nil
			}
		}
	}
	return uuid.UUID{}, fmt.Errorf("%s has no matching %s", item.Path, fieldNames[field])
}

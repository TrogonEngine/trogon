package studio

import (
	"fmt"
	"image"
	"math"
	"uuid"
)

// A drag moves the picked marker across its horizontal plane, or in the
// 2D view across the XY plane, snapped to the grid. Until release it
// shows only in the hierarchy, inspector and viewport. Release commits
// one edit, so one undo returns the marker to exactly where it was
// picked, never to a position in between.
type drag struct {
	slide     func(image.Point) // a slider of a view setting, which is no edit
	field     *fieldGesture
	box       *boxDrag
	dock      *dockDrag
	tree      *treeDrag
	bar       *barDrag
	tab       *tabDrag
	add       *addDrag
	asset     *assetDrag // a file on its way from the assets panel
	transform *transformDrag
	vertex    *vertexDrag // non-nil when a polygon handle owns this gesture
	note      string      // beside the pointer: how far
	tiles     *tileStroke // non-nil while a tile tool paints the map id
	id        uuid.UUID
	from      vec // local position when picked
	pose      vec // world position when picked
	anchor    vec // where the pointer met the marker's plane
	to        vec // snapped local position
}

func (e *studio) snap(v float32) float32 {
	if !e.snapping() {
		return v
	}
	step := e.gridSize()
	return float32(math.Round(float64(v/step))) * step
}

// grab starts a drag of the selected marker from pt in the viewport.
func (e *studio) grab(pt, size image.Point) {
	if e.none() || !e.tools().DragToMove || e.conflict != nil || e.current().land != nil || e.current().locked {
		return
	}
	n := e.current()
	if e.editable3D() {
		g := gizmoFrame{pivot: n.pose.Position, axes: [3]vec{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, viewport: e.viewRect(size)}
		e.beginTransform(g, transformHandle{planeHandle, e.view.dragPlane()}, pt)
		return
	}
	anchor, ok := e.view.ground(e.viewRect(size), pt, n.pose.Position[1])
	if e.flat {
		anchor, ok = e.plane(e.viewRect(size), pt), true
	}
	if ok {
		e.drag = &drag{id: n.id, from: n.local, pose: n.pose.Position, anchor: anchor, to: n.local}
	}
}

// dragTo previews the drag with the pointer at pt.
func (e *studio) dragTo(pt, size image.Point) {
	d := e.drag
	if d == nil {
		return
	}
	if d.slide != nil {
		d.slide(pt)
		e.redraw()
		return
	}
	if d.field != nil {
		e.moveField(d.field, pt, size)
		return
	}
	if d.dock != nil {
		e.moveDock(pt, size)
		return
	}
	if d.tree != nil {
		e.dragTree(d.tree, pt)
		return
	}
	if d.bar != nil {
		e.dragBar(d.bar, pt)
		return
	}
	if d.add != nil {
		e.moveAdd(d.add, pt)
		return
	}
	if d.tab != nil {
		e.moveTab(d.tab, pt)
		return
	}
	if d.asset != nil {
		e.moveAssetDrag(d.asset, pt)
		return
	}
	if e.press.still(pt) {
		return
	}
	if d.box != nil {
		e.dragBox(d.box, pt, size)
		return
	}
	if d.transform != nil {
		e.dragTransform(d.transform, pt, size)
		return
	}
	if d.vertex != nil {
		e.dragVertex(d, pt, size)
		return
	}
	if d.tiles != nil {
		e.strokeTo(d.tiles, pt, size)
		return
	}
	at, ok := e.view.ground(e.viewRect(size), pt, d.pose[1])
	if e.flat {
		at, ok = e.plane(e.viewRect(size), pt), true
	}
	if !ok {
		return
	}
	to := d.from.Add(at.Sub(d.anchor))
	plane := ""
	if e.flat {
		to[0], to[1], to[2] = e.snap(to[0]), e.snap(to[1]), d.from[2]
		plane = fmt.Sprintf("X %.2f   Y %.2f", to[0], to[1])
	} else {
		to[0], to[1], to[2] = e.snap(to[0]), d.from[1], e.snap(to[2])
		plane = fmt.Sprintf("X %.2f   Z %.2f", to[0], to[2])
	}
	if to == d.to {
		return
	}
	d.to, d.note = to, plane
	for i := range e.nodes {
		if n := &e.nodes[i]; n.id == d.id {
			n.local = to
			pose := d.pose.Add(to.Sub(d.from))
			dx, dy := pose[0]-n.pose.Position[0], pose[1]-n.pose.Position[1]
			n.box.MinX, n.box.MaxX, n.box.MinY, n.box.MaxY = n.box.MinX+dx, n.box.MaxX+dx, n.box.MinY+dy, n.box.MaxY+dy
			n.pose.Position = pose
		}
	}
	note := "Free move"
	if e.snapping() {
		note = fmt.Sprintf("Snap %.2f m", e.gridSize())
	}
	e.status = fmt.Sprintf("Moving    /    %s    /    %s    /    Esc cancels", plane, note)
	e.redraw()
}

// release ends the drag with one edit, or none if the marker is back where
// it started.
func (e *studio) release() {
	if q := e.pendingPick; q != nil {
		q.released = true
		return
	}
	e.releaseStage()
	if e.char.pose != nil {
		e.char.pose.scrubbing = false
	}
	if e.endClick() {
		return
	}
	e.releaseRow()
	d := e.drag
	if d == nil {
		return
	}
	if d.slide != nil {
		e.drag = nil
		e.redraw()
		return
	}
	if d.field != nil {
		e.releaseField(d.field)
		return
	}
	if d.dock != nil {
		e.stopDock(true)
		return
	}
	e.drag = nil
	if d.add != nil {
		e.dropAdd(d.add)
		return
	}
	if d.tab != nil {
		e.endTab(d.tab)
		return
	}
	if d.bar != nil {
		e.painted = image.Point{}
		return
	}
	if d.asset != nil {
		e.dropAsset(d.asset)
		return
	}
	if d.tree != nil {
		e.dropTree(d.tree)
		return
	}
	if d.box != nil {
		e.releaseBox(d.box)
		return
	}
	var err error
	if x := d.transform; x != nil {
		err = x.err
		if err == nil && x.left {
			d.id, err = e.releaseCopy(x.edit, d.id)
		} else if err == nil {
			err = x.edit.commit(e, x.handle.String())
			e.status = x.handle.String()
		}
	} else if d.vertex != nil {
		err = e.releaseVertex(d)
	} else if d.tiles != nil {
		err = e.endStroke(d.tiles)
	} else if d.to != d.from {
		err = e.place(d.id, d.to)
		e.status = fmt.Sprintf("Moved    /    X %.2f   Z %.2f", d.to[0], d.to[2])
		if e.flat {
			e.status = fmt.Sprintf("Moved    /    X %.2f   Y %.2f", d.to[0], d.to[1])
		}
	}
	if err != nil {
		e.fail(err)
	}
	e.refresh(d.id)
	e.remember()
	e.redraw()
}

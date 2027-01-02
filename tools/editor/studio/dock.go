package studio

import (
	"fmt"
	"image"
	"time"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const (
	minHierarchy, maxHierarchy = 208, 360
	minInspector, maxInspector = 236, 400
)

type dockHandle uint8

const (
	noDock dockHandle = iota
	hierarchyEdge
	inspectorEdge
	hierarchyTitle
	inspectorTitle
)

// The transient gesture owns input like a scene drag. No settings or
// document changes are applied until the release event.
type dockDrag struct {
	size, out                   image.Point
	startX, initial, width      int
	inspector, left, swap, over bool
}

func (e *studio) dockDrag() *dockDrag {
	if e.drag == nil {
		return nil
	}
	return e.drag.dock
}

func (e *studio) swapped() bool {
	return !e.char.on && !e.design.on && e.options().InspectorLeft
}

// Wake the on-demand renderer even if a monitor change only affects scale.
func (e *studio) needsDraw() bool {
	e.bendFrame()
	if e.shot.due(time.Now()) || e.quarterDue(time.Now()) >= 0 || e.picture.path != "" || e.colourDue() {
		return true
	}
	if q := e.pendingPick; q != nil && !q.submitted {
		return true
	}
	if e.painted == (image.Point{}) || e.upload || e.land.Uploads() != e.landDrawn {
		return true
	}
	if e.win == nil {
		return false
	}
	w, h := e.win.FramebufferSize()
	return w > 0 && h > 0 && (e.win.IsMaximized() != e.maximized || e.win.ScaleFactor() != e.displayScale || e.painted != image.Pt(w, h) || e.size != e.displaySize(w, h, e.win.ScaleFactor()))
}

func (e *studio) ensureLayout(out image.Point, scale float64) {
	size := e.displaySize(out.X, out.Y, scale)
	if size != e.size || out != e.painted || scale != e.displayScale || e.win != nil && e.win.IsMaximized() != e.maximized {
		e.displayScale = scale
		e.paintAt(size, out)
	}
}

func overlayPoint(x, y float32, size, out image.Point) image.Point {
	return image.Pt(int(x*float32(size.X)/float32(out.X)), int(y*float32(size.Y)/float32(out.Y)))
}

func (e *studio) canDock() bool {
	return e.apply != nil && !e.bareView() && !e.panelOpen && !e.char.on && !e.design.on && e.play == nil &&
		e.conflict == nil && e.game.host == nil && e.recording == nil && e.compare.run == nil
}

func divider(r image.Rectangle) image.Rectangle {
	x := r.Max.X
	if r.Min.X != 0 {
		x = r.Min.X - 1
	}
	return image.Rect(x-3, r.Min.Y, x+4, r.Max.Y)
}

func (e *studio) dockHandle(pt, size image.Point) dockHandle {
	if e.drag != nil || !e.canDock() || size.X <= 0 || pt.Y <= topH || pt.Y >= size.Y-footH {
		return noDock
	}
	h, _, i := e.docks(size)
	switch {
	case pt.In(divider(h)):
		return hierarchyEdge
	case pt.In(divider(i)):
		return inspectorEdge
	case pt.Y >= h.Min.Y+headH:
		return noDock
	}
	for _, b := range e.buttons {
		if pt.In(b.bounds) {
			return noDock
		}
	}
	if pt.In(h) {
		return hierarchyTitle
	}
	if pt.In(i) {
		return inspectorTitle
	}
	return noDock
}

func (e *studio) beginDock(pt, size image.Point) bool {
	handle := e.dockHandle(pt, size)
	if handle == noDock {
		return false
	}
	h, _, i := e.docks(size)
	d := &dockDrag{
		size: size, out: e.lastOutput, startX: pt.X,
		inspector: handle == inspectorEdge || handle == inspectorTitle,
		swap:      handle == inspectorTitle || handle == hierarchyTitle,
	}
	side, id := h, "hierarchy"
	if d.inspector {
		side, id = i, "inspector"
	}
	if !d.swap && e.shared != nil && e.shared.Values.Studio[id] != nil {
		e.status = "Panel width set by project    /    Choose Inherit in Project settings"
		e.painted = image.Point{}
		return true
	}
	d.left = side.Min.X == 0
	d.initial = side.Dx()
	d.width = e.options().HierarchyWidth
	if d.inspector {
		d.width = e.options().InspectorWidth
	}
	e.drag = &drag{dock: d}
	if d.swap {
		e.status = "Drop on the opposite panel to swap sides    /    Esc cancels"
	} else {
		e.status = "Drag to resize    /    Esc cancels"
	}
	e.painted = image.Point{}
	return true
}

func (d *dockDrag) setWidth(s *Settings, value int) {
	if d.inspector {
		s.InspectorWidth = value
	} else {
		s.HierarchyWidth = value
	}
}

// When a small window compresses both docks proportionally, solve for
// the preferred width giving the requested visible width. Preserve the
// opposite preference and avoid rewriting Auto for a click without motion.
func (e *studio) resizeDock(d *dockDrag, x int) int {
	delta := x - d.startX
	if !d.left {
		delta = -delta
	}
	opts := e.options()
	lo, hi, original := minHierarchy, maxHierarchy, opts.HierarchyWidth
	if d.inspector {
		lo, hi, original = minInspector, maxInspector, opts.InspectorWidth
	}
	if delta == 0 {
		return original
	}
	want := d.initial + delta
	for lo < hi {
		mid := (lo + hi) / 2
		d.setWidth(&opts, mid)
		a, b := e.fitDocks(d.size, opts)
		if d.inspector {
			a = b
		}
		if a < want {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

func (e *studio) moveDock(pt, size image.Point) {
	d := e.dockDrag()
	if d.size != size || !e.canDock() {
		e.stopDock(false)
		return
	}
	if d.swap {
		h, _, i := e.docks(size)
		d.over = pt.In(i)
		if d.inspector {
			d.over = pt.In(h)
		}
	} else {
		d.width = e.resizeDock(d, pt.X)
		h, _, i := e.docks(size)
		name, w := "Hierarchy", h.Dx()
		if d.inspector {
			name, w = "Inspector", i.Dx()
		}
		e.status = fmt.Sprintf("%s    /    %d pt    /    Esc cancels", name, w)
	}
	e.painted = image.Point{}
}

func (e *studio) stopDock(commit bool) {
	d := e.dockDrag()
	e.drag = nil
	e.painted = image.Point{}
	e.status = "Layout unchanged"
	if !commit || !e.canDock() {
		return
	}
	next := e.personal()
	if d.swap {
		if !d.over {
			return
		}
		next.InspectorLeft = !next.InspectorLeft
	} else {
		d.setWidth(&next, d.width)
	}
	if next == e.personal() {
		return
	}
	e.change(next)
	if e.prefsFailed {
		e.status = "Could not save layout    /    Check Studio settings"
		return
	}
	e.status = "Layout saved"
}

func (e *studio) paintDockGesture(p painter) {
	if !e.canDock() {
		return
	}
	h, _, i := e.docks(p.size)
	handle := e.dockHandle(e.mouse, p.size)
	if d := e.dockDrag(); d != nil {
		if d.swap {
			target := i
			if d.inspector {
				target = h
			}
			tint := uint32(theme.Bevel)
			if d.over {
				tint = theme.Jade
			}
			outline(p.fill, target, tint, 2)
			return
		}
		handle = hierarchyEdge
		if d.inspector {
			handle = inspectorEdge
		}
	}
	switch handle {
	case hierarchyEdge, inspectorEdge:
		r := divider(h)
		if handle == inspectorEdge {
			r = divider(i)
		}
		p.fill(r.Inset(2), theme.Jade)
	case hierarchyTitle, inspectorTitle:
		r := h
		if handle == inspectorTitle {
			r = i
		}
		p.hline(r.Min.X, r.Max.X, r.Min.Y+headH-1, theme.Jade)
	}
}

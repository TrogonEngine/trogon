package studio

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/extension"
	"github.com/trogonengine/editor/layout"
	"github.com/trogonengine/editor/map2d"
	"github.com/trogonengine/editor/project"
	theme "github.com/trogonengine/ui/style/studio"
)

const keyPlay = platform.KeyF1 + 4

type button struct {
	name, role, value, shortcut string
	disabled, selected, editing bool
	unavailable                 error
	bounds                      image.Rectangle
	key                         platform.Key
	ctrl                        bool
	index                       int
	begin                       func(image.Point)  // optional pointer gesture, do remains keyboard activation
	do                          func()             // a panel action, when key is 0
	field                       string             // the 2D inspector's component/field.lane, for do
	step                        int                // its direction, -1 or 1
	tip                         string             // what it does; see tip.go
	slide                       func(dir int)      // the left and right keys of a slider
	extend                      *extension.Command // a plugin command, run on the selection
}

func logical(w, h int, scale float64) image.Point {
	s := max(1/max(0.1, scale), 960/float64(w), 600/float64(h))
	return image.Pt(int(math.Round(float64(w)*s)), int(math.Round(float64(h)*s)))
}

// Panels are narrower in a small window, so that the viewport keeps room.
func leftWidth(size image.Point) int  { return max(208, min(248, size.X/6)) }
func rightWidth(size image.Point) int { return max(236, min(280, size.X/5)) }

// docks returns panels by purpose, in hierarchy, tool and inspector order.
// The tool panel stays next to the viewport. mid is the panel of a
// graph, layout, screen or character, and empty without one.
func (e *studio) docks(size image.Point) (leftDock, mid, rightDock image.Rectangle) {
	v := e.viewRect(size)
	leftDock = image.Rect(0, v.Min.Y, v.Min.X-1, v.Max.Y)
	_, rw := e.dockWidths(size)
	rightDock = image.Rect(size.X-rw, v.Min.Y, size.X, v.Max.Y)
	if v.Max.X+1 < rightDock.Min.X {
		mid = image.Rect(v.Max.X+1, v.Min.Y, rightDock.Min.X-1, v.Max.Y)
	}
	if e.swapped() {
		return rightDock, mid, leftDock
	}
	return leftDock, mid, rightDock
}

func (e *studio) panel(w, h int) image.Rectangle {
	if w < 1 || h < 1 {
		return image.Rectangle{}
	}
	size := e.displaySize(w, h, e.win.ScaleFactor())
	r, out := e.viewRect(size), image.Pt(w, h)
	return image.Rectangle{Min: toPixels(r.Min, size, out), Max: toPixels(r.Max, size, out)}
}

// logicalAt converts a physical pointer position to the overlay's points.
func (e *studio) logicalAt(x, y float32) (pt, size image.Point, ok bool) {
	w, h := e.win.FramebufferSize()
	if w < 1 || h < 1 || e.size.X < 1 {
		return pt, size, false
	}
	out := image.Pt(w, h)
	if out != e.lastOutput || e.displaySize(w, h, e.win.ScaleFactor()) != e.size {
		// Ignore stale hit regions while waiting for a resize or scale repaint.
		if e.componentGesture() != nil {
			e.cancelDrag()
		}
		if e.dockDrag() != nil {
			e.stopDock(false)
		}
		return pt, size, false
	}
	return overlayPoint(x, y, e.size, out), e.size, true
}

const keyCanvas = platform.KeyU // the screen view

func (e *studio) click(x, y float32, ctrl bool) {
	if pt, size, ok := e.logicalAt(x, y); ok {
		e.hitPixel(pt, size, ctrl, image.Pt(int(x), int(y)))
	}
}

func (e *studio) pointer(x, y float32) {
	if pt, size, ok := e.logicalAt(x, y); ok {
		e.hover(pt)
		if q := e.pendingPick; q != nil && !q.released {
			q.last = pt
			return
		}
		if v := e.char.pose; v != nil && v.scrubbing && e.play == nil && !e.panelOpen {
			v.scrub(pt.X)
			e.redraw()
			return
		}
		if e.look != nil {
			e.lookTo(pt, size)
			return
		}
		e.press.still(pt)
		if e.drag == nil {
			return
		}
		e.dragTo(pt, size)
	}
}

// hover follows the pointer and repaints when it enters or leaves a button.
func (e *studio) hover(pt image.Point) {
	under := func(pt image.Point) int {
		return slices.IndexFunc(e.buttons, func(b button) bool { return pt.In(b.bounds) })
	}
	before := under(e.mouse)
	oldDock := e.dockHandle(e.mouse, e.size)
	e.mouse = pt
	if (under(pt) != before || oldDock != e.dockHandle(pt, e.size)) && e.drag == nil {
		e.painted = image.Point{}
	}
}

// hit acts on a click. With ctrl, a hierarchy row or a marker joins or
// leaves the selection instead of replacing it.
func (e *studio) hit(pt, size image.Point, ctrl bool) {
	e.hitPixel(pt, size, ctrl, toPixels(pt, size, e.lastOutput))
}

func (e *studio) hitPixel(pt, size image.Point, ctrl bool, pixel image.Point) {
	e.pendingPick, e.look, e.press.down = nil, nil, false
	if e.hitMenu(pt) {
		return
	}
	if g := e.componentGesture(); g != nil {
		// A click elsewhere accepts what was typed, like Enter.
		if g.typing && g.typed() && g.err == nil && e.fieldCurrent(g) {
			e.commitField(g, uuid.UUID{})
			e.paintAt(size, e.lastOutput)
		}
		if e.componentGesture() != nil {
			e.cancelDrag()
		}
	}
	e.access.returns = nil
	e.leaveControls()
	if d := e.frameReport.inspect; d != nil && pt.In(d.bounds) && e.closing == nil {
		d.selectPixel(pt)
		e.painted = image.Point{}
		return
	}
	if e.previewDoc != nil || e.surfaceEditor != nil || e.frameReport.open || e.panelOpen || e.closing != nil {
		if e.draft != nil && e.closing == nil {
			e.draft.input = nil
		}
		for _, b := range e.buttons {
			if pt.In(b.bounds) && b.do != nil && !b.disabled {
				b.do()
				e.painted = image.Point{}
				break
			}
		}
		return
	}
	if e.compare.run != nil {
		for _, b := range e.buttons {
			if pt.In(b.bounds) && strings.HasPrefix(b.field, "compare/") {
				e.activateControl(b, ctrl)
				break
			}
		}
		return
	}
	if v := e.char.pose; v != nil && !e.panelOpen && e.play == nil && pt.In(v.bar.Inset(-7)) {
		v.scrubbing = true
		v.scrub(pt.X)
		e.redraw()
		return
	}
	if e.char.draft != nil {
		for _, b := range e.buttons {
			if pt.In(b.bounds) && strings.HasPrefix(b.field, "dialogue/") && b.do != nil {
				b.do()
				e.painted = image.Point{}
				break
			}
		}
		return
	}
	if e.recording != nil {
		for _, b := range e.buttons {
			if pt.In(b.bounds) && (b.key == keyPlay || b.key == platform.KeyEscape) {
				e.execute(b.key, false)
				break
			}
		}
		return
	}
	if e.assetPanel != nil {
		for _, b := range e.buttons {
			if pt.In(b.bounds) && strings.HasPrefix(b.field, "assets/") {
				e.activateControl(b, ctrl)
				break
			}
		}
		return
	}
	if !ctrl && e.beginDock(pt, size) {
		return
	}
	for _, b := range e.buttons {
		if !pt.In(b.bounds) {
			continue
		}
		if b.unavailable != nil {
			e.fail(b.unavailable)
			e.redraw()
			return
		}
		if b.begin != nil && !b.disabled {
			b.begin(pt)
			return
		}
		e.activateControl(b, ctrl)
		return
	}
	if e.char.on {
		return
	}
	if e.design.on {
		return // Empty space in the designer cannot select scene objects.
	}
	if e.logicCanvas() && pt.In(e.viewRect(size)) {
		return
	}
	if !ctrl && e.componentFields && e.canShowFields() && e.propBrush != (uuid.UUID{}) && e.propBrush == e.current().id && pt.In(e.viewRect(size)) {
		if err := e.stampProps(e.viewRect(size), pt); err != nil {
			e.fail(err)
		}
		e.redraw()
		return
	}
	e.pressView(pt, pixel, ctrl)
	if e.flat && !ctrl && e.grabVertex(pt, size) || !e.flat && e.grabHandle(pt, size) {
		e.press.handle = true
		e.redraw()
		return
	}
	if e.flat {
		e.selectAt(e.pickFlat(e.viewRect(size), pt), pt, size, ctrl)
	} else if e.win != nil {
		e.queuePick(pixel, pt, size, ctrl)
	} else {
		e.selectAt(e.view.pick(e.nodes, e.viewRect(size), pt), pt, size, ctrl)
	}
}

func (e *studio) selectAt(i int, pt, size image.Point, ctrl bool) {
	if i < 0 {
		e.beginBox(pt, size, ctrl)
	} else {
		if !ctrl && e.follows(pt) {
			i = e.selected // a click goes behind it on release, a drag moves it
		}
		if !ctrl && !e.flat && e.marked(e.nodes[i].id) && e.play == nil {
			e.selected = i
		} else {
			e.pick(i, ctrl)
		}
		if !ctrl {
			e.grab(pt, size)
		}
		e.remember()
		e.redraw()
	}
}

// activateControl is shared by pointer and keyboard. Settings commands update
// only the settings overlay and must never fall through to scene selection.
func (e *studio) activateControl(b button, ctrl bool) {
	if b.disabled || e.conflict != nil || e.compare.run != nil && !strings.HasPrefix(b.field, "compare/") {
		return
	}
	switch {
	case e.panelOpen:
		if b.do != nil {
			b.do()
			e.painted = image.Point{}
		}
	case b.key != 0:
		e.execute(b.key, b.ctrl)
	case b.do != nil:
		if e.char.machine != nil {
			// Graph actions may replace slices referenced by the displayed controls.
			e.buttons = nil
		}
		b.do()
		e.redraw()
	case b.extend != nil:
		e.extend(*b.extend)
	default:
		keepGraph := !ctrl && e.logicCanvas()
		if c := e.logic.checks; keepGraph && c != nil && c.replay != nil && e.selectReplayGraph(c.replay, b.index) {
			e.redraw()
			return
		}
		if r := e.logic.review; keepGraph && e.play == nil && r != nil {
			if index := r.index(e.nodes[b.index].id); index >= 0 {
				e.selectReviewTarget(r, index)
				e.redraw()
				return
			}
		}
		e.pick(b.index, ctrl)
		if keepGraph && e.current().id != e.logic.id && e.logicAvailable() {
			if _, ok := e.logicGraph(); ok {
				e.logic = logicPanel{id: e.current().id, doc: e.scene.Document, paused: e.logic.paused}
			}
		}
		if !ctrl {
			e.focusPicked()
		}
		e.remember()
		e.redraw()
	}
}

// paint draws the window's overlay at one pixel per logical point.
func (e *studio) paint(size image.Point) { e.paintAt(size, size) }

// target is what the painter draws on: the GPU UI's next frame, or the CPU
// layer.
func (e *studio) target() target {
	if e.gpu != nil {
		return e.gpu
	}
	return raster{e.layer, &e.labels}
}

// paintAt draws the overlay of a window of size logical points into out
// pixels, in a new layer or as the GPU UI's next frame. It also lays out the
// buttons. The 3D viewport stays transparent.
func (e *studio) paintAt(size, out image.Point) {
	if g := e.componentGesture(); g != nil && (size != g.size || out != g.out || !e.fieldCurrent(g)) {
		e.cancelDrag()
	}
	if e.componentFields && !e.canShowFields() {
		e.componentFields = false
	}
	if d := e.dockDrag(); d != nil && (size != d.size || d.out != out) {
		e.stopDock(false)
	}
	e.size, e.painted, e.changed = size, out, image.Rectangle{}
	e.lastOutput = out
	if e.gpu != nil {
		e.gpu.size, e.gpu.ops, e.gpu.top = out, e.gpu.ops[:0], 0
	} else {
		e.layer = image.NewRGBA(image.Rectangle{Max: out})
	}
	e.buttons = e.buttons[:0]
	e.tips.areas = e.tips.areas[:0]
	e.labels.begin()
	p := painter{e: e, dst: e.target(), size: size, out: out}
	defer e.paintAccess(p)
	if e.mapLayer.pass != nil && !e.mapVisible() {
		e.mapLayer.pass.Set(nil)
	}
	if e.closing != nil {
		e.paintClose(p)
		return
	}
	if e.previewDoc != nil {
		e.paintPreview(p)
		return
	}
	if e.surfaceEditor != nil {
		e.paintSurface(p)
		return
	}
	if e.frameReport.open {
		e.paintFrameReport(p)
		return
	}
	if e.assetPanel != nil {
		e.paintAssetPanel(p)
		return
	}
	if e.panelOpen {
		e.paintSettings(p)
		return
	}
	view := e.viewRect(size)
	if !e.machineLayer.active && (e.design.on || e.char.on || (e.flat && e.mapLayer.pass == nil)) {
		p.fill(image.Rectangle{Max: size}, theme.Edge)
	} else {
		// The scene shows through the viewport, so nothing may be drawn there.
		p.fill(image.Rect(0, 0, size.X, view.Min.Y), theme.Edge)
		p.fill(image.Rect(0, view.Max.Y, size.X, size.Y), theme.Edge)
		p.fill(image.Rect(0, view.Min.Y, view.Min.X, view.Max.Y), theme.Edge)
		p.fill(image.Rect(view.Max.X, view.Min.Y, size.X, view.Max.Y), theme.Edge)
	}
	switch {
	case e.design.on:
		e.paintDesign(p)
	case e.char.on:
		e.paintCharacter(p)
	default:
		e.paintScene(p)
		e.paintDockGesture(p)
		if e.game.host != nil {
			e.paintGame(p, view)
			_, _, inspector := e.docks(p.size)
			e.paintWorkers(p, inspector)
		}
	}
	if e.play != nil || e.game.host != nil {
		outline(p.fill, view, theme.Orange, 2)
	}
	e.paintTop(p)
	e.paintFoot(p)
	if e.char.machine != nil {
		e.buttons = slices.DeleteFunc(e.buttons, func(b button) bool { return !strings.HasPrefix(b.field, "machine/") })
	}
	if e.char.reimport != nil {
		e.buttons = slices.DeleteFunc(e.buttons, func(b button) bool { return !strings.HasPrefix(b.field, "reimport/") })
	}
	if e.compare.run != nil {
		e.buttons = slices.DeleteFunc(e.buttons, func(b button) bool { return !strings.HasPrefix(b.field, "compare/") })
	}
	if e.game.host != nil {
		e.buttons = slices.DeleteFunc(e.buttons, func(b button) bool { return b.key != keyPlay && !strings.HasPrefix(b.field, "worker/") })
	}
	if e.gpu != nil && (e.char.draft != nil || e.menu != nil || e.tips.shown) {
		e.gpu.top = len(e.gpu.ops)
	}
	if e.char.draft != nil {
		e.paintDialogueDraft(p)
	}
	e.paintMenu(p)
	e.paintTip(p)
}

// title is the open file, and whether it has unsaved edits.
func (e *studio) title() (name string, dirty bool) {
	switch {
	case e.design.on:
		return filepath.Base(e.design.s.Path()), e.design.s.Dirty()
	case e.char.on:
		return filepath.Base(e.char.ed.Path()), e.char.ed.Dirty()
	}
	return filepath.Base(e.scene.Path), e.scene.Document.Dirty()
}

// unsaved reports edits in any open view; Ctrl+S saves them all.
func (e *studio) unsaved() bool {
	return e.previewDoc != nil && e.previewDoc.dirty || e.surfaceEditor != nil && e.surfaceEditor.doc.Dirty() || e.design.s != nil && e.design.s.Edited() || e.char.ed != nil && e.char.ed.Dirty() ||
		slices.ContainsFunc(e.open, func(s *project.Scene) bool { return s.Document.Dirty() })
}

// views are the four ways to look at a project, with the key that toggles
// each one over the 3D view.
var views = []struct {
	name, icon, key string
	toggle          platform.Key
}{{"3D", "cube", "", 0}, {"2D", "tile", "V", keyFlat}, {"Screen", "screen", "U", keyCanvas}, {"Character", "person", "C", keyCharacter}}

func (e *studio) viewIndex() int {
	switch {
	case e.design.on:
		return 2
	case e.char.on:
		return 3
	case e.flat:
		return 1
	}
	return 0
}

// show switches to view i with the same keys a person presses. A view that
// refuses to close, such as a playing screen, says why and stays.
func (e *studio) show(i int) {
	if at := e.viewIndex(); at >= 2 && at != i {
		e.execute(views[at].toggle, false)
		if e.viewIndex() == at {
			return
		}
	}
	at := e.viewIndex()
	switch {
	case at == i:
	case i == 0:
		e.execute(keyFlat, false)
	default:
		e.execute(views[i].toggle, false)
	}
}

func (e *studio) paintTop(p painter) {
	w, mid := p.size.X, topH/2
	p.fill(image.Rect(0, 0, w, topH), theme.Rail)
	p.icon("trogon-logo", pad+14, mid, 28, 0)
	if e.char.machine != nil {
		p.text(image.Rect(50, 0, w/2, topH), e.char.ed.Path(), theme.Body, theme.Bright, true)
		p.put(image.Rect(w/2, 0, w-pad, topH), "Animation graph", theme.Body, theme.Jade, true, alignRight)
		return
	}
	if e.char.reimport != nil {
		p.text(image.Rect(50, 0, w/2, topH), e.char.ed.Path(), theme.Body, theme.Bright, true)
		p.put(image.Rect(w/2, 0, w-pad, topH), "Review reimport", theme.Body, theme.Jade, true, alignRight)
		return
	}

	edge := e.paintWindowControls(p, topH)
	playWidth, saveWidth := 108, 82
	playKey, playLabel, saveLabel := functionKey(e.options().PlayKey), "Play", "Save"
	if e.game.dir != "" && !e.design.on && !e.char.on {
		playLabel = "Run Go"
	}
	if w < 1160 {
		playWidth, saveWidth, playKey, saveLabel = 80, 38, "", ""
	}
	if w < 1030 {
		playWidth, playLabel = 38, ""
	}
	// The view switch keeps the middle; the title and commands take the sides.
	// Give the longer view names space even at the minimum window width.
	cell := min(100, 88+max(0, w-960)/8)
	const inset, gap = 4, 2
	group := image.Rect(0, 0, cell*len(views)+2*inset+gap*(len(views)-1), 40)
	commands := playWidth + 12 + saveWidth + 12 + 2*36
	left := min((w-group.Dx())/2-16, edge-commands-12-group.Dx())
	group = group.Add(image.Pt(left, mid-group.Dy()/2))
	next := group.Min.X + inset
	p.box(group, 7, theme.Coal, theme.Seam)
	for i, v := range views {
		width := cell + 12
		if i < 2 {
			width = cell - 12
		}
		r := image.Rect(next, group.Min.Y+inset, next+width, group.Max.Y-inset)
		next = r.Max.X + gap
		fg, tint, on := uint32(theme.Quiet), uint32(theme.Quiet), e.viewIndex() == i
		var reason error
		if i == 2 && e.design.s == nil {
			reason = errNoScreen
		} else if i == 3 && e.char.ed == nil {
			reason = errNoCharacter
		}
		switch {
		case on:
			p.box(r, 5, theme.Raised, theme.Bevel)
			fg, tint = theme.Bright, theme.Jade
		case reason != nil:
			fg, tint = 0x5f666d, 0x5f666d
		case p.over(r):
			fg, tint = theme.Bright, theme.Bright
		}
		label := v.name
		if v.toggle == keyCanvas {
			label = "UI Design"
		}
		tw := p.width(label, theme.Small, on)
		x := r.Min.X + (r.Dx()-tw-20)/2
		p.icon(v.icon, x+7, mid, 14, tint)
		p.text(image.Rect(x+20, r.Min.Y, r.Max.X, r.Max.Y), label, theme.Small, fg, on)
		p.register(r, button{name: v.name + " view", role: "tab", shortcut: v.key, selected: on, disabled: reason != nil, unavailable: reason, field: "view/" + v.name, do: func() { e.show(i) }})
	}

	name, dirty := e.title()
	if e.options().ShowPaths {
		switch {
		case e.design.on:
			name = e.design.s.Path()
		case e.char.on:
			name = e.char.ed.Path()
		default:
			name = e.scene.Path
		}
	}
	x, x1 := pad+38, group.Min.X-16
	if e.play == nil && e.design.live == nil && e.program == nil {
		if e.apply != nil {
			r := image.Rect(x1-36, mid-18, x1, mid+18)
			if p.over(r) {
				p.box(r, 6, theme.Raised, theme.Bevel)
			}
			p.icon("settings", x1-18, mid, 18, theme.Soft)
			p.register(r, button{name: "Studio settings", shortcut: "Ctrl+,", field: "settings", do: e.toggleSettings})
			x1 = r.Min.X - 8
		}
		r := image.Rect(x1-36, mid-18, x1, mid+18)
		if p.over(r) {
			p.box(r, 6, theme.Raised, theme.Bevel)
		}
		p.icon("assets", x1-18, mid, 18, theme.Soft)
		p.register(r, button{name: "Project settings", shortcut: "Ctrl+.", field: "project", do: e.openProjectPanel})
		x1 = r.Min.X - 8
	}
	if n := len(e.open); n > 1 && !e.design.on && !e.char.on {
		note := fmt.Sprintf("%d of %d", slices.Index(e.open, e.scene)+1, n)
		nw := p.width(note, theme.Small, false)
		end := min(x1, x+p.width(name, theme.Body, true)+nw+36)
		r := image.Rect(end-nw-16, mid-12, end, mid+12)
		bg := uint32(theme.Steel)
		if p.over(r) {
			bg = theme.Raised
		}
		p.box(r, 5, bg, theme.Bevel)
		p.put(r, note, theme.Small, theme.Soft, false, alignMid)
		p.register(r, button{key: platform.KeyTab, ctrl: true, name: "Next scene", value: note, shortcut: "Ctrl+Tab"})
		x1 = r.Min.X - 8
	}
	if dirty {
		x1 -= 14
	}
	x = p.text(image.Rect(x, 0, x1, topH), name, theme.Body, theme.Bright, true)
	if dirty {
		p.box(image.Rect(x+7, mid-3, x+13, mid+3), 3, theme.Warn, theme.Warn)
	}

	if e.recording != nil {
		p.button(image.Rect(edge-104, mid-15, edge, mid+15), action{label: "Keep", key: functionKey(e.options().PlayKey), primary: true}, press(keyPlay, false))
		p.button(image.Rect(edge-226, mid-15, edge-112, mid+15), action{label: "Discard", key: "Esc"}, press(platform.KeyEscape, false))
		return
	}
	if e.game.host != nil || e.play != nil || e.design.live != nil {
		r := image.Rect(edge-108, mid-17, edge, mid+17)
		p.button(r, action{icon: "stop", label: "Stop", key: functionKey(e.options().PlayKey), primary: true}, press(keyPlay, false))
		mode := "Playing a copy"
		if e.program != nil && e.program.pending != nil {
			mode = "Reload on Stop"
		}
		if e.game.host != nil {
			mode = "Go preview · Esc to stop"
		}
		p.put(image.Rect(group.Max.X+8, 0, r.Min.X-12, topH), mode, theme.Small, theme.Orange, true, alignRight)
		return
	}
	r := image.Rect(edge-playWidth, mid-17, edge, mid+17)
	p.button(r, action{icon: "play", label: playLabel, key: playKey, primary: true}, press(keyPlay, false))
	if e.program != nil {
		e.paintCodeStatus(p, group.Max.X+8, r.Min.X-12, mid)
		return
	}
	save := image.Rect(r.Min.X-12-saveWidth, r.Min.Y, r.Min.X-12, r.Max.Y)
	p.button(save, action{icon: "save", label: saveLabel, off: !dirty && !e.unsaved()}, press(platform.KeyS, true))
	for i, a := range []struct {
		icon string
		key  platform.Key
	}{{"redo", platform.KeyY}, {"undo", platform.KeyZ}} {
		b := image.Rect(save.Min.X-12-36*(i+1), r.Min.Y, save.Min.X-14-36*i, r.Max.Y)
		tint := uint32(theme.Soft)
		if p.over(b) {
			p.box(b, 5, theme.Steel, theme.Steel)
			tint = theme.Bright
		}
		p.icon(a.icon, (b.Min.X+b.Max.X)/2, mid, 16, tint)
		p.register(b, button{name: humanize(a.icon), key: a.key, ctrl: true})
	}
}

// hints are the keys of the view in front, the most useful first.
func (e *studio) hints() [][2]string {
	if e.access.browsing {
		keys := [][2]string{{"Tab", "Next object"}, {"Shift+Tab", "Previous"}, {"Esc", "Leave tree"}}
		if e.design.on {
			keys = append(keys, [2]string{"Shift+Up/Down", "Reorder"})
		}
		return append(keys, [2]string{"Del", "Delete"})
	}
	if e.access.focus != "" {
		return [][2]string{{"Tab", "Next control"}, {"Shift+Tab", "Previous"}, {"Enter", "Activate"}, {"Esc", "Leave controls"}}
	}
	if e.program != nil && e.logicCanvas() {
		if e.logic.mapView {
			return [][2]string{{"↑ ↓", "Browse signals"}, {"Wheel", "Browse signals"}}
		}
		return [][2]string{{"↑ ↓", "Select step"}, {"Wheel", "Browse graph"}}
	}
	undo := [2]string{"Ctrl+Z", "Undo"}
	switch {
	case e.logicCanvas() && e.logic.mapView:
		return [][2]string{{"↑ ↓", "Browse signals"}, {"Wheel", "Browse signals"}, undo}
	case e.logicCanvas():
		return [][2]string{{"↑ ↓", "Select step"}, {"Wheel", "Browse graph"}, undo}
	case e.recording != nil:
		return [][2]string{{"Left Right", "Move"}, {"Space", "Jump"}, {"Down", "Drop"}, {"Esc", "Discard"}}
	case e.design.live != nil:
		return [][2]string{{functionKey(e.options().PlayKey), "Stop"}}
	case e.design.on:
		return [][2]string{{"Drag item", "Reorder"}, {"Shift+drag", "Move widget"}, {"Arrows", "Move or reorder"}, {"Esc", "Container"}, {"Del", "Delete"}, {"Ctrl+L", "Language"}, undo, {"U", "3D view"}}
	case e.char.machine != nil:
		return [][2]string{{"Space", "Play / pause"}, {"Right", "Step"}, {"Home", "Restart"}, {"Esc", "Cancel"}}
	case e.char.reimport != nil:
		return [][2]string{{"Up Down", "Reference"}, {"Left Right", "Replacement"}, {"Esc", "Cancel"}}
	case e.char.aud != nil:
		return [][2]string{{"Space", "Pause"}, {"Left Right", "Step a frame"}, {"Home", "Restart"}, {functionKey(e.options().PlayKey), "Stop"}}
	case e.char.on && e.char.rig != nil && e.char.rig.hierarchy != nil:
		return [][2]string{{"Arrows", "Joint"}, {"Esc", "Back to rig"}, undo}
	case e.char.on && e.char.rig != nil:
		return [][2]string{{"Up Down", "Slot"}, {"Left Right", "Joint"}, {"Esc", "Done"}, undo}
	case e.char.on && e.char.pose != nil:
		return [][2]string{{"Left Right", "Frame"}, {"Up Down", "Track"}, {"PgUp PgDn", "Key"}, {"Esc", "Done"}, undo}
	case e.char.on && e.char.clips != nil:
		return [][2]string{{"Up Down", "Choose clip"}, {functionKey(e.options().PlayKey), "Preview"}, {"Enter", "Apply"}, {"Esc", "Cancel"}}
	case e.char.on && e.char.showCamera:
		return [][2]string{{"Q E", "Orbit"}, {"W S", "Tilt"}, {"− +", "Zoom"}, {"0", "Reset"}, {"O", "Morphs"}}
	case e.char.on && e.char.showLight:
		return [][2]string{{"H", "Show morphs"}, {"L", "Next line"}, {"F", "Face keys"}, {"K", "Body keys"}, {functionKey(e.options().PlayKey), "Audition"}}
	case e.char.on:
		return [][2]string{{"Tab", "Next slot"}, {"[ ]", "Swap part"}, {"M", "Next morph"}, {"− +", "Adjust"}, {"L", "Next line"}, {functionKey(e.options().PlayKey), "Audition"}, undo}
	case e.flat:
		return [][2]string{{"Drag", "Move"}, {"Right-drag", "Pan"}, {"Wheel", "Zoom"}, {"Right-click", "Menu"}, {"Arrows", "Nudge"}, {"F", "Frame"}, undo, {"V", "3D view"}}
	}
	if e.menu != nil {
		return [][2]string{{"Up Down", "Choose"}, {"Enter", "Run"}, {"Esc", "Close"}}
	}
	if e.play != nil {
		return [][2]string{{"Right-drag", "Turn"}, {"Middle-drag", "Pan"}, {"Wheel", "Zoom"}, {"F", "Frame"}}
	}
	return [][2]string{{"Right-drag", "Turn"}, {"Middle-drag", "Pan"}, {"Wheel", "Zoom"}, {"Right+WASD", "Fly"}, {"Right-click", "Menu"}, {"F", "Frame"}, {"Del", "Delete"}, {"Ctrl+D", "Duplicate"}, undo}
}

// paintFoot draws the status on the left and as many of the view's keys as
// fit on the right.
func (e *studio) paintFoot(p painter) {
	w, h := p.size.X, p.size.Y
	y := h - footH
	p.fill(image.Rect(0, y, w, h), theme.Coal)
	x := pad
	if e.program != nil && e.program.problem != nil {
		p.icon("warning", x+7, y+footH/2, 14, theme.Danger)
		msg := strings.Join(strings.Fields(e.program.problem.Error()), " ")
		p.text(image.Rect(x+22, y, w-pad, h), msg, theme.Small, theme.Bright, false)
		return
	}
	if e.status != "" {
		icon, tint := "", uint32(0)
		switch {
		case e.conflict != nil:
			icon, tint = "warning", theme.Warn
		case e.status == e.failed:
			icon, tint = "warning", theme.Danger
		case e.game.host != nil || e.play != nil || e.design.live != nil || e.char.aud != nil:
			icon, tint = "play", theme.Orange
		}
		if icon != "" {
			p.icon(icon, x+7, y+footH/2, 14, tint)
			x += 22
		}
		limit := w - pad // a question or a failure may need the whole line
		if e.status != e.failed && e.conflict == nil {
			limit = w * 6 / 10
		}
		for i, part := range strings.Split(e.status, "    /    ") {
			if i == 0 && e.status == e.failed && part != "" {
				part = strings.ToUpper(part[:1]) + part[1:] // an error's text starts in lower case
			}
			c := uint32(theme.Bright)
			if i > 0 {
				c = theme.Quiet
				x += 14
			}
			if x >= limit {
				break
			}
			x = p.text(image.Rect(x, y, limit, h), strings.Join(strings.Fields(part), " "), theme.Small, c, false)
		}
	}
	type hint struct{ key, what string }
	var fit []hint
	edge := w - pad
	if e.updateVersion != "" {
		note := "Reopen for Studio " + e.updateVersion
		if e.restart != nil && e.idle > 0 {
			note = "Studio " + e.updateVersion + " updates when idle"
		}
		left := edge - p.width(note, theme.Small, false)
		if left >= x+24 {
			p.text(image.Rect(left, y, w, h), note, theme.Small, theme.Orange, false)
			edge = left - 16
		}
	}
	if e.canCaptureFrame() && edge-x > 108 {
		p.button(image.Rect(edge-98, y+2, edge, h-2), action{label: "GPU passes"}, button{field: "gpu/capture", do: e.captureFrame})
		edge -= 110
	}
	if e.canCaptureFrame() && edge-x > 105 {
		p.button(image.Rect(edge-98, y+2, edge, h-2), action{label: "Effects"}, button{field: "effects/open", do: e.openEffects})
		edge -= 110
	}
	if e.canCaptureFrame() && edge-x > 102 {
		p.button(image.Rect(edge-98, y+2, edge, h-2), action{label: "Camera"}, button{field: "camera/open", do: e.openCamera})
		edge -= 110
	}
	room := edge - x - 24
	if !e.options().ShortcutHints {
		return
	}
	hints := e.hints()
	if e.game.host != nil {
		hints = [][2]string{{"Save Go source", "Rebuild"}, {"Esc", "Stop"}}
		if len(e.game.workers.rows) > 0 {
			hints = append([][2]string{{"Ctrl+Enter", "Controls"}}, hints...)
		}
	} else if !e.access.browsing && e.access.focus == "" && e.conflict == nil && e.recording == nil && e.design.live == nil {
		if e.menu == nil {
			hints = append(hints, [2]string{"Ctrl+Enter", "Controls"})
		}
		if e.canBrowse() {
			hints = append(hints, [2]string{"Ctrl+Shift+Enter", "Objects"})
		}
	}
	for _, k := range hints {
		need := max(18, p.width(k[0], theme.Caption, false)+10) + 6 + p.width(k[1], theme.Small, false) + 16
		if need > room {
			break
		}
		room -= need
		fit = append(fit, hint{k[0], k[1]})
	}
	for _, k := range slices.Backward(fit) {
		tw := p.width(k.what, theme.Small, false)
		p.text(image.Rect(edge-tw, y, edge+4, h), k.what, theme.Small, theme.Quiet, false)
		edge = p.keycap(edge-tw-6, y+footH/2, k.key, theme.Soft, theme.Bevel) - 16
	}
}

// look is how the hierarchy shows a node.
func (n node) look(flat bool) (icon, label, note string, tint uint32) {
	icon, label = "cube", strings.TrimLeft(n.name, "~*! ")
	switch n.kind {
	case authored:
		label = n.name
		if !flat && (n.light != nil || n.sun != nil) {
			icon = "light"
		}
		switch {
		case flat && n.dynamic:
			icon, tint, note = "cube", bodyColor, "dynamic"
		case flat && n.oneWay:
			icon, tint, note = "tile", theme.Jade, "one-way"
		case flat && n.role == map2d.Solid && n.shape.Count >= 3:
			icon, note = "tile", "polygon"
		case n.piece != nil || flat && n.role == map2d.Solid:
			icon = "tile"
		case flat && n.role == map2d.Goal:
			icon, tint = "flag", theme.Good
		case flat && n.role == map2d.Player:
			icon, tint = "person", theme.Orange
		case flat && n.role == map2d.Unsupported:
			icon, tint, note = "warning", theme.Danger, "unsupported"
		}
		if n.piece != nil {
			switch n.piece.Role {
			case layout.Gate, layout.Key, layout.Objective:
				tint = n.tint
			}
		}
	case generated:
		icon = "hierarchy"
	case handEdited:
		icon, tint, note = "hierarchy", theme.Warn, "moved"
	case orphan:
		icon, tint, note = "warning", theme.Danger, "orphan"
	}
	return icon, label, note, tint
}

// paintScene draws the hierarchy, inspector and graph panel of a scene.
func (e *studio) paintScene(p painter) {
	dock, mid, side := e.docks(p.size)
	if !e.logicCanvas() {
		if e.flat {
			e.paintFlat(p)
		} else {
			e.paintGizmo(p)
			e.paintAxes(p)
		}
		e.paintBox(p)
	}

	if e.componentFields {
		e.paintComponents(p, dock, side)
		return
	}

	// Commands sit under the list. Plugins add theirs below Studio's own.
	type command struct {
		action
		button
	}
	var adds []command
	addAt := image.Pt(dock.Max.X-24, dock.Max.Y-90) // where the menu of new objects opens
	if e.play == nil && e.program == nil {
		adds = []command{{action{icon: "add", label: "Add object"}, button{field: "add/open", do: func() { e.addMenu(addAt) }}}}
		if e.flat {
			adds = []command{
				{action{icon: "tile", label: "Tile", key: "Ctrl+N"}, press(platform.KeyN, true)},
				{action{icon: "flag", label: "Goal", key: "Ctrl+G", tint: theme.Good}, press(platform.KeyG, true)},
				{action{icon: "person", label: "Player", key: "Ctrl+P", tint: theme.Orange}, press(platform.KeyP, true)},
			}
		}
	}
	// The models of the assets folder, a page at a time.
	var models []command
	if l := e.library; e.options().ShowModels && l != nil && e.play == nil && !e.flat && len(l.models) > 0 {
		end := min(len(l.models), l.page+modelRows)
		for _, m := range l.models[l.page:end] {
			models = append(models, command{action{icon: "cube", label: modelName(m)}, button{field: "model/" + m, do: func() { e.placeModel(m) }}})
		}
		if len(l.models) > modelRows {
			models = append(models, command{action{icon: "down", label: fmt.Sprintf("%d to %d of %d", l.page+1, end, len(l.models))}, button{field: "models/next", do: func() {
				if l.page = end; end == len(l.models) {
					l.page = 0
				}
			}}})
		}
	}
	// Reserve one hierarchy row, even when a full model page and
	// extension commands share the smallest window.
	var listTop int
	if e.library != nil && e.library.group != nil && !e.flat && e.play == nil && e.conflict == nil && e.game.host == nil {
		listTop = p.panel(dock, fmt.Sprintf("Hierarchy  %d", len(e.nodes)), "") + 10
		p.button(image.Rect(dock.Max.X-86, dock.Min.Y+5, dock.Max.X-8, dock.Min.Y+headH-5), action{label: "Assets"}, button{field: "assets/open", do: e.openAssetPanel})
	} else {
		listTop = p.panel(dock, "Hierarchy", fmt.Sprint(len(e.nodes))) + 10
	}
	bottom := dock.Max.Y
	const groupSpace = 36 + 12 // heading and bottom padding
	const compactRow = 24
	room := bottom - listTop - rowH - 8
	var tools []extension.Command
	if e.options().ShowExtensions && e.play == nil && e.commands != nil {
		tools = e.commands.List()
	}
	for _, count := range []int{len(adds), len(models), len(tools)} {
		if count != 0 {
			room -= groupSpace
		}
	}
	base := len(adds) + len(models)
	limit := max(2, room/compactRow-base)
	var extensions []command
	first, last := 0, len(tools)
	if last > limit {
		if e.commandPage < last {
			first = e.commandPage
		}
		last = min(last, first+limit-1)
	}
	for i := first; i < last; i++ {
		extensions = append(extensions, command{action{icon: "settings", label: tools[i].Label}, button{extend: &tools[i]}})
	}
	if len(tools) > limit {
		label := fmt.Sprintf("%d to %d of %d", first+1, last, len(tools))
		extensions = append(extensions, command{action{icon: "down", label: label}, button{field: "extensions/next", do: func() {
			e.commandPage = last % len(tools)
		}}})
	}

	pitch := min(rowH, room/max(1, base+len(extensions)))
	group := func(title string, commands []command) {
		if len(commands) == 0 {
			return
		}
		bottom -= groupSpace + pitch*len(commands)
		y := p.section(dock, bottom, title, "")
		for _, cmd := range commands {
			p.item(image.Rect(dock.Min.X+rowInset, y, dock.Max.X-rowInset, y+pitch-2), cmd.action, cmd.button)
			y += pitch
		}
	}
	group("Extensions", extensions)
	group("Models", models)
	group("Add", adds)

	nrows := max(1, (bottom-listTop-8)/rowH)
	start := max(0, e.selected) / nrows * nrows
	for i := start; i < min(len(e.nodes), start+nrows); i++ {
		n := e.nodes[i]
		y := listTop + rowH*(i-start)
		it := entryRow{selected: i == e.selected, marked: e.marked(n.id)}
		it.icon, it.label, it.note, it.tint = n.look(e.flat)
		it.noteTint = it.tint
		p.row(image.Rect(dock.Min.X+rowInset, y, dock.Max.X-rowInset, y+rowH-2), it, button{index: i})
	}
	p.scroll(dock.Max.X, listTop, bottom-8, start, nrows, len(e.nodes))
	if len(e.nodes) == 0 {
		what := "Choose Add object, or right-click the view where you want it."
		if e.flat {
			what = "Add a tile to start the map, then a player and a goal."
		}
		p.text(image.Rect(dock.Min.X+pad, listTop+4, dock.Max.X-pad, listTop+26), "Nothing here yet", theme.Body, theme.Soft, true)
		p.paragraph(dock.Min.X+pad, dock.Max.X-pad, listTop+28, what, theme.Quiet, min(3, (bottom-listTop-28)/17))
	}

	e.paintInspector(p, side)
	switch {
	case mid.Empty():
	case e.layout != nil:
		e.paintLayout(p, mid)
	case e.graph != nil:
		e.paintGraph(p, mid)
	}
}

// paintInspector draws the selected entity.
func (e *studio) paintInspector(p painter, dock image.Rectangle) {
	if e.compare.run != nil {
		e.paintComparison(p, dock)
		return
	}
	if e.logicOpen() {
		e.paintLogic(p, dock)
		return
	}
	note := ""
	if n := len(e.group); n > 1 {
		note = fmt.Sprintf("%d selected", n)
	}
	title := "Inspector"
	showFields := e.canShowFields()
	if showFields && note != "" {
		title = fmt.Sprintf("Inspector (%d)", len(e.group))
		note = ""
	}
	y := p.panel(dock, title, note)
	if showFields {
		p.button(image.Rect(dock.Max.X-86, dock.Min.Y+5, dock.Max.X-8, dock.Min.Y+headH-5), action{label: "Details"}, button{key: platform.KeyI, ctrl: true, field: "component/open"})
	}
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	if e.none() {
		p.text(image.Rect(x0, y+14, x1, y+36), "Nothing selected", theme.Body, theme.Soft, true)
		p.paragraph(x0, x1, y+40, "Select a row in the hierarchy or click something in the view.", theme.Quiet, 3)
		return
	}
	n := e.current()
	_, name, _, _ := n.look(e.flat)
	e.paintName(p, image.Rect(x0, y+14, x1, y+38), name)
	idEnd := x1
	if e.logicAvailable() {
		idEnd = x1 - 105
		p.button(image.Rect(x1-100, y+36, x1, y+62), action{label: "Gameplay"}, button{field: "gameplay/open", do: func() {
			e.logic = logicPanel{id: e.current().id, doc: e.scene.Document}
		}})
	}
	p.text(image.Rect(x0, y+40, idEnd, y+58), e.what(n), theme.Small, theme.Quiet, false)
	y += 68
	if next, shown := e.paintPrefab(p, dock, y); shown {
		return
	} else {
		y = next
	}
	if n.key != "" {
		// Generated instances say who places them, and how to give them back.
		icon, what, c := "hierarchy", "Placed by the graph", uint32(theme.Quiet)
		switch n.kind {
		case handEdited:
			icon, what, c = "hierarchy", "Moved by hand", theme.Warn
		case orphan:
			icon, what, c = "warning", "No longer generated", theme.Danger
		}
		p.icon(icon, x0+7, y+9, 14, c)
		p.text(image.Rect(x0+22, y, x1-40, y+18), what, theme.Small, theme.Soft, false)
		if n.kind != generated {
			p.keycap(x1, y+9, "Del", theme.Soft, theme.Bevel)
		}
		y += 28
	}
	frame := func(y int) {
		p.button(image.Rect(x0, y, x1, y+ctlH), action{icon: "selection", label: "Frame in view", key: "F"}, press(platform.KeyF, false))
	}
	if n.land != nil && !e.flat {
		if e.play == nil && e.layout == nil && e.conflict == nil && n.key == "" && y+3*ctlH < dock.Max.Y {
			mid := (x0 + x1) / 2
			p.button(image.Rect(x0, y, mid-2, y+ctlH), action{label: "Woodland"}, button{field: "land/woodland", do: func() { e.landLayout(true, 3, 2) }})
			p.button(image.Rect(mid+2, y, x1, y+ctlH), action{label: "Open land"}, button{field: "land/open", do: func() { e.landLayout(false, 1, 0) }})
			y += ctlH + 4
		}
		if m, ok := e.view.terrain(); ok {
			if err := m.Err(); err != nil {
				p.icon("warning", x0+7, y+9, 14, theme.Danger)
				p.paragraph(x0+22, x1, y, landProblem(err), theme.Danger, 4)
				y += 76
			}
		}
	}
	if (e.flat || n.land != nil) && n.key == "" {
		if e.flat && e.play == nil && e.layout == nil && e.conflict == nil {
			switch n.role {
			case map2d.Player:
				if e.movementFor == n.id {
					e.paintMovement(p, dock, y, n.id)
					return
				}
				y = e.paintRoute(p, dock, y)
				p.button(image.Rect(x0, y, x1, y+ctlH), action{label: "Movement profile"}, button{field: "movement/open", do: func() { e.movementFor = n.id }})
				y += ctlH + 4
			case map2d.Solid:
				y = e.paintPlatform(p, dock, y, n)
				y = e.paintBody(p, dock, y, n)
			}
		}
		e.paintFields(p, dock, y, dock.Max.Y-ctlH-2*pad)
		frame(dock.Max.Y - ctlH - pad)
		return
	}
	if showFields {
		e.paintParts(p, dock, y)
		return
	}
	y = p.section(dock, y, "Position", fmt.Sprintf("Local, %.2f m steps", e.stepSize()))
	for axis, c := range []uint32{theme.AxisX, theme.AxisY, theme.AxisZ} {
		pair := [2]button{press(directions[axis][0], false), press(directions[axis][1], false)}
		p.stepper(image.Rect(x0, y, x1, y+ctlH), "XYZ"[axis:axis+1], fmt.Sprintf("%.2f", n.local[axis]), c, &pair)
		y += ctlH + 10
	}
	frame(y + 8)
	y = e.paintTransformTools(p, dock, y+ctlH+22)
	e.paintImpostor(p, dock, y, n)
}

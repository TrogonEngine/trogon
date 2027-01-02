package studio

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/authoring/editor/layout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const keyPlay = platform.KeyF1 + 4

type button struct {
	name, role, value, shortcut string
	disabled, selected, editing bool
	raw                         bool // already localized or verbatim, including the tooltip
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
	v := e.wholeView(size)
	bottom := size.Y - footH - 1
	v.Max.Y = bottom - e.outputHeight(size) // the assets panel only takes room from the view
	leftDock = image.Rect(0, v.Min.Y, v.Min.X-1, bottom)
	_, rw := e.dockWidths(size)
	rightDock = image.Rect(size.X-rw, v.Min.Y, size.X, bottom)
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
		if e.drag == nil {
			e.tileHover(pt)
		}
		if st := e.char.stage; st != nil && st.drag != nil {
			st.dragTo(e, pt)
			return
		}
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
		e.hoverView(pt)
		e.rulerMove(pt)
		e.press.still(pt)
		e.liftRow(pt)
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
	e.act()
	e.assetCtrl = ctrl
	e.pendingPick, e.look, e.press.down = nil, nil, false
	if e.hitSheet(pt) || e.hitMenu(pt) || e.clickNumber(pt) {
		return
	}
	if d := e.typedTransform(); d != nil && d.typing() {
		e.finishTyped(d) // a click accepts, like Enter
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
	e.tree.typing, e.tree.press, e.out.typing = false, nil, false
	e.parts.search.typing = false
	if e.assetPanel != nil {
		e.assetPanel.typing = false
	}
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
			if pt.In(b.bounds) && b.disabled && e.sayWhy(b) {
				break
			}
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
	if !ctrl && e.beginDock(pt, size) {
		return
	}
	for _, b := range e.buttons {
		if !pt.In(b.bounds) {
			continue
		}
		if b.unavailable != nil {
			e.sayWhy(b)
			e.redraw()
			return
		}
		if b.begin != nil && !b.disabled {
			b.begin(pt)
			return
		}
		if e.pressRow(b, pt, ctrl) {
			return
		}
		e.activateControl(b, ctrl)
		return
	}
	if e.stageOn() {
		e.pressStage(pt)
		return
	}
	if e.char.on || e.overAssets(pt) || e.outputShown() && pt.In(e.outputRect(size)) {
		return
	}
	if e.design.on {
		return // Empty space in the designer cannot select scene objects.
	}
	if e.logicCanvas() && pt.In(e.viewRect(size)) {
		return
	}
	if !ctrl && e.componentFields && e.canOpenFields() && e.propBrush != (uuid.UUID{}) && e.propBrush == e.current().id && pt.In(e.viewRect(size)) {
		if err := e.stampProps(e.viewRect(size), pt); err != nil {
			e.fail(err)
		}
		e.redraw()
		return
	}
	if e.rulerClick(pt) {
		return
	}
	if e.pointColour(pixel) {
		return
	}
	if e.points() == nil && e.flat && e.beginTiles(pt, size, ctrl) {
		e.redraw()
		return
	}
	if e.points() == nil {
		e.pressView(pt, pixel, ctrl)
	}
	if e.points() == nil && (e.flat && !ctrl && e.grabVertex(pt, size) || !e.flat && e.grabHandle(pt, size)) {
		e.press.handle = true
		e.redraw()
		return
	}
	if e.flat {
		e.selectAt(e.pickFlat(e.viewRect(size), pt), pt, size, ctrl)
	} else if i := e.badgeAt(pt, size); i >= 0 {
		e.selectAt(i, pt, size, ctrl)
	} else if e.win != nil {
		e.queuePick(pixel, pt, size, ctrl)
	} else {
		e.selectAt(e.view.pick(e.nodes, e.viewRect(size), pt), pt, size, ctrl)
	}
}

func (e *studio) selectAt(i int, pt, size image.Point, ctrl bool) {
	if e.pointNode(i) {
		return
	}
	if i < 0 {
		e.beginBox(pt, size, ctrl)
	} else {
		e.tree.reveal = true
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
				e.logic = logicPanel{id: e.current().id, doc: e.scene.Document}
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
// pixels, in the CPU layer or as the GPU UI's next frame. It also lays out the
// buttons. The 3D viewport stays transparent.
func (e *studio) paintAt(size, out image.Point) {
	if g := e.componentGesture(); g != nil && (size != g.size || out != g.out || !e.fieldCurrent(g)) {
		e.cancelDrag()
	}
	if e.componentFields && !e.canOpenFields() {
		e.componentFields = false
	}
	if d := e.dockDrag(); d != nil && (size != d.size || d.out != out) {
		e.stopDock(false)
	}
	e.size, e.painted, e.changed = size, out, image.Rectangle{}
	e.lastOutput = out
	if e.gpu != nil {
		e.gpu.size, e.gpu.ops, e.gpu.top = out, e.gpu.ops[:0], 0
	} else if e.layer != nil && e.layer.Rect.Size() == out {
		// The viewport and any closed popups must become transparent again.
		// DrawOverlayRegion caches by image identity, so repainting in place
		// also needs to invalidate the entire cached texture.
		clear(e.layer.Pix)
		e.changed = e.layer.Rect
	} else {
		e.layer = image.NewRGBA(image.Rectangle{Max: out})
	}
	e.buttons = e.buttons[:0]
	e.tips.areas = e.tips.areas[:0]
	e.labels.begin()
	p := painter{e: e, dst: e.target(), size: size, out: out}
	defer e.paintAccess(p)
	defer e.paintNumbers(p)()
	if e.mapLayer.pass != nil && !e.mapVisible() {
		e.mapLayer.pass.Set(nil)
	}
	if e.closing != nil {
		e.paintClose(p)
		return
	}
	if e.sheet != nil && e.sheet.full {
		e.paintSheet(p)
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
	if e.panelOpen {
		e.paintSettings(p)
		return
	}
	view := e.wholeView(size)
	if !e.machineLayer.active && !e.figures.active && (e.design.on || e.char.on || (e.flat && e.mapLayer.pass == nil)) {
		p.fill(image.Rectangle{Max: size}, theme.Edge)
	} else {
		// The scene shows through the viewport, so nothing may be drawn there.
		p.fill(image.Rect(0, 0, size.X, view.Min.Y), theme.Edge)
		p.fill(image.Rect(0, view.Max.Y, size.X, size.Y), theme.Edge)
		p.fill(image.Rect(0, view.Min.Y, view.Min.X, view.Max.Y), theme.Edge)
		p.fill(image.Rect(view.Max.X, view.Min.Y, size.X, view.Max.Y), theme.Edge)
	}
	switch {
	case e.design.on && e.sheet != nil: // the picture would cover the sheet
	case e.design.on:
		e.paintDesign(p)
	case e.char.on:
		e.paintCharacter(p)
	default:
		e.paintScene(p)
		e.paintOver(p)
		e.paintDockGesture(p)
		if e.game.host != nil {
			e.paintGame(p, view)
			_, _, inspector := e.docks(p.size)
			if !e.fullPlay() {
				e.paintWorkers(p, inspector)
			}
		}
	}
	if e.play != nil || e.game.host != nil {
		outline(p.fill, view, theme.Orange, 2)
	}
	e.paintTop(p)
	e.paintFoot(p)
	e.paintOutput(p)
	e.paintSceneTabs(p)
	e.paintAssets(p)
	e.paintEmptyView(p)
	e.paintTour(p)
	e.paintPlayCards(p)
	e.paintNextStep(p)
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
		e.buttons = slices.DeleteFunc(e.buttons, func(b button) bool { return !overGame(b) })
	}
	if e.gpu != nil && (e.char.draft != nil || e.menu != nil || e.sheet != nil || e.tips.shown) {
		e.gpu.top = len(e.gpu.ops)
	}
	if e.char.draft != nil {
		e.paintDialogueDraft(p)
	}
	e.paintMenu(p)
	e.paintSheet(p)
	e.paintTip(p)
	e.paintRefusal(p)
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
		p.own().text(image.Rect(50, 0, w/2, topH), e.char.ed.Path(), theme.Body, theme.Bright, true)
		p.put(image.Rect(w/2, 0, w-pad, topH), "Animation graph", theme.Body, theme.Jade, true, alignRight)
		return
	}
	if e.char.reimport != nil {
		p.own().text(image.Rect(50, 0, w/2, topH), e.char.ed.Path(), theme.Body, theme.Bright, true)
		p.put(image.Rect(w/2, 0, w-pad, topH), "Review reimport", theme.Body, theme.Jade, true, alignRight)
		return
	}

	edge := e.paintWindowControls(p, topH)
	// Keep the action names even at the minimum width. The icons and
	// shortcut are optional, the command and its access name are not.
	compact := w < 1180
	play := action{icon: "play", label: "Play", key: functionKey(e.options().PlayKey), primary: true}
	saveAction := action{icon: "save", label: "Save"}
	if e.game.dir != "" && !e.design.on && !e.char.on {
		play.label = "Run Go"
	}
	if compact {
		play.icon, play.key, saveAction.icon = "", "", ""
	}
	playWidth, saveWidth := p.actionWidth(play), p.actionWidth(saveAction)
	if e.viewIndex() < 2 && e.program == nil {
		playWidth += playMoreW + 1
	}
	const gap = 8
	commands := playWidth + saveWidth + 2*gap + 2*36
	switch {
	case e.recording != nil:
		commands = 226
	case e.play != nil || e.game.host != nil || e.design.live != nil:
		stop, _ := e.stopButton(w, edge, mid)
		commands = stop.Dx() + 8 + e.playControlsWidth()
	}
	group := e.paintViewTabs(p, edge-commands-12, compact)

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
	x, x1 := pad+38, group.Min.X-8
	x1 = e.paintFileButtons(p, x1)
	if dirty {
		x1 -= 14
	}
	// A long path keeps the file name visible.
	title := image.Rect(x, 0, x1, topH)
	if e.options().ShowPaths && p.own().width(name, theme.Body, true) > title.Dx() {
		name = filepath.Base(name)
	}
	x = p.own().text(title, name, theme.Body, theme.Bright, true)
	if dirty {
		p.box(image.Rect(x+7, mid-3, x+13, mid+3), 3, theme.Warn, theme.Warn)
	}

	if e.recording != nil {
		p.button(image.Rect(edge-104, mid-15, edge, mid+15), action{label: "Keep", key: functionKey(e.options().PlayKey), primary: true}, press(keyPlay, false))
		p.button(image.Rect(edge-226, mid-15, edge-112, mid+15), action{label: "Discard", key: "Esc"}, press(platform.KeyEscape, false))
		return
	}
	if e.game.host != nil || e.play != nil || e.design.live != nil {
		r, stop := e.stopButton(w, edge, mid)
		p.button(r, stop, button{name: "Stop", key: keyPlay})
		mode := "Playing a copy"
		if e.program != nil && e.program.pending != nil {
			mode = "Reload on Stop"
		}
		if e.game.host != nil {
			mode = "Go preview"
		}
		if e.held {
			mode = "Paused"
		}
		from, to := group.Max.X+8, e.paintPlayButtons(p, r)-12
		if e.held && e.play != nil {
			mode = fmt.Sprintf("Frame %d", e.play.Tick)
		}
		if !dirty && x1-x >= p.width(mode, theme.Small, true)+28 {
			tint := uint32(theme.Orange)
			if e.held {
				tint = theme.Jade
			}
			p.box(image.Rect(x+14, mid-3, x+20, mid+3), 3, tint, tint)
			p.text(image.Rect(x+26, 0, x1, topH), mode, theme.Small, tint, true)
		} else if to > from {
			p.put(image.Rect(from, 0, to, topH), p.playMode(mode, to-from), theme.Small, theme.Orange, true, alignRight)
		}
		return
	}
	r := e.paintPlayMore(p, image.Rect(edge-playWidth, mid-17, edge, mid+17))
	p.button(r, play, press(keyPlay, false))
	if e.program != nil {
		e.paintCodeStatus(p, group.Max.X+8, r.Min.X-12, mid)
		return
	}
	save := image.Rect(r.Min.X-gap-saveWidth, r.Min.Y, r.Min.X-gap, r.Max.Y)
	saveAction.off = !dirty && !e.unsaved()
	p.button(save, saveAction, press(platform.KeyS, true))
	for i, a := range []struct {
		icon string
		key  platform.Key
	}{{"redo", platform.KeyY}, {"undo", platform.KeyZ}} {
		b := image.Rect(save.Min.X-gap-36*(i+1), r.Min.Y, save.Min.X-gap-2-36*i, r.Max.Y)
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
	if e.numbers.edit != nil {
		return numberHints
	}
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
	case e.points() != nil:
		return [][2]string{{"Click", "Choose"}, {"Esc", "Cancel"}}
	case e.assetTyping():
		return [][2]string{{"Enter", "Select the first"}, {"Esc", "Clear"}}
	case e.assetDrag() != nil:
		return [][2]string{{"Esc", "Cancel"}}
	case e.tree.typing:
		return [][2]string{{"Up Down", "Choose"}, {"Enter", "Done"}, {"Esc", "Clear"}}
	case e.logicCanvas() && e.logic.mapView:
		return [][2]string{{"↑ ↓", "Browse signals"}, {"Wheel", "Browse signals"}, undo}
	case e.logicCanvas():
		return [][2]string{{"↑ ↓", "Select step"}, {"Wheel", "Browse graph"}, undo}
	case e.recording != nil:
		return [][2]string{{"Left Right", "Move"}, {"Space", "Jump"}, {"Down", "Drop"}, {"Esc", "Discard"}}
	case e.playing.over != nil && e.playing.over.ui.Top() != "":
		return [][2]string{{"Arrows", "Next control"}, {"Enter", "Press"}, {"Esc", "Close the screen"}, {functionKey(e.options().PlayKey), "Stop"}}
	case e.design.live != nil:
		return [][2]string{{"Arrows", "Next control"}, {"Enter", "Press"}, {"Esc", "Back"}, {functionKey(e.options().PlayKey), "Stop"}}
	case e.design.on:
		return [][2]string{{"Double-click", "Edit text"}, {"Right-click", "Menu"}, {"Ctrl+click", "Select more"}, {"Arrows", "Move or reorder"}, {"Ctrl+L", "Language"}}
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
	case e.stageOn():
		return stageHints
	case e.char.on:
		return [][2]string{{"Tab", "Next slot"}, {"[ ]", "Swap part"}, {"M", "Next morph"}, {"− +", "Adjust"}, {"L", "Next line"}, {functionKey(e.options().PlayKey), "Audition"}, undo}
	case e.flat && e.current().tiles && e.play == nil:
		return [][2]string{{"Drag", "Paint"}, {"B E T G I", "Tools"}, {"Ctrl+Click", "Pick tile"}, {"F", "Frame"}, undo, {"V", "3D view"}}
	case e.flat:
		return [][2]string{{"Drag", "Move"}, {"Right-drag", "Pan"}, {"Wheel", "Zoom"}, {"Right-click", "Menu"}, {"F", "Frame"}}
	}
	if e.menu != nil {
		return [][2]string{{"Up Down", "Choose"}, {"Enter", "Run"}, {"Esc", "Close"}}
	}
	if e.walking() {
		return [][2]string{{"W A S D", "Walk"}, {"Space", "Jump"}, {"Right-drag", "Look"}, {"Tab", "Let go"}, {"Esc", "Stop"}}
	}
	if e.play != nil {
		return [][2]string{{"Space", "Pause / go on"}, {"Right-drag", "Turn"}, {"Middle-drag", "Pan"}, {"Wheel", "Zoom"}, {"F", "Frame"}}
	}
	// The list behind ? has the rest.
	return [][2]string{{"Right-drag", "Turn"}, {"Middle-drag", "Pan"}, {"Wheel", "Zoom"}, {"Right-click", "Menu"}, {"F", "Frame"}}
}

// paintFoot draws the status on the left and as many of the view's keys as
// fit on the right.
func (e *studio) paintFoot(p painter) {
	e.settleStatus()
	w, h := p.size.X, p.size.Y
	y := h - footH
	p.fill(image.Rect(0, y, w, h), theme.Coal)
	x := e.paintNotice(p, e.paintOutputButtons(p, y), y)
	x = e.paintBuildStatus(p, x, y)
	if e.program != nil && e.program.problem != nil {
		p.icon("warning", x+7, y+footH/2, 14, theme.Danger)
		msg := strings.Join(strings.Fields(e.program.problem.Error()), " ")
		p.text(image.Rect(x+22, y, w-pad, h), msg, theme.Small, theme.Bright, false)
		return
	}
	if e.status != "" && !e.noticed() {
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
	x = e.paintKeep(p, x, y)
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
	room := edge - x - 24
	if !e.options().ShortcutHints {
		return
	}
	hints := append(e.helpHints(), e.hints()...)
	if e.game.host != nil {
		hints = [][2]string{{"Ctrl+Enter", "Controls"}, {"Save Go source", "Rebuild"}, {"Esc", "Stop"}}
		if e.held {
			hints = append([][2]string{{"Space", "Go on"}, {".", "Step"}}, hints...)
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
		if k[0] = e.keyText(k[0]); k[0] == "" {
			continue
		}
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
		icon, label = n.treeIcon(), n.name
		switch {
		case flat && n.tiles:
			icon, note = "grid", "tiles"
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
			if !e.bare() {
				e.paintFlatBadges(p)
				e.paintMapTools(p)
			}
		} else {
			if !e.bare() {
				e.paintBadges(p)
				e.paintGizmo(p)
				e.paintAxes(p)
				e.paintRuler(p)
				e.paintCornerSnap(p)
			}
			e.paintViewMenu(p)
			e.paintViewTools(p)
			e.paintStats(p)
			e.paintCameraShot(p)
			e.paintAssetDrag(p)
			e.paintAddDrag(p)
		}
		e.paintBox(p)
		e.paintDragNote(p)
		e.paintQuarters(p)
	}
	if e.bareView() {
		e.paintSidePanel(p, mid)
		return
	}
	if e.fullPlay() {
		return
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
	if e.play == nil && e.program == nil && e.flat {
		adds = []command{
			{action{icon: "tile", label: "Tile", key: "Ctrl+N"}, press(platform.KeyN, true)},
			{action{icon: "flag", label: "Goal", key: "Ctrl+G", tint: theme.Good}, press(platform.KeyG, true)},
			{action{icon: "person", label: "Player", key: "Ctrl+P", tint: theme.Orange}, press(platform.KeyP, true)},
			{action{icon: "grid", label: "Tile map", key: "Ctrl+M"}, press(platform.KeyM, true)},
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
	scroll := e.showCurrent()
	rows, matches := e.hierarchyRows()
	var listTop int
	if e.canToggleAssets() {
		title := "Hierarchy  " + fmt.Sprint(len(e.nodes))
		if matches >= 0 {
			title = "Found  " + fmt.Sprint(matches)
		}
		listTop = p.panel(dock, title, "")
		q := p
		q.out = q.size
		start := dock.Min.X + pad + q.width(title, theme.Body, true) + helpSize + 8
		e.paintAssetToggle(p, image.Rect(start, dock.Min.Y+5, dock.Max.X-8, dock.Min.Y+headH-5))
	} else {
		count := fmt.Sprint(len(e.nodes))
		if matches >= 0 {
			count = fmt.Sprintf("%d of %d", matches, len(e.nodes))
		}
		listTop = p.panel(dock, "Hierarchy", count)
	}
	listTop = e.paintFind(p, dock, listTop)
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

	e.paintTree(p, dock, listTop, bottom, rows, scroll)

	e.paintInspector(p, side)
	e.paintSidePanel(p, mid)
}

// paintSidePanel draws the panel of a room layout or a graph.
func (e *studio) paintSidePanel(p painter, mid image.Rectangle) {
	switch {
	case mid.Empty():
	case e.layout != nil:
		e.paintLayout(p, mid)
	case e.graph != nil:
		e.paintGraph(p, mid)
	}
}

// inspectorIdentity keeps the scene's type when known. A node without a
// visual representation can still have a collider, script or other component.
func (e *studio) inspectorIdentity(n node) (icon, label string) {
	icon, _, _, _ = n.look(e.flat)
	label = e.what(n)
	if label == "Group" || label == "Empty" && n.parenting {
		return icon, "Object group"
	}
	if label == "Empty" {
		st := e.store()
		if obj, ok := st.Lookup(n.id); ok {
			var first *world.ComponentType
			for i := range st.Types().Len() {
				ct := st.Types().At(i)
				if !st.Has(obj, ct.ID()) || hiddenPart(ct.Name()) || !editablePart(ct) {
					continue
				}
				if first == nil || partRank(ct.Name()) < partRank(first.Name()) {
					first = ct
				}
			}
			if first != nil {
				return partIcon(first.Name()), partName(first.Name())
			}
		}
	}
	return icon, label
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
	if n := len(e.subjects()); n > 1 {
		note = fmt.Sprintf("%d selected", n)
	}
	title := "Inspector"
	showFields := e.canShowFields()
	if showFields && note != "" {
		title = fmt.Sprintf("Inspector (%d)", len(e.subjects()))
		note = ""
	}
	y := p.panel(dock, title, note)
	n := e.subject()
	tools := dock.Max.X - 8
	if !e.none() && (showFields || e.logicAvailable()) {
		tools -= 28
		at := image.Rect(dock.Max.X-36, dock.Min.Y+7, dock.Max.X-8, dock.Min.Y+headH-7)
		p.iconButton(at, "more-options", 16, button{name: "More for this object", field: "inspector/more", do: func() { e.moreMenu(image.Pt(at.Min.X, at.Max.Y+2)) }})
	}
	if showFields || e.flatParts() {
		e.paintInspectorTools(p, dock, tools)
	}
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	if n.id == (uuid.UUID{}) {
		p.text(image.Rect(x0, y+14, x1, y+36), "Nothing selected", theme.Body, theme.Soft, true)
		p.paragraph(x0, x1, y+40, "Select a row in the hierarchy or click something in the view.", theme.Quiet, 3)
		return
	}
	_, name, _, _ := n.look(e.flat)
	icon, kind := e.inspectorIdentity(n)
	badge := image.Rect(x0, y+15, x0+36, y+51)
	p.box(badge, 8, theme.Selected, theme.Selected)
	p.icon(icon, x0+18, y+33, 19, theme.Jade)
	labelX := x0 + 48
	e.paintName(p, image.Rect(labelX, y+13, x1, y+37), name)
	idEnd := x1
	if _, has := e.logicGraph(); has && e.logicAvailable() {
		idEnd = x1 - 105
		p.button(image.Rect(x1-100, y+36, x1, y+62), action{label: "Gameplay"}, button{field: "gameplay/open", do: e.openLogic})
	}
	p.text(image.Rect(labelX, y+37, idEnd, y+55), kind, theme.Small, theme.Soft, false)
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
			p.button(image.Rect(x0, y, x1, y+ctlH), action{label: "Terrain layers", off: e.canEditLandscape() != nil}, button{field: "land/layers", do: e.editLandscape})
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
	if e.flat && n.tiles && n.key == "" {
		e.paintTilePanel(p, dock, y)
		return
	}
	if e.goneInPlay() {
		p.paragraph(x0, x1, y, "The running game has removed this object. Stop Play to see it again", theme.Quiet, 3)
		return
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
		if e.flatParts() {
			e.paintParts(p, dock, y)
			return
		}
		e.paintFields(p, dock, y, dock.Max.Y-ctlH-2*pad)
		frame(dock.Max.Y - ctlH - pad)
		return
	}
	if showFields {
		e.paintParts(p, dock, y)
		return
	}
	y = p.section(dock, y, "Position", "metres")
	for axis, c := range []uint32{theme.AxisX, theme.AxisY, theme.AxisZ} {
		p.axisNumber(image.Rect(x0+(x1-x0+4)*axis/3, y, x0+(x1-x0+4)*(axis+1)/3-4, y+ctlH-2), "XYZ"[axis:axis+1], c, e.positionNumber(n, axis))
	}
	y += ctlH + 4
	frame(y + 8)
	e.paintImpostor(p, dock, y+ctlH+22, n)
}

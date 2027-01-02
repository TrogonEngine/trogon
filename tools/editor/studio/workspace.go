package studio

import (
	"fmt"
	"image"
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Editor manipulation settings never become inputs to a running copy.
func (e *studio) tools() Settings {
	if e.play != nil || e.design.live != nil {
		return DefaultSettings()
	}
	return e.options()
}

func (e *studio) gridSize() float32 {
	if cm := e.tools().SnapCM; cm > 0 {
		return float32(cm) / 100
	}
	return e.stepSize()
}

func (e *studio) windowTitle() string {
	title := "Trogon Studio"
	if e.options().TitleProject {
		if e.shared != nil && e.shared.Values.Name != "" {
			title += "   /   " + e.shared.Values.Name
		} else if root, err := filepath.Abs(e.root); err == nil {
			title += "   /   " + filepath.Base(root)
		}
	}
	return title + "   /   " + e.path
}

func (e *studio) displaySize(w, h int, scale float64) image.Point {
	// Use the same logical size for rendering, panel clipping and pointer
	// conversion. The minimum layout keeps Settings reachable at any scale.
	scale = max(1, scale) * float64(e.options().ScalePercent) / 100
	return logical(w, h, scale)
}

func (e *studio) dockWidths(size image.Point) (int, int) {
	if e.bareView() {
		return 0, 0
	}
	opts := e.options()
	if d := e.dockDrag(); d != nil && !d.swap {
		d.setWidth(&opts, d.width)
	}
	l, r := e.fitDocks(size, opts)
	if e.swapped() {
		return r, l
	}
	return l, r
}

func (e *studio) fitDocks(size image.Point, opts Settings) (int, int) {
	l, r := opts.HierarchyWidth, opts.InspectorWidth
	if l == 0 {
		l = leftWidth(size)
	}
	if r == 0 {
		r = rightWidth(size)
	}
	// Leave room for a graph or character panel at the minimum size.
	reserve := 360
	if e.graph != nil || e.layout != nil || e.char.on {
		reserve = graphWidth + 250
	}
	room := max(0, size.X-reserve-minHierarchy-minInspector)
	if extra := l + r - minHierarchy - minInspector; extra > room {
		l = minHierarchy + (l-minHierarchy)*room/extra
		r = minInspector + room - (l - minHierarchy)
	}
	return l, r
}

func (e *studio) startView() {
	if e.resume != nil || e.conflict != nil {
		return
	}
	switch e.options().StartView {
	case 1:
		e.flat = true
		e.refresh(e.current().id)
		e.frameMap(e.layerSize())
		e.recallCamera()
		e.status = "2D view    /    XY plane, Y up"
	case 2:
		if e.design.s != nil {
			e.openDesigner()
		}
	case 3:
		if e.char.ed != nil {
			e.char.on = true
			e.status = "Character    /    " + e.char.ed.Path()
			if e.char.stage != nil {
				e.enterStage()
			}
		}
	}
}

func (e *studio) focusPicked() {
	if !e.tools().FocusSelection || e.none() {
		return
	}
	if !e.flat && e.current().land != nil {
		e.view.frameLand()
		return
	}
	e.view.focus = e.current().pose.Position
}

func (e *studio) orbit(dir float32) {
	opts := e.tools()
	if opts.ReverseOrbit {
		dir = -dir
	}
	turn := func() { e.view.yaw += dir * .25 * float32(opts.OrbitPercent) / 100 }
	if at, ok := e.orbitPivot(e.size); ok {
		e.view.around(at, turn)
		return
	}
	turn()
}

func (e *studio) zoom(in bool) {
	factor := 1 + float32(e.tools().ZoomPercent)/100
	if in {
		e.view.distance = max(1, e.view.distance/factor)
	} else {
		e.view.distance = min(max(100, e.view.distance), e.view.distance*factor)
	}
}

func (e *studio) scrollView(pt image.Point, dy float32) {
	if e.stageOn() && e.accessScope() == "" && e.closing == nil && dy != 0 {
		e.scrollStage(pt, dy)
		return
	}
	if e.scrollTree(pt, dy) || e.scrollParts(pt, dy) || e.scrollAssets(pt, dy) {
		return
	}
	if e.panelOpen || e.design.on || e.char.on || e.drag != nil || e.menu != nil || dy == 0 || !pt.In(e.viewRect(e.size)) {
		return
	}
	if e.logicCanvas() {
		if n := e.notches(dy); n != 0 {
			e.selectLogicStep(-n)
		}
		return
	}
	if !e.tools().WheelZoom {
		return
	}
	n := e.notches(dy)
	if n == 0 {
		return
	}
	// The wheel counts down the page: away from the user is negative.
	for range max(n, -n) {
		e.zoomAt(pt, (n < 0) != e.tools().ReverseWheel)
	}
	e.redraw()
}

// Physical function keys map onto regular Studio actions. Clicks already
// carry the action, so rebinding Play cannot affect the toolbar.
func (e *studio) functionShortcut(code platform.Key) {
	e.closeMenu()
	if e.compare.run != nil {
		return
	}
	if e.char.draft != nil || e.char.reimport != nil || e.char.machine != nil {
		return
	}
	// The keys of the settings are those without modifiers.
	n := e.pressed(code, e.ctrl).function()
	s := e.options()
	if n > 0 && n == s.SettingsKey {
		e.toggleSettings()
		return
	}
	if e.panelOpen {
		return
	}
	if own := n > 0 && (n == s.PlayKey || n == s.SaveKey || n == s.UndoKey || n == s.RedoKey); !own && e.pressKey(code, e.ctrl) {
		return
	}
	switch n {
	case 0:
	case s.PlayKey:
		e.execute(keyPlay, false)
	case s.SaveKey:
		e.execute(platform.KeyS, true)
	case s.UndoKey:
		e.execute(platform.KeyZ, true)
	case s.RedoKey:
		e.execute(platform.KeyY, true)
	}
}

func (e *studio) savePending(reason string) bool {
	if !e.unsaved() {
		return true
	}
	if e.busy() {
		e.fail(fmt.Errorf("%s: finish the active edit or resolve the conflict first", reason))
		e.painted = image.Point{}
		return false
	}
	err := e.saveAll(true)
	if err != nil {
		e.fail(fmt.Errorf("%s: %w", reason, err))
	}
	e.refresh(e.current().id)
	e.redraw()
	return err == nil
}

func (e *studio) lostFocus() {
	if e.char.pose != nil {
		e.char.pose.scrubbing = false
	}
	e.releaseStage()
	e.ctrl, e.alt = false, false
	e.cancelDrag()
	e.closeMenu()
	e.leaveCameras(false)
	if e.options().SaveOnBlur && !e.closePending() && e.closing == nil && !e.panelOpen && e.play == nil && e.design.live == nil && e.conflict == nil {
		e.savePending("Save on focus loss")
	}
}

func (e *studio) cancelDrag() {
	e.pendingPick, e.look, e.press.down, e.landed, e.tree.press = nil, nil, false, 0, nil
	if e.dockDrag() != nil {
		e.stopDock(false)
		return
	}
	if e.drag != nil {
		if g := e.drag.field; g != nil {
			for id, was := range g.angles {
				e.angles[id] = was
			}
			e.restorePlay(g)
		}
		e.drag = nil
		e.refresh(e.current().id)
		e.redraw()
	}
}

// These colors are applied only by Studio's panel painter. Game files,
// preview materials and the project's live configuration remain untouched.
var palettes = []map[uint32]uint32{
	nil,
	{theme.Edge: 0x080e18, theme.Coal: 0x0d1523, theme.Rail: 0x121e30, theme.Steel: 0x1e2b40, theme.Raised: 0x2a3a50, theme.Seam: 0x28384c, theme.Bevel: 0x3f5066, theme.Quiet: 0xa1afc4},
	{theme.Edge: 0x151515, theme.Coal: 0x202020, theme.Rail: 0x292929, theme.Steel: 0x363636, theme.Raised: 0x414141, theme.Seam: 0x414141, theme.Bevel: 0x555555, theme.Quiet: 0xb9b9b9},
	{theme.Edge: 0x000000, theme.Coal: 0x040404, theme.Rail: 0x0c0c0c, theme.Steel: 0x1c1c1c, theme.Raised: 0x303030, theme.Seam: 0x454545, theme.Bevel: 0x797979, theme.Quiet: 0xdddddd, theme.Soft: 0xf2f2f2, theme.Bright: 0xffffff},
}
var accents = [][2]uint32{{}, {theme.Jade, theme.Selected}, {0x75c8ff, 0x1d394d}, {0xffc25e, 0x493822}, {0xc3a8ff, 0x3b3054}, {0xff99b8, 0x4b2a3c}}

func (e *studio) studioColor(c uint32) uint32 {
	return e.colourOf(e.prefs, c)
}

func (e *studio) colourOf(s *Settings, c uint32) uint32 {
	if s != nil {
		if s.Accent != 0 {
			switch c {
			case theme.Jade:
				return accents[s.Accent][0]
			case theme.Selected:
				return accents[s.Accent][1]
			}
		}
		if color, ok := palettes[s.Theme][c]; ok {
			return color
		}
	}
	if color, ok := e.colors[c]; ok {
		return color
	}
	return c
}

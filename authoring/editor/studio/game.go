package studio

import (
	"context"
	"errors"
	"image"

	"github.com/trogonengine/trogon/authoring/editor/internal/gamepreview"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type gameView struct {
	export                       func(context.Context, []byte) (string, error)
	exporting                    bool
	snapshot                     func(*core.World, project.Settings) ([]byte, error)
	captured                     map[platform.Key]bool
	workers                      workerPanel
	heldCtrl, heldShift, clicked bool
	limit                        uint64
	dir, watch                   string
	trainPGO, pgo, functions     string
	host, stopping               *gamepreview.Host
	frame                        *image.RGBA
	version                      int
	stale                        bool // the game began with edits that are not saved
}

func (g *gameView) close() error {
	if g.host != nil {
		return g.host.Close()
	}
	if g.stopping != nil {
		return g.stopping.Close()
	}
	return nil
}

func (e *studio) startGame() {
	e.painted = image.Point{}
	from := e.from
	if !e.mayRun(func() {
		e.from = from
		e.startGame()
		e.from = nil
	}) {
		return
	}
	if e.game.stopping != nil {
		e.fail(errors.New("previous preview is still stopping"))
		return
	}
	cfg := gamepreview.Config{BuildLog: e.out.log.opener("Build"), GameLog: e.out.log.opener("Game"), Dir: e.game.dir, WatchDir: e.game.watch, Project: e.root, Scene: e.path, MaxMemoryBytes: e.game.limit}
	cfg.TrainPGO, cfg.PGO, cfg.LiveFunctions = e.game.trainPGO, e.game.pgo, e.game.functions
	if e.game.snapshot != nil {
		if e.shared == nil || e.scene == nil {
			e.fail(errors.New("Play needs a project and an active scene"))
			return
		}
		w, done, err := e.gameWorld()
		if err != nil {
			e.fail(err)
			return
		}
		defer done()
		snapshot, err := e.game.snapshot(w, e.shared.Values)
		if err != nil {
			e.fail(err)
			return
		}
		cfg.Snapshot = snapshot
	}
	h, err := gamepreview.Start(context.Background(), cfg, e.panel(e.win.FramebufferSize()).Size())
	if err != nil {
		e.fail(err)
		return
	}
	e.leaveControls()
	e.ctrl = false
	e.game.host = h
	e.game.stale = cfg.Snapshot == nil && e.unsaved()
	e.plugPads()
	h.Slow(playSpeeds[e.playing.slow].part)
	e.held = false
	e.status = "Building Go preview…"
}

func (e *studio) stopGame() {
	e.game.host.Stop()
	e.game.stopping = e.game.host
	e.game.host = nil
	e.game.frame = nil
	e.held = false
	e.game.workers = workerPanel{}
	e.game.captured = nil
	e.game.heldCtrl, e.game.heldShift, e.game.clicked = false, false, false
	e.leaveControls()
	e.status = "Go preview stopped"
	e.painted = image.Point{}
}

func (e *studio) pollGame() {
	g := &e.game
	if g.stopping != nil && g.stopping.Done() {
		if err := g.stopping.Close(); err != nil {
			e.fail(err)
			e.painted = image.Point{}
		}
		g.stopping = nil
	}
	if g.host == nil {
		e.playAgain()
		return
	}
	e.showGame(g.host.Poll(e.panel(e.win.FramebufferSize()).Size(), g.frame))
}

func (e *studio) showGame(status gamepreview.Status, img *image.RGBA) {
	g := &e.game
	if status.Ended {
		e.stopGame()
		e.status = "Stopped    /    The game has ended"
		return
	}
	g.workers.sync(status)
	e.noteGame(status)
	if img != nil {
		g.frame = img
		g.version++
		e.painted = image.Point{}
	}
	msg := e.gameStatus(status)
	if g.stale && status.Problem == "" {
		msg += " · without the unsaved edits"
	}
	if msg != e.status {
		e.status = msg
		if status.Problem != "" {
			e.failed = msg
		}
		e.painted = image.Point{}
	}
}

// A new frame invalidates the viewport every tick. Keyboard activation
// therefore uses the visible panel's bound command and its identity checks.
func (e *studio) workerKey(key platform.Key) bool {
	g := &e.game
	switch key {
	case platform.KeyLeftControl, platform.KeyRightControl, platform.KeyLeftShift, platform.KeyRightShift:
		return false
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if g.heldCtrl && e.access.focus == "" && len(g.workers.rows) > 0 {
			e.access.focus = "row/worker/select/" + g.workers.rows[g.workers.selected].ID
			e.painted = image.Point{}
			return true
		}
		if e.access.focus != "" && !g.heldCtrl {
			e.controlOrder()
			if at := e.focusedControl(); at >= 0 {
				b := e.buttons[e.access.order[at]]
				if b.key == keyPlay {
					e.stopGame()
				} else if overGame(b) && b.do != nil {
					b.do()
					e.painted = image.Point{}
				}
			}
			return true
		}
	}
	return e.controlKey(key, g.heldCtrl, g.heldShift)
}

func (e *studio) gameInput(ev core.InputEvent, x, y float32) {
	if e.game.host == nil {
		return
	}
	if ev.Kind == core.InputFocus {
		e.access.inactive = ev.X == 0
	}
	g := &e.game
	if ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 {
		g.heldCtrl, g.heldShift, g.clicked = false, false, false
		g.captured = nil
		e.leaveControls()
	}
	if e.studioInput(ev, x, y) {
		return
	}
	panel := e.panel(e.win.FramebufferSize())
	if ev.Kind == core.InputPointer {
		if pt, _, ok := e.logicalAt(x, y); ok {
			e.mouse = pt
		}
	}
	if ev.Kind == core.InputRelease {
		if ev.Device == core.DeviceKeyboard {
			if g.captured[ev.Code] {
				delete(g.captured, ev.Code)
				return
			}
			switch ev.Code {
			case platform.KeyLeftControl, platform.KeyRightControl:
				g.heldCtrl = false
			case platform.KeyLeftShift, platform.KeyRightShift:
				g.heldShift = false
			}
		}
		if ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft && g.clicked {
			g.clicked = false
			return
		}
	}
	if ev.Kind == core.InputPress {
		switch ev.Device {
		case core.DeviceKeyboard:
			switch ev.Code {
			case platform.KeyLeftControl, platform.KeyRightControl:
				g.heldCtrl = true
			case platform.KeyLeftShift, platform.KeyRightShift:
				g.heldShift = true
			}
			if (len(g.workers.rows) > 0 || e.access.focus != "" || g.heldCtrl && ev.Code == platform.KeyEnter) && e.workerKey(ev.Code) {
				if g.host != nil {
					if g.captured == nil {
						g.captured = make(map[platform.Key]bool)
					}
					g.captured[ev.Code] = true
				}
				return
			}
			if ev.Code == platform.KeyEscape || int(ev.Code) == int(platform.KeyF1)+e.options().PlayKey-1 {
				e.stopGame()
				return
			}
		case core.DeviceMouse:
			e.leaveControls()
			if !image.Pt(int(x), int(y)).In(panel) {
				if pt, _, ok := e.logicalAt(x, y); ok && ev.Code == platform.MouseLeft {
					for _, b := range e.buttons {
						if pt.In(b.bounds) && b.key != keyPlay && overGame(b) {
							g.clicked = true
							if !b.disabled && b.do != nil {
								b.do()
								e.painted = image.Point{}
							}
							return
						}
						if b.key == keyPlay && pt.In(b.bounds) {
							e.stopGame()
							return
						}
					}
				}
				return
			}
		}
	}
	if ev.Kind == core.InputPointer {
		ev.X -= float32(panel.Min.X)
		ev.Y -= float32(panel.Min.Y)
	}
	e.game.host.Input(ev)
}

func (e *studio) paintGame(p painter, view image.Rectangle) {
	r := p.px(view)
	p.fill(view, theme.Coal)
	if img := e.game.frame; img != nil && img.Rect.Size() == r.Size() {
		p.dst.image(r, img, e.game.version)
		return
	}
	msg := "Waiting for first frame…"
	if e.failed == e.status {
		msg = "Preview stopped · save Go source to retry"
	}
	p.put(view, msg, theme.Small, theme.Bright, true, alignMid)
}

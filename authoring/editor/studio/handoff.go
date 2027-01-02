package studio

import (
	"fmt"
	"image"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// Resume contains transient UI state only. The normal project session records
// tabs and selections, and the journals own every unsaved edit.
type Resume struct {
	Opened                              bool `json:"-"` // set after successfully opening the project
	Scenes, Screen, CharacterPath       string
	Focus                               vec
	Distance, Yaw, Pitch                float32
	Ortho                               bool
	Group                               []uuid.UUID
	Flat, Designer, Character           bool
	Slot, Morph, Line, Locale, FieldTop int
	Widget                              screen.Path
}

// PrepareRestart is called once after recording a recoverable session. Return
// an error to keep this window open. Start editing in the new build only after
// Run returns and the old window and its project resources have closed.
type PrepareRestart func(version string, state Resume) error

func (e *studio) snapshot() (Resume, error) {
	e.waitSave()
	e.leaveCameras(true)
	for _, sc := range e.open {
		if err := sc.Document.RetryJournal(); err != nil {
			return Resume{}, err
		}
	}
	r := Resume{Scenes: e.path, Screen: e.screenPath, CharacterPath: e.charPath, Focus: e.view.focus, Distance: e.view.distance, Yaw: e.view.yaw, Pitch: e.view.pitch, Ortho: e.view.ortho,
		Group: e.group, Flat: e.flat, Designer: e.design.on, Character: e.char.on,
		Slot: e.char.slot, Morph: e.char.morph, Line: e.char.line, Locale: e.design.locale, FieldTop: e.fieldTop}
	if s := e.design.s; s != nil {
		if err := s.FlushJournal(); err != nil {
			return Resume{}, err
		}
		if node := s.Selected(); node != nil && s.File() != nil {
			r.Widget, _ = s.File().PathOf(node)
		}
	}
	if e.char.ed != nil {
		if err := e.char.ed.FlushJournal(); err != nil {
			return Resume{}, err
		}
	}
	// A clean session also needs a fresh active tab and selection.
	if err := e.writeSession(); err != nil {
		return Resume{}, err
	}
	return r, nil
}

func (e *studio) restore(r *Resume) {
	if r == nil || e.conflict != nil {
		return
	}
	e.flat, e.fieldTop = r.Flat, max(0, r.FieldTop)
	e.group = r.Group
	e.refresh(e.current().id)
	if r.Distance > 0 {
		e.view.focus, e.view.distance, e.view.yaw = r.Focus, r.Distance, r.Yaw
		e.view.ortho = r.Ortho
		if r.Pitch != 0 {
			e.view.pitch = r.Pitch
		}
	}
	if d := &e.design; d.s != nil {
		d.locale = max(0, min(r.Locale, len(d.locales)-1))
		if f := d.s.File(); f != nil && r.Widget != nil {
			d.s.Select(f.At(r.Widget))
		}
		if r.Designer {
			e.openDesigner()
		}
	}
	if c := &e.char; c.ed != nil {
		c.on = r.Character && !e.design.on
		c.slot, c.morph, c.line = r.Slot, r.Morph, r.Line
		if c.on && c.stage != nil {
			e.enterStage()
		}
	}
}

// Do not switch while a running copy, gesture or merge owns input. A look
// draft is a separate file outside the screen's normal recovery journal.
func (e *studio) busy() bool {
	if e.numbers.edit != nil || e.sheet != nil || e.previewDoc != nil || e.surfaceEditor != nil || e.closing != nil || e.quitApproved || e.closePending() || e.assetsBusy() || e.compare.run != nil || e.game.host != nil || e.char.draft != nil || e.char.reimport != nil || e.char.machine != nil || e.panelOpen || e.play != nil || e.char.aud != nil || e.design.live != nil || e.drag != nil ||
		e.pendingPick != nil || e.design.button || e.design.held != 0 || e.ctrl || e.conflict != nil || len(e.decisions) > 0 || e.err != nil {
		return true
	}
	return e.lookChanged()
}

func (e *studio) tryRestart(now time.Time, input bool) bool {
	if e.restart == nil || e.updateVersion == "" || e.idle <= 0 {
		return false
	}
	if input || e.busy() || e.quietSince.IsZero() {
		e.quietSince = now
		return false
	}
	if now.Sub(e.quietSince) < e.idle {
		return false
	}
	var state Resume
	err := e.saveAll(true)
	if err == nil {
		state, err = e.snapshot()
	}
	if err == nil {
		err = e.restart(e.updateVersion, state)
		// A bad build must never trigger a launch loop.
		e.restart = nil
	} else {
		// Give the user a fresh idle interval to resolve a save error.
		e.quietSince = now
	}
	if err != nil {
		e.fail(fmt.Errorf("Studio update deferred: %w", err))
		e.painted = image.Point{}
		return false
	}
	return true
}

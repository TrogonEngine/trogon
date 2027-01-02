package studio

import (
	"context"
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
)

// autosaves writes the scenes of an autosave off the UI thread. The
// frame that starts one takes what it writes (document.PrepareSave), a
// goroutine of the writers' group writes and fsyncs it, and a later frame
// accepts it. Editing goes on meanwhile; a scene edited during the write
// stays unsaved and is saved in the next round. Only one save runs at a
// time: an explicit save, a close, a discard and a restart first wait
// for the autosave in flight.
//
// A save that needs a merge with a change on disk, a Git conflict or a
// pending prefab or room move still runs on the UI thread, as before.
// So do the character and the screen, saved after the scenes.
type autosaves struct {
	saving    *autosave
	saveGroup *core.TaskGroup // nil: autosave on the UI thread
	wakeSave  func()          // asks the UI thread to call pollSave
	// writeSave writes a plan; tests replace it to hold a write back.
	writeSave func(*document.SavePlan) error
}

type autosave struct {
	plan *document.SavePlan
	done chan struct{} // closed when the write has ended
}

func (e *studio) startAutosave() {
	plan, err := document.PrepareSave(e.docs())
	if err != nil {
		e.autosaved(err)
		return
	}
	s := &autosave{plan: plan, done: make(chan struct{})}
	write := e.writeSave
	if write == nil {
		write = (*document.SavePlan).Write
	}
	wake := e.wakeSave
	if err := e.saveGroup.Go("studio autosave", func(context.Context) error {
		defer close(s.done)
		_ = write(plan) // Finish reports it
		if wake != nil {
			wake()
		}
		return nil
	}); err != nil {
		e.autosaved(errors.Join(err, plan.Finish()))
		return
	}
	e.saving = s
}

// pollSave accepts the autosave in flight once its write has ended.
func (e *studio) pollSave() {
	if s := e.saving; s != nil {
		select {
		case <-s.done:
			e.acceptAutosave()
		default:
		}
	}
}

// waitSave waits for the autosave in flight and accepts it.
func (e *studio) waitSave() {
	if s := e.saving; s != nil {
		<-s.done
		e.acceptAutosave()
	}
}

func (e *studio) acceptAutosave() {
	s := e.saving
	e.saving = nil
	err := s.plan.Finish()
	switch {
	case errors.Is(err, document.ErrForeground):
		err = e.saveAll(true)
	case err == nil:
		err = e.saveViews(true, false)
	}
	e.autosaved(err)
}

func (e *studio) autosaved(err error) {
	if err != nil {
		e.saveFailed(fmt.Errorf("Autosave paused: %w", err))
	} else if !e.unsaved() {
		e.status = "All changes saved"
	}
	e.refresh(e.current().id)
	e.redraw()
}

// endSave lets the write in flight end when Studio shuts down, without
// touching the views.
func (e *studio) endSave() error {
	s := e.saving
	if s == nil {
		return nil
	}
	e.saving = nil
	<-s.done
	return s.plan.Finish()
}

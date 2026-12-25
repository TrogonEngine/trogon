package studio

import (
	"context"
	"image"
	"sync/atomic"
)

// AccessibilityActions hands an activation request to Studio's UI thread.
// Use one instance per running Studio. The zero value is ready for use.
type AccessibilityActions struct {
	pending atomic.Pointer[activation]
}

type activation struct {
	ctx      context.Context
	revision uint64
	id       string
	accepted chan bool
}

// Activate asks Studio to invoke the enabled control with id in the supplied
// snapshot revision. Call from a worker with a deadline, never from Studio's
// UI callback. True means the UI accepted the action, not that an operation
// such as saving a file completed successfully.
func (a *AccessibilityActions) Activate(ctx context.Context, revision uint64, id string) bool {
	if ctx.Err() != nil || id == "" || revision == 0 {
		return false
	}
	r := &activation{ctx: ctx, revision: revision, id: id, accepted: make(chan bool, 1)}
	if !a.pending.CompareAndSwap(nil, r) {
		return false
	}
	select {
	case ok := <-r.accepted:
		return ok
	case <-ctx.Done():
		// A request still waiting for the next frame must never run later.
		if a.pending.CompareAndSwap(r, nil) {
			return false
		}
		// The UI won the handoff and replies before invoking the control.
		return <-r.accepted
	}
}

func (e *studio) pollAccessibility() {
	a := e.access.actions
	r := a.pending.Load()
	if r == nil {
		return
	}
	b, ok := e.actionableControl(r.revision, r.id)
	if !a.pending.CompareAndSwap(r, nil) {
		return
	}
	ok = ok && r.ctx.Err() == nil
	r.accepted <- ok
	if ok {
		e.invokeControl(b, r.id)
	}
}

// Resolve the ID again on the UI thread. No callback or button index is
// sent across the adapter boundary. The current modal owns its controls.
func (e *studio) actionableControl(revision uint64, id string) (button, bool) {
	if v := e.char.pose; v != nil && v.scrubbing {
		return button{}, false
	}
	if e.access.inactive || revision != e.access.revision || e.painted.X == 0 || e.drag != nil || e.numbers.edit != nil || e.design.button || e.conflict != nil {
		return button{}, false
	}
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if e.painted != image.Pt(w, h) {
			return button{}, false
		}
	}
	e.controlOrder()
	var target button
	found := false
	for _, i := range e.access.order {
		b := e.buttons[i]
		if e.controlID(b) != id {
			continue
		}
		if found || b.disabled || b.unavailable != nil || (e.char.draft != nil || e.panelOpen) && b.do == nil {
			return button{}, false
		}
		target, found = b, true
	}
	return target, found
}

func (e *studio) invokeControl(b button, id string) {
	e.leaveControls()
	e.painted = image.Point{}
	if e.char.draft != nil {
		// The dialogue owns its field and command callbacks.
		b.do()
		return
	}
	if e.panelOpen && e.draft != nil {
		e.draft.input = nil
	}
	before := e.accessScope()
	e.activateControl(b, false)
	after := e.accessScope()
	if after != "" && before != after {
		a := &e.access
		if len(a.returns) == 0 || a.returns[len(a.returns)-1].parent != after {
			a.returns = append(a.returns, modalReturn{parent: before, child: after, id: id})
		}
		return
	}
	if !e.searching && e.char.draft == nil && e.recording == nil && (e.draft == nil || e.draft.input == nil) {
		e.access.focus = id
	}
}

package studio

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// Call from an adapter goroutine and drain on the same thread as the UI.
func requestAction(t *testing.T, e *studio, s AccessibilitySnapshot, id string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	reply := make(chan bool, 1)
	go func() { reply <- e.access.actions.Activate(ctx, s.Revision, id) }()
	for e.access.actions.pending.Load() == nil {
		select {
		case <-ctx.Done():
			t.Fatal("request was not queued")
		default:
			runtime.Gosched()
		}
	}
	e.pollAccessibility()
	return <-reply
}

func TestAccessibilityActions(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	e.access.actions = new(AccessibilityActions)
	e.execute(keyFlat, false) // the 2D view lists what it can add
	s := accessSnapshot(t, e)
	var add, save string
	for i, c := range s.Controls {
		if b := e.buttons[e.access.order[i]]; b.ctrl && b.key == platform.KeyN {
			add = c.ID
		}
		if c.Name == "Save" {
			save = c.ID
		}
	}
	if add == "" || save == "" {
		t.Fatal("missing controls")
	}
	before := len(e.nodes)
	if requestAction(t, e, s, save) || requestAction(t, e, s, "unknown") {
		t.Fatal("accepted disabled or missing control")
	}
	e.access.inactive = true
	if requestAction(t, e, s, add) {
		t.Fatal("accepted while inactive")
	}
	e.access.inactive = false
	if !requestAction(t, e, s, add) || len(e.nodes) != before+1 || e.access.focus != add {
		t.Fatal("failed to add exactly one marker")
	}
	if requestAction(t, e, s, add) {
		t.Fatal("accepted stale callback before repaint")
	}
	next := accessSnapshot(t, e)
	if s.Revision == next.Revision || requestAction(t, e, s, add) {
		t.Fatal("accepted a stale revision")
	}
	if !requestAction(t, e, next, add) || len(e.nodes) != before+2 {
		t.Fatal("could not activate stable ID on new frame")
	}
}

func TestAccessibilityActionsModal(t *testing.T) {
	e, _ := projectPanel(t)
	e.access.actions = new(AccessibilityActions)
	s := accessSnapshot(t, e)
	if !requestAction(t, e, s, "project") || e.draft == nil {
		t.Fatal("failed to open project settings")
	}
	s = accessSnapshot(t, e)
	if requestAction(t, e, s, "view/2D") || e.flat {
		t.Fatal("ran action behind modal")
	}
	if !requestAction(t, e, s, "project/name") || e.draft.input == nil {
		t.Fatal("failed to focus project field")
	}
	e.execute(platform.KeyEscape, false)
	e.execute(platform.KeyEscape, false)
	e.char.draft = &dialogueDraft{index: -1}
	s = accessSnapshot(t, e)
	if requestAction(t, e, s, "view/2D") || !requestAction(t, e, s, "dialogue/cancel") || e.char.draft != nil {
		t.Fatal("dialogue modal dispatch")
	}
}

func TestAccessibilityActionsCancel(t *testing.T) {
	a := new(AccessibilityActions)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	reply := make(chan bool, 1)
	go func() { reply <- a.Activate(ctx, 1, "pending") }()
	for a.pending.Load() == nil {
		if ctx.Err() != nil {
			t.Fatal("missing pending request")
		}
		runtime.Gosched()
	}
	if a.Activate(ctx, 1, "second") {
		t.Fatal("accepted concurrent request")
	}
	cancel()
	if <-reply || a.pending.Load() != nil {
		t.Fatal("canceled action left pending")
	}
	if a.Activate(ctx, 1, "late") {
		t.Fatal("accepted expired request")
	}
}

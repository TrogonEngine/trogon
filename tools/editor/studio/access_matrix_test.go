package studio

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestAssistReturnFocus(t *testing.T) {
	e, _ := projectPanel(t)
	e.access.actions = new(AccessibilityActions)
	s := accessSnapshot(t, e)
	if !requestAction(t, e, s, "project") {
		t.Fatal("could not activate Project")
	}
	modal := accessSnapshot(t, e)
	for _, c := range modal.Controls {
		if c.ID == "view/2D" || c.ID == "project" {
			t.Fatalf("background exposed %s", c.ID)
		}
	}
	e.execute(platform.KeyEscape, false)
	next := accessSnapshot(t, e)
	if e.panelOpen {
		t.Fatal("project settings still open")
	}
	for _, c := range next.Controls {
		if c.ID == "project" && c.Focused {
			return
		}
	}
	t.Fatalf("closing project settings lost the invoking control, focus = %q", e.access.focus)
}

func TestAssistBlockedSave(t *testing.T) {
	e, _ := projectPanel(t)
	e.access.actions = new(AccessibilityActions)
	file := filepath.Join(e.root, "scenes/marker.scene")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := accessSnapshot(t, e)
	e.execute(platform.KeyN, true)
	current := accessSnapshot(t, e)
	var save string
	var target button
	for i, c := range current.Controls {
		if c.Name == "Save" && !c.Disabled {
			save = c.ID
			target = e.buttons[e.access.order[i]]
		}
	}
	if save == "" {
		t.Fatal("no enabled Save")
	}
	unchanged := func() {
		t.Helper()
		now, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(now, before) || !e.unsaved() {
			t.Fatal("rejected action saved edits", err)
		}
	}
	if requestAction(t, e, s, save) {
		t.Fatal("stale")
	}
	unchanged()
	e.access.inactive = true
	if requestAction(t, e, current, save) {
		t.Fatal("inactive")
	}
	e.access.inactive = false
	unchanged()
	e.drag = new(drag)
	if requestAction(t, e, current, save) {
		t.Fatal("drag")
	}
	e.drag = nil
	unchanged()
	e.buttons = append(e.buttons, target)
	if requestAction(t, e, current, save) {
		t.Fatal("ambiguous")
	}
	e.buttons = e.buttons[:len(e.buttons)-1]
	unchanged()
	ctx, cancel := context.WithTimeout(t.Context(), 750*time.Millisecond)
	defer cancel()
	result := make(chan bool, 1)
	go func() { result <- e.access.actions.Activate(ctx, current.Revision, save) }()
	for e.access.actions.pending.Load() == nil {
		if ctx.Err() != nil {
			t.Fatal("activation never queued")
		}
		runtime.Gosched()
	}
	<-ctx.Done()
	if <-result {
		t.Fatal("timed out save accepted")
	}
	e.pollAccessibility()
	unchanged()
	if !requestAction(t, e, current, save) || e.unsaved() {
		t.Fatal("live action failed")
	}
	now, err := os.ReadFile(file)
	if err != nil || bytes.Equal(now, before) {
		t.Fatal("save did not change fixture", err)
	}
}

func TestAssistSwitchProject(t *testing.T) {
	first, _ := projectPanel(t)
	next, _ := projectPanel(t)
	first.access.actions = new(AccessibilityActions)
	next.access.actions = new(AccessibilityActions)
	snapshot := accessSnapshot(t, first)
	current := accessSnapshot(t, next)
	if requestAction(t, next, snapshot, "project") || next.panelOpen {
		t.Fatal("previous project's revision opened this project's settings")
	}
	if !requestAction(t, next, current, "project") {
		t.Fatal("live request failed")
	}
}

func TestAssistTextPrivacy(t *testing.T) {
	const secret = "SYNTHETIC-FIELD-84721"
	for _, active := range []bool{false, true} {
		e, _ := projectPanel(t)
		if active {
			e.access.actions = new(AccessibilityActions)
		}
		e.execute(platform.KeyPeriod, true)
		accessSnapshot(t, e)
		e.draft.values.Name = secret
		verify := func(role string) {
			t.Helper()
			s := accessSnapshot(t, e)
			if strings.Contains(fmt.Sprint(s), secret) {
				t.Errorf("%s field leaked, actions %v", role, active)
			}
			for _, c := range s.Controls {
				if c.Role == role && c.Value == "" && c.Name != "" {
					return
				}
			}
			t.Errorf("missing %s field", role)
		}
		verify("textbox")
		e.execute(platform.KeyF, true)
		for _, r := range secret {
			e.searchText(r)
		}
		verify("searchbox")
		e.execute(platform.KeyEscape, false)
		e.execute(platform.KeyEscape, false)
		e.char.draft = &dialogueDraft{index: -1, values: [5]string{secret, secret, secret}}
		verify("textbox")
		e.access.inactive = true
		for _, c := range accessSnapshot(t, e).Controls {
			if c.Focused {
				t.Errorf("inactive window announced focused control %q", c.ID)
			}
		}
	}
}

func TestAssistNestedFocus(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	e := a.s
	e.access.actions = new(AccessibilityActions)
	open := func(id string) {
		t.Helper()
		if !requestAction(t, e, accessSnapshot(t, e), id) {
			t.Fatal("activation", id)
		}
	}
	open("machine/open")
	open("machine/rename-state")
	for _, c := range accessSnapshot(t, e).Controls {
		if !strings.HasPrefix(c.ID, "dialogue/") {
			t.Fatal("graph under rename", c.ID)
		}
	}
	for _, want := range []string{"machine/rename-state", "machine/open"} {
		e.execute(platform.KeyEscape, false)
		accessSnapshot(t, e)
		if e.access.focus != want {
			t.Fatalf("return focus = %q, want %q", e.access.focus, want)
		}
		// The first Escape in control navigation releases the outline.
		e.execute(platform.KeyEscape, false)
	}
	if e.char.machine != nil || e.char.ed.Dirty() {
		t.Fatal("cancelled graph edits survived")
	}
}

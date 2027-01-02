package studio

import (
	"image"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestShortcutFilterAndReset(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	e.openShortcuts()
	typeSheet(e, "Dupl")
	const prefix = "sheet/shortcuts/"
	check := func(field, value string, selected bool) {
		t.Helper()
		e.paint(image.Pt(960, 600))
		for _, b := range e.buttons {
			if b.field == prefix+"filter/"+field {
				if b.value != value || b.selected != selected {
					t.Fatalf("%s count %q, selected %t", field, b.value, b.selected)
				}
				return
			}
		}
		t.Fatalf("missing filter %s", field)
	}
	check("changed", "0", false)
	clickField(t, e, prefix+"edit.duplicate")
	clickField(t, e, prefix+"remove")
	clickField(t, e, prefix+"filter/changed")
	check("changed", "1", true)
	if rows := e.sheet.all; len(rows) != 2 || !rows[0].heading || rows[1].id != "edit.duplicate" || rows[1].key != "" {
		t.Fatal("expected a heading and only the edited command")
	}
	clickField(t, e, prefix+"filter/unassigned")
	e.paint(testSize)
	for _, r := range e.sheet.all {
		if r.key != "" {
			t.Fatalf("assigned command %s in unassigned filter", r.label)
		}
	}
	clickField(t, e, prefix+"edit.duplicate/undo")
	check("changed", "0", false)
	if e.sheet.text != "Dupl" || e.prefs.Shortcuts != "" {
		t.Fatal(e.sheet.text, e.prefs.Shortcuts)
	}
	clickField(t, e, prefix+"filter/changed")
	e.paint(testSize)
	if len(e.sheet.all) != 0 {
		t.Fatal("empty filter kept a row")
	}
	clickField(t, e, prefix+"clear")
	e.paint(testSize)
	if e.sheet.text != "" || len(e.sheet.all) == 0 {
		t.Fatal("clear did not restore the full list")
	}
}

func TestShortcutConflictReview(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	e.openShortcuts()
	typeSheet(e, "Dupl")
	e.sheetKey(platform.KeyEnter, false)
	e.sheetKey(platform.KeyG, true)
	d := e.sheet.capture
	if d == nil || len(d.holders) < 2 {
		t.Fatal("missing affected commands across views")
	}
	clickField(t, e, "sheet/shortcuts/cancel")
	if e.sheet.capture != nil || e.sheet.text != "Dupl" || e.prefs.Shortcuts != "" {
		t.Fatal("cancel changed the search or bindings")
	}
	e.sheetKey(platform.KeyEnter, false)
	e.sheetKey(platform.KeyG, true)
	e.sheetKey(platform.KeyEnter, true) // reserved and breaks consecutive confirmation
	if e.sheet.problem == "" || len(e.sheet.capture.holders) != 0 {
		t.Fatal("stale confirmation for a reserved key")
	}
	e.sheetKey(platform.KeyG, true)
	if e.prefs.Shortcuts != "" {
		t.Fatal("assigned without a second confirmation")
	}
	e.sheetKey(platform.KeyF1+platform.Key(e.options().PlayKey-1), false)
	if !strings.Contains(e.sheet.problem, "Play") || len(e.sheet.capture.holders) != 0 {
		t.Fatal("Play should stay protected", e.sheet.problem)
	}
	e.sheetKey(platform.KeyG, true)
	d = e.sheet.capture
	clickField(t, e, "sheet/shortcuts/reassign")
	if e.sheet.capture != nil || e.keyOf(d.command).String() != "Ctrl+G" {
		t.Fatal("shortcut not reassigned")
	}
	for _, c := range d.holders {
		if e.keyOf(c) != (chord{}) {
			t.Fatal("still assigned to", c.id)
		}
	}
}

func TestShortcutReadOnly(t *testing.T) {
	e := hierarchyStudio(t)
	e.apply = nil
	e.openShortcuts()
	typeSheet(e, "Dupl")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet.capture != nil || e.sheet.listen != nil {
		t.Fatal("cannot capture in a read-only session")
	}
}

func TestShortcutPresetNeedsVisibleConfirmation(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	const custom = "edit.duplicate Ctrl+K"
	e.prefs.Shortcuts = custom
	e.openKeyPresets()
	e.paint(testSize)
	e.sheetKey(platform.KeyEnter, false)
	e.sheetKey(platform.KeyDown, false)
	e.sheetKey(platform.KeyUp, false)
	e.sheetKey(platform.KeyEnter, false)
	if e.prefs.Shortcuts != custom || e.sheet.problem == "" {
		t.Fatal("preset replaced custom shortcuts after the warning was dismissed")
	}
}

package focus_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/focus"
)

func TestScope(t *testing.T) {
	root := newMockWidget("root", false)
	outside := placed("outside", 0, 0)
	dialog := newMockWidget("dialog", false)
	dialog.SetBounds(geometry.NewRect(100, 0, 100, 100))
	first := placed("first", 0, 0)
	second := placed("second", 0, 20)
	dialog.addChild(first)
	dialog.addChild(second)
	root.addChild(outside)
	root.addChild(dialog)
	fm := focus.New(root)

	fm.SetScope(dialog, focus.Scope{Trap: true})
	if !fm.EnterScope(dialog) || fm.Focused() != first {
		t.Fatal("EnterScope should focus the first widget of the dialog")
	}
	fm.Next()
	fm.Next()
	if fm.Focused() != first {
		t.Error("Tab should cycle inside the trapping scope")
	}
	if fm.Move(focus.Left) {
		t.Error("Move(Left) should not leave the trapping scope")
	}

	fm.Focus(second)
	fm.Focus(outside)
	if !fm.EnterScope(dialog) || fm.Focused() != second {
		t.Error("EnterScope should restore the remembered widget")
	}

	fm.RemoveScope(dialog)
	fm.Next()
	if fm.Focused() != outside {
		t.Error("Tab should leave the dialog once its scope is removed")
	}
}

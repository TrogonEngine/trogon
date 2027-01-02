package docking

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
)

// A screen reader reads the panels of each zone as tabs, chooses and
// closes them.
func TestAccessible(t *testing.T) {
	var closed []string
	h := NewHost(OnPanelClose(func(p *Panel, _ Zone) { closed = append(closed, p.Title()) }))
	files, outline := NewPanel(PanelTitle("Files")), NewPanel(PanelTitle("Outline"), Closeable(true))
	h.Dock(files, Left)
	h.Dock(outline, Left)
	h.Dock(NewPanel(PanelTitle("Log")), Bottom)
	if h.AccessibilityRole() != a11y.RoleGroup {
		t.Errorf("role %v", h.AccessibilityRole())
	}
	lists := h.AccessibilityChildren()
	if len(lists) != 2 || lists[0].AccessibilityRole() != a11y.RoleTabList || lists[0].AccessibilityLabel() != "Left" || lists[1].AccessibilityLabel() != "Bottom" || lists[0].AccessibilityValue() != "Outline" {
		t.Fatalf("lists %v", lists)
	}
	tabs := lists[0].(a11y.Parent).AccessibilityChildren()
	if len(tabs) != 2 || tabs[0].AccessibilityLabel() != "Files" || tabs[0].AccessibilityState().Selected || !tabs[1].AccessibilityState().Selected {
		t.Fatalf("tabs %v", tabs)
	}
	if a11y.HasAction(tabs[0], a11y.ActionDismiss) || !a11y.HasAction(tabs[1], a11y.ActionDismiss) {
		t.Error("close actions")
	}

	if !a11y.Perform(tabs[0], a11y.ActionSelect) || h.ActivePanelIndex(Left) != 0 {
		t.Fatalf("select: active %d", h.ActivePanelIndex(Left))
	}
	if a11y.Perform(tabs[0], a11y.ActionSelect) {
		t.Error("the active panel was selected again")
	}
	if !a11y.Perform(tabs[1], a11y.ActionDismiss) || h.PanelCount(Left) != 1 || len(closed) != 1 || closed[0] != "Outline" {
		t.Errorf("close: %d %v", h.PanelCount(Left), closed)
	}
	if a11y.Perform(tabs[1], a11y.ActionSelect) {
		t.Error("a closed panel was selected")
	}
}

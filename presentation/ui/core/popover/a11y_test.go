package popover_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A screen reader reads the popover as a button that opens its content,
// opens it and dismisses it.
func TestAccessiblePopover(t *testing.T) {
	bounds := geometry.NewRect(10, 10, 100, 40)
	shown, hidden := 0, 0
	p := popover.NewPopover(
		popover.TriggerWidget(button.New(button.Text("Filters"))),
		popover.Content(newMockWidget(geometry.NewRect(0, 0, 80, 60))),
		popover.OnShow(func() { shown++ }), popover.OnHide(func() { hidden++ }),
	)
	p.SetBounds(bounds)
	ctx := widget.NewContext()
	om := setupOverlayManager(ctx)
	if p.AccessibilityRole() != a11y.RoleButton || p.AccessibilityLabel() != "Filters" || p.AccessibilityState().IsExpanded() || !p.AccessibilityState().IsExpandable() {
		t.Errorf("%v %q %+v", p.AccessibilityRole(), p.AccessibilityLabel(), p.AccessibilityState())
	}
	if a11y.Perform(p, a11y.ActionExpand) {
		t.Error("a popover never drawn opened")
	}

	p.Draw(ctx, &mockCanvas{})
	if !a11y.Perform(p, a11y.ActionExpand) || !p.IsOpen() || shown != 1 || om.pushCount != 1 {
		t.Fatalf("expand: open %v, shown %d", p.IsOpen(), shown)
	}
	if !p.AccessibilityState().IsExpanded() || !a11y.HasAction(p, a11y.ActionCollapse) {
		t.Errorf("after expand %+v %v", p.AccessibilityState(), p.AccessibilityActions())
	}
	content, ok := om.lastWidget.(a11y.Accessible)
	if !ok || content.AccessibilityRole() != a11y.RoleDialog || content.AccessibilityLabel() != "Filters" || content.AccessibilityState().Modal {
		t.Fatalf("content %v", om.lastWidget)
	}
	if !a11y.Perform(content, a11y.ActionDismiss) || p.IsOpen() || hidden != 1 {
		t.Errorf("dismiss: open %v, hidden %d", p.IsOpen(), hidden)
	}
	if a11y.Perform(content, a11y.ActionDismiss) || a11y.Perform(p, a11y.ActionCollapse) {
		t.Error("closed content closed again")
	}

	named := popover.NewPopover(popover.A11yLabel("Settings"), popover.Disabled(true))
	named.Draw(ctx, &mockCanvas{})
	if named.AccessibilityLabel() != "Settings" || !named.AccessibilityState().Disabled || a11y.Perform(named, a11y.ActionExpand) {
		t.Error("a disabled popover opened")
	}
}

// A screen reader reads the tooltip text as the description of its
// trigger, and the shown tooltip as a tooltip.
func TestAccessibleTooltip(t *testing.T) {
	tip := popover.NewTooltip(popover.TooltipText("Saves the file"))
	if tip.AccessibilityRole() != a11y.RoleGroup || tip.AccessibilityHint() != "Saves the file" || len(tip.AccessibilityActions()) != 0 {
		t.Errorf("%v %q", tip.AccessibilityRole(), tip.AccessibilityHint())
	}
	shown, ok := showTooltip(t, popover.TooltipText("Saves the file")).(a11y.Accessible)
	if !ok || shown.AccessibilityRole() != a11y.RoleTooltip || shown.AccessibilityLabel() != "Saves the file" {
		t.Errorf("shown %v", shown)
	}
}

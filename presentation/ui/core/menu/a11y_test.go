package menu_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/menu"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A screen reader opens a menu of the bar and closes it.
func TestAccessibleBar(t *testing.T) {
	bar := menu.NewBar([]menu.TopMenu{menu.BarMenu("File", menu.Item("New", "", nil)), menu.BarMenu("Edit")})
	bar.SetBounds(geometry.NewRect(0, 0, 400, 32))
	ctx := widget.NewContext()
	om := setupOverlayManager(ctx)
	_ = bar.Layout(ctx, geometry.Loose(geometry.Sz(400, 32)))
	if bar.AccessibilityRole() != a11y.RoleMenuBar || bar.AccessibilityLabel() != "menu bar" {
		t.Errorf("%v %q", bar.AccessibilityRole(), bar.AccessibilityLabel())
	}
	items := bar.AccessibilityChildren()
	if len(items) != 2 || items[0].AccessibilityRole() != a11y.RoleMenuItem || items[0].AccessibilityLabel() != "File" || !items[0].AccessibilityState().IsExpandable() || items[0].AccessibilityState().IsExpanded() {
		t.Fatalf("items %v", items)
	}
	if a11y.Perform(items[0], a11y.ActionExpand) {
		t.Error("a bar never drawn opened a menu")
	}

	bar.Draw(ctx, &mockCanvas{})
	if !a11y.Perform(items[0], a11y.ActionExpand) || bar.OpenIndex() != 0 || om.pushCount != 1 {
		t.Fatalf("expand: open %d, pushed %d", bar.OpenIndex(), om.pushCount)
	}
	file := bar.AccessibilityChildren()[0]
	if !file.AccessibilityState().IsExpanded() || !a11y.HasAction(file, a11y.ActionCollapse) {
		t.Errorf("after expand: %+v %v", file.AccessibilityState(), file.AccessibilityActions())
	}
	if !a11y.Perform(file, a11y.ActionCollapse) || bar.IsOpen() {
		t.Error("collapse did not close the menu")
	}
}

// A screen reader reads the items of a menu, runs one, opens a submenu and
// dismisses the menu.
func TestAccessibleMenu(t *testing.T) {
	ran := ""
	cm := menu.NewContextMenu([]menu.MenuItem{
		menu.Item("Cut", "Ctrl+X", func() { ran = "cut" }),
		menu.Sep(),
		menu.ItemDisabled("Paste", "Ctrl+V"),
		menu.SubMenu("More", menu.Item("Select all", "", func() { ran = "all" })),
	})
	ctx := widget.NewContext()
	setupOverlayManager(ctx)
	cm.Show(ctx, geometry.Pt(10, 10))
	panel, ok := cm.Panel().(a11y.Accessible)
	if !ok {
		t.Fatal("the menu is not accessible")
	}
	if panel.AccessibilityRole() != a11y.RoleMenu || !a11y.HasAction(panel, a11y.ActionDismiss) {
		t.Errorf("%v %v", panel.AccessibilityRole(), panel.AccessibilityActions())
	}
	items := panel.(a11y.Parent).AccessibilityChildren()
	if len(items) != 4 || items[1].AccessibilityRole() != a11y.RoleSeparator {
		t.Fatalf("items %v", items)
	}
	cut, paste, more := items[0], items[2], items[3]
	if cut.AccessibilityRole() != a11y.RoleMenuItem || cut.AccessibilityLabel() != "Cut" || cut.AccessibilityHint() != "Ctrl+X" || !paste.AccessibilityState().Disabled {
		t.Errorf("cut %q %q, paste %+v", cut.AccessibilityLabel(), cut.AccessibilityHint(), paste.AccessibilityState())
	}
	if a11y.Perform(paste, a11y.ActionClick) {
		t.Error("a disabled item ran")
	}

	if !a11y.Perform(more, a11y.ActionExpand) {
		t.Fatal("expand did nothing")
	}
	more = panel.(a11y.Parent).AccessibilityChildren()[3]
	sub := more.(a11y.Parent).AccessibilityChildren()
	if !more.AccessibilityState().IsExpanded() || len(sub) != 1 || sub[0].AccessibilityRole() != a11y.RoleMenu {
		t.Fatalf("submenu %+v %v", more.AccessibilityState(), sub)
	}
	all := sub[0].(a11y.Parent).AccessibilityChildren()[0]
	if !a11y.Perform(all, a11y.ActionClick) || ran != "all" || cm.IsOpen() {
		t.Errorf("ran %q, open %v", ran, cm.IsOpen())
	}

	cm.Show(ctx, geometry.Pt(10, 10))
	panel = cm.Panel().(a11y.Accessible)
	if !a11y.Perform(panel.(a11y.Parent).AccessibilityChildren()[0], a11y.ActionClick) || ran != "cut" || cm.IsOpen() {
		t.Errorf("ran %q, open %v", ran, cm.IsOpen())
	}
	cm.Show(ctx, geometry.Pt(10, 10))
	if !a11y.Perform(cm.Panel().(a11y.Accessible), a11y.ActionDismiss) || cm.IsOpen() {
		t.Error("dismiss did not close the menu")
	}
}

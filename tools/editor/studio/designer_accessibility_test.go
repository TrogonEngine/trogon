package studio

import (
	"fmt"
	"image"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func accessibleDesigner(t *testing.T, source string) (layoutAuthor, *AccessibilitySnapshot) {
	t.Helper()
	root := t.TempDir()
	path := writeSettings(t, root)
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot AccessibilitySnapshot
	a.s.access.publish = func(s AccessibilitySnapshot) { snapshot = s }
	a.s.paint(a.size)
	a.key(keyCanvas)
	return a, &snapshot
}

func TestDesignerAccessibility(t *testing.T) {
	a, s := accessibleDesigner(t, settings)
	lookup := func(prefix, name string) AccessibleControl {
		t.Helper()
		var found AccessibleControl
		for _, c := range s.Controls {
			if !strings.HasPrefix(c.ID, "designer/") {
				continue
			}
			if !c.ReadOnly || !strings.HasPrefix(c.ID, prefix) || !c.Bounds.In(a.s.design.shown().at) || c.Bounds.Empty() {
				t.Fatalf("invalid control %+v", c)
			}
			if _, ok := a.s.actionableControl(s.Revision, c.ID); ok {
				t.Fatal("actionable embedded widget", c)
			}
			if c.Name == name {
				if found.ID != "" {
					t.Fatal("duplicate widget", c)
				}
				found = c
			}
		}
		if found.ID == "" {
			t.Fatal("missing", name, s.Controls)
		}
		return found
	}
	if c := lookup("designer/edit/", "Move up"); !c.Disabled || s.Title != "Screen" {
		t.Fatal(c, s.Title)
	}
	a.key(keyPlay)
	const name = "Tell me about new mail"
	box := lookup("designer/play/", name)
	if box.Role != "switch" || box.Selected || box.Disabled || s.Title != "Screen preview" {
		t.Fatal(box, s.Title)
	}
	prev := s.Revision
	a.click(center(box.Bounds))
	next := lookup("designer/play/", name)
	if next.ID != box.ID || !next.Selected || s.Revision <= prev {
		t.Fatal("missing partial repaint", box, next)
	}
	field := lookup("designer/play/", "Text field")
	a.click(center(field.Bounds))
	if !lookup("designer/play/", "Text field").Focused {
		t.Fatal("missing field focus")
	}
	// A scaled preview must still report logical points and track IDs.
	a.size = image.Pt(780, 540)
	a.s.paintAt(a.size, a.size.Mul(2))
	small := lookup("designer/play/", name)
	if small.ID != box.ID || small.Bounds == box.Bounds {
		t.Fatal("resize", small)
	}
	a.s.panelOpen = true
	a.s.paint(a.size)
	for _, c := range s.Controls {
		if strings.HasPrefix(c.ID, "designer/") {
			t.Fatal("under settings", c)
		}
	}
}

type designerPopup struct{ widget.Widget }

func (designerPopup) Dismiss()    {}
func (designerPopup) Modal() bool { return true }

func TestDesignerAccessibilityPrivacy(t *testing.T) {
	a, s := accessibleDesigner(t, `Stack {
        Button { text: "occluded-label"; width: 120; height: 40 }
        Button { text: "Front surface"; width: 140; height: 50 }
        Column {
            anchor: center
            width: 290
            TextField { kind: password; placeholder: "private-placeholder"; value: "password-secret" }
            TextField { value: "input-secret" }
            Text { text: "private-caption" }
        }
    }`)
	a.key(keyPlay)
	a.s.status = "private-diagnostic"
	a.s.paint(a.size)
	for _, secret := range []string{"occluded-label", "private-placeholder", "private-caption", "input-secret", "password-secret", "private-diagnostic", "••"} {
		if strings.Contains(fmt.Sprint(s), secret) {
			t.Fatal("disclosed", secret)
		}
	}
	var fields, buttons int
	for _, c := range s.Controls {
		if !c.ReadOnly {
			continue
		}
		if c.Role == "textbox" {
			fields++
			if c.Name != "Text field" || c.Value != "" {
				t.Fatal("field metadata", c)
			}
		}
		if c.Name == "Front surface" {
			buttons++
		}
	}
	if fields != 2 || buttons != 1 {
		t.Fatal("control counts", fields, buttons, s.Controls)
	}
	find[*textfield.Widget](a)[0].SetVisible(false)
	a.s.paint(a.size)
	for _, c := range s.Controls {
		if c.Role == "textbox" && c.ReadOnly {
			fields--
		}
	}
	if fields != 1 {
		t.Fatal("invisible field disclosed")
	}
	window := a.s.design.live.App.Window()
	window.Overlays().Push(designerPopup{window.Root()})
	defer window.Overlays().Pop()
	var modal AccessibilitySnapshot
	modal.Size = a.size
	a.s.appendDesignerAccess(&modal)
	if len(modal.Controls) != 0 {
		t.Fatal("under popup", modal.Controls)
	}
}

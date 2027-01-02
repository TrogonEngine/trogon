package studio

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Screen controls belong to the embedded window. Tree paths identify
// widgets without publishing project IDs or text input values.
func (e *studio) appendDesignerAccess(s *AccessibilitySnapshot) {
	surface := e.design.shown()
	if surface == nil || surface.scale <= 0 || surface.at.Empty() {
		return
	}
	win := surface.App.Window()
	if win.HasOverlays() {
		return
	}
	path := "designer/edit"
	if e.design.live != nil {
		path = "designer/play"
	}
	clip := surface.at.Intersect(image.Rectangle{Max: s.Size})
	// Children are painted bottom to top. Traverse in reverse to exclude
	// a control covered by any later sibling, then restore tree order.
	start := len(s.Controls)
	var covered []image.Rectangle
	var walk func(widget.Widget, string, image.Rectangle, bool)
	walk = func(w widget.Widget, id string, parent image.Rectangle, disabled bool) {
		if w == nil || parent.Empty() {
			return
		}
		if visible, ok := w.(interface{ IsVisible() bool }); ok && !visible.IsVisible() {
			return
		}
		if enabled, ok := w.(interface{ IsEnabled() bool }); ok && !enabled.IsEnabled() {
			disabled = true
		}
		a, semantic := w.(a11y.Accessible)
		var state a11y.State
		if semantic {
			state = a.AccessibilityState()
			disabled = disabled || state.Disabled
			if state.Hidden {
				return
			}
		}
		bounds, positioned := surface.widgetBounds(w)
		if positioned {
			if bounds.Empty() || !bounds.Overlaps(parent) {
				return
			}
		}
		children := w.Children()
		if len(children) > 0 {
			if positioned {
				parent = parent.Intersect(bounds)
			}
			base := len(covered)
			for i, c := range slices.Backward(children) {
				walk(c, id+"/"+strconv.Itoa(i), parent, disabled)
				if visible, ok := c.(interface{ IsVisible() bool }); ok && !visible.IsVisible() {
					continue
				}
				if box, ok := surface.widgetBounds(c); ok && box.Overlaps(parent) {
					covered = append(covered, box)
				}
			}
			covered = covered[:base]
			return // Wrappers delegate semantics to the same child.
		}
		if !semantic || !positioned || !bounds.In(parent) || slices.ContainsFunc(covered, bounds.Overlaps) {
			return
		}
		role, name, value := designerLabel(a, state)
		// The designer overview prefixes each named widget with its
		// authored ID. Expose only its type, as in the object tree.
		if e.design.live == nil && role == "button" {
			const separator = "   ·   "
			if i := strings.LastIndex(name, separator); i >= 0 {
				name = strings.TrimSpace(name[i+len(separator):])
			}
		}
		if role == "" || name == "" {
			return
		}
		s.Controls = append(s.Controls, AccessibleControl{
			ID: id, Role: role, Name: name, Value: value, Bounds: bounds,
			ReadOnly: true, Disabled: disabled,
			Selected: state.Selected || state.Checked == a11y.CheckedTrue,
			Focused:  state.Focused && !e.access.browsing && e.access.focus == "" && !e.access.inactive,
		})
	}
	walk(win.Root(), path, clip, false)
	slices.Reverse(s.Controls[start:])
}

// Widget origins are recorded by Draw, including scroll offsets. Only
// the fit-to-window preview scale matters here, not framebuffer density.
func (s *surface) widgetBounds(w widget.Widget) (image.Rectangle, bool) {
	b, ok := w.(interface {
		ScreenBounds() geometry.Rect
		IsScreenOriginValid() bool
	})
	if !ok || !b.IsScreenOriginValid() {
		return image.Rectangle{}, false
	}
	r := b.ScreenBounds()
	convert := func(x float32) int { return int(math.Round(float64(x) * s.scale)) }
	return image.Rect(convert(r.Min.X), convert(r.Min.Y), convert(r.Max.X), convert(r.Max.Y)).Add(s.at.Min), true
}

// Do not query text input contents, including masked text or placeholders.
// Static text, custom-painted canvas nodes and unrecognized widgets are
// excluded. Only numeric sliders report their values.
func designerLabel(a a11y.Accessible, state a11y.State) (role, name, value string) {
	switch a.AccessibilityRole() {
	case a11y.RoleTextField, a11y.RoleTextArea:
		return "textbox", "Text field", ""
	case a11y.RoleSearchBox:
		return "searchbox", "Search", ""
	case a11y.RoleButton:
		role = "button"
	case a11y.RoleCheckbox, a11y.RoleSwitch, a11y.RoleToggleButton:
		role = "switch"
		if state.Checked == a11y.CheckedMixed {
			value = "Mixed"
		}
	case a11y.RoleRadio:
		role = "option"
	case a11y.RoleListItem:
		role = "listitem"
	case a11y.RoleComboBox:
		role = "combobox"
	case a11y.RoleSlider:
		role = "slider"
		if n, err := strconv.ParseFloat(a.AccessibilityValue(), 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			value = strconv.FormatFloat(n, 'g', -1, 64)
		}
	default:
		return "", "", ""
	}
	name = strings.TrimSpace(a.AccessibilityLabel())
	if role == "slider" && name == "" {
		name = "Slider"
	}
	return role, name, value
}

package docking

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a group: the zones around the center.
func (*Host) AccessibilityRole() a11y.Role { return a11y.RoleGroup }

// AccessibilityLabel returns nothing.
func (*Host) AccessibilityLabel() string { return "" }

// AccessibilityHint returns nothing.
func (*Host) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*Host) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it can be used.
func (h *Host) AccessibilityState() a11y.State { return a11y.State{Disabled: !h.IsEnabled()} }

// AccessibilityActions returns nil: the panel tabs are chosen.
func (*Host) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityChildren returns a tab list for each edge zone with panels,
// labeled with the zone, such as "Left". Its tabs are the panels: each
// can be selected, and closed if it is closeable.
func (h *Host) AccessibilityChildren() []a11y.Accessible {
	var lists []a11y.Accessible
	disabled := !h.IsEnabled()
	for z := Zone(0); z < zoneCount; z++ {
		g := &h.zones[z]
		if !z.isEdge() || g.isEmpty() {
			continue
		}
		tabs := make([]a11y.Accessible, len(g.panels))
		for i, p := range g.panels {
			actions := []a11y.Action{a11y.ActionSelect}
			if p.IsCloseable() {
				actions = append(actions, a11y.ActionDismiss)
			}
			tabs[i] = &a11y.Element{
				Role:    a11y.RoleTab,
				Label:   p.Title(),
				State:   a11y.State{Selected: i == g.activeIdx, Disabled: disabled},
				Actions: actions,
				Perform: func(action a11y.Action) bool { return h.performTab(z, p, action) },
			}
		}
		value := ""
		if p := g.activePanel(); p != nil {
			value = p.Title()
		}
		lists = append(lists, &a11y.Element{
			Role:     a11y.RoleTabList,
			Label:    z.String(),
			Value:    value,
			State:    a11y.State{Disabled: disabled},
			Children: tabs,
		})
	}
	return lists
}

// performTab selects or closes a panel, as a click on its tab or close
// button does.
func (h *Host) performTab(z Zone, p *Panel, action a11y.Action) bool {
	g := &h.zones[z]
	i := -1
	for j, q := range g.panels {
		if q == p {
			i = j
		}
	}
	if i < 0 || !h.IsEnabled() {
		return false
	}
	switch action {
	case a11y.ActionSelect:
		if g.activeIdx == i {
			return false
		}
		g.activeIdx = i
		h.MarkNeedsLayout()
		return true
	case a11y.ActionDismiss:
		h.closePanel(z, i)
		return true
	default:
		return false
	}
}

var (
	_ a11y.Accessible = (*Host)(nil)
	_ a11y.Parent     = (*Host)(nil)
)

package a11y

import "testing"

type performer struct {
	mockAccessible
	did []Action
}

func (p *performer) PerformAccessibilityAction(a Action) bool {
	p.did = append(p.did, a)
	return true
}

// An element reports what it holds and performs only the actions it lists.
func TestElement(t *testing.T) {
	var did []Action
	child := &Element{Role: RoleTab, Label: "One"}
	e := &Element{
		Role: RoleTabList, Label: "Tabs", Hint: "h", Value: "One",
		State:    State{Selected: true},
		Actions:  []Action{ActionSelect},
		Children: []Accessible{child},
		Perform:  func(a Action) bool { did = append(did, a); return true },
	}
	if e.AccessibilityRole() != RoleTabList || e.AccessibilityLabel() != "Tabs" || e.AccessibilityHint() != "h" || e.AccessibilityValue() != "One" || !e.AccessibilityState().Selected {
		t.Errorf("%v", e)
	}
	if kids := e.AccessibilityChildren(); len(kids) != 1 || kids[0] != child {
		t.Errorf("children %v", kids)
	}
	if !Perform(e, ActionSelect) || Perform(e, ActionClick) || e.PerformAccessibilityAction(ActionClick) || len(did) != 1 {
		t.Errorf("performed %v", did)
	}
	if Perform(child, ActionSelect) || child.PerformAccessibilityAction(ActionSelect) {
		t.Error("an element without Perform performed")
	}
}

// Perform asks only a Performer, and only for an action it reports.
func TestPerform(t *testing.T) {
	plain := &mockAccessible{actions: []Action{ActionClick}}
	if Perform(plain, ActionClick) {
		t.Error("an Accessible that is no Performer performed")
	}
	p := &performer{mockAccessible: mockAccessible{actions: []Action{ActionClick}}}
	if !Perform(p, ActionClick) || Perform(p, ActionExpand) || len(p.did) != 1 {
		t.Errorf("performed %v", p.did)
	}
	if !HasAction(p, ActionClick) || HasAction(p, ActionDismiss) {
		t.Error("HasAction")
	}
}

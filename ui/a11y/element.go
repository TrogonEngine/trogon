package a11y

import "slices"

// Performer is implemented by an [Accessible] that carries out the actions
// it reports, when assistive technology asks for one.
//
// PerformAccessibilityAction must be called on the UI thread. It does what
// the same input from a mouse or keyboard would do, including callbacks
// and marking the widget for redraw, and reports whether it did anything.
// It returns false for an action the element does not report, or cannot
// do now, such as one asked of a disabled element. Moving the keyboard
// focus ([ActionFocus], [ActionBlur]) is left to the caller, which owns
// the focus manager.
type Performer interface {
	PerformAccessibilityAction(action Action) bool
}

// Parent is implemented by an [Accessible] that paints parts which have no
// widget of their own, such as the tabs of a tab view, the items of a menu
// or the buttons of a dialog.
//
// AccessibilityChildren returns those parts in reading order. A bridge that
// builds the tree from widgets places them before the widget's own
// children. A part may be a widget that the widget paints but does not
// return from its Children, such as the content of a dialog; a bridge
// walks its children as usual. The parts are snapshots: ask again after
// the widget changes.
type Parent interface {
	AccessibilityChildren() []Accessible
}

// Element is an [Accessible] for a part painted by its widget. It is a
// snapshot, made by the widget's [Parent.AccessibilityChildren].
//
// Perform, if set, carries out an action as [Performer] describes; Element
// does not ask it for an action missing from Actions.
type Element struct {
	Role     Role
	Label    string
	Hint     string
	Value    string
	State    State
	Actions  []Action
	Children []Accessible
	Perform  func(Action) bool
}

// AccessibilityRole returns the Role.
func (e *Element) AccessibilityRole() Role { return e.Role }

// AccessibilityLabel returns the Label.
func (e *Element) AccessibilityLabel() string { return e.Label }

// AccessibilityHint returns the Hint.
func (e *Element) AccessibilityHint() string { return e.Hint }

// AccessibilityValue returns the Value.
func (e *Element) AccessibilityValue() string { return e.Value }

// AccessibilityState returns the State.
func (e *Element) AccessibilityState() State { return e.State }

// AccessibilityActions returns the Actions.
func (e *Element) AccessibilityActions() []Action { return e.Actions }

// AccessibilityChildren returns the Children.
func (e *Element) AccessibilityChildren() []Accessible { return e.Children }

// PerformAccessibilityAction calls Perform for one of the Actions.
func (e *Element) PerformAccessibilityAction(action Action) bool {
	if e.Perform == nil || !HasAction(e, action) {
		return false
	}
	return e.Perform(action)
}

// HasAction reports whether a reports the action.
func HasAction(a Accessible, action Action) bool {
	return slices.Contains(a.AccessibilityActions(), action)
}

// Perform asks a to carry out the action, if it reports the action and
// implements [Performer]. It reports whether a did anything.
func Perform(a Accessible, action Action) bool {
	p, ok := a.(Performer)
	return ok && HasAction(a, action) && p.PerformAccessibilityAction(action)
}

var (
	_ Accessible = (*Element)(nil)
	_ Performer  = (*Element)(nil)
	_ Parent     = (*Element)(nil)
)

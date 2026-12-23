package core

import (
	"encoding/json/v2"
	"fmt"
	"slices"
)

// InputButton identifies a physical key, mouse button or gamepad button.
// Code zero is valid, including for the primary mouse button.
type InputButton struct {
	Device InputDevice
	Code   uint16
}

// BindingID names one configurable slot. Slot counts occurrences of Action
// in Context from zero, across all devices, in the original map order.
type BindingID struct {
	Context string `json:"context"`
	Action  string `json:"action"`
	Slot    int    `json:"slot"`
}

// ActionBinding is a copy of a slot and its current and original buttons.
type ActionBinding struct {
	ID      BindingID
	Button  InputButton
	Default InputButton
	Locked  bool
}

// BindingConflict identifies the slot already using a requested button.
// A game can offer SwapBindings if Existing is editable, or cancel by
// leaving the map alone.
type BindingConflict struct {
	Existing ActionBinding
}

func (e *BindingConflict) Error() string {
	b := e.Existing
	return fmt.Sprintf("action map: %s button %d already bound to %q in %q (slot %d)", b.Button.Device, b.Button.Code, b.ID.Action, b.ID.Context, b.ID.Slot)
}

type buttonConfig struct {
	Device string  `json:"device"`
	Code   *uint16 `json:"code"`
}

func (b buttonConfig) button() (InputButton, error) {
	if b.Code == nil || *b.Code >= InputCodes {
		return InputButton{}, fmt.Errorf("missing or invalid button code")
	}
	for d := InputDevice(0); d < inputDeviceCount; d++ {
		if d.String() == b.Device {
			return InputButton{d, *b.Code}, nil
		}
	}
	return InputButton{}, fmt.Errorf("unknown device %q", b.Device)
}

// Bindings returns a detached list in configuration order, including
// disabled contexts. An empty context selects all contexts.
func (m *ActionMap) Bindings(context string) []ActionBinding {
	var out []ActionBinding
	for _, c := range m.contexts {
		if context == "" || c.name == context {
			out = append(out, c.order...)
		}
	}
	return out
}

func (m *ActionMap) editable(id BindingID) (*actionContext, *ActionBinding, error) {
	for i := range m.contexts {
		c := &m.contexts[i]
		if c.name != id.Context {
			continue
		}
		for j := range c.order {
			b := &c.order[j]
			if b.ID == id {
				if b.Locked {
					return nil, nil, fmt.Errorf("action map: binding %+v is locked", id)
				}
				return c, b, nil
			}
		}
		break
	}
	return nil, nil, fmt.Errorf("action map: unknown binding %+v", id)
}

// Rebind changes one slot between ticks. A conflict within the same
// context returns a *BindingConflict and leaves the map unchanged.
// Step releases displaced holds on the next tick. A button already down
// cannot activate its new action until it is released and pressed again.
func (m *ActionMap) Rebind(id BindingID, button InputButton) error {
	c, b, err := m.editable(id)
	if err != nil {
		return err
	}
	if button.Device >= inputDeviceCount || button.Code >= InputCodes {
		return fmt.Errorf("action map: invalid %s button %d", button.Device, button.Code)
	}
	if b.Button == button {
		return nil
	}
	for _, other := range c.order {
		if other.Button == button {
			return &BindingConflict{Existing: other}
		}
	}
	delete(c.buttons, b.Button)
	b.Button = button
	c.buttons[button] = m.Action(id.Action)
	return nil
}

// SwapBindings exchanges two editable buttons within one context.
// Both actions keep their slots and action masks.
func (m *ActionMap) SwapBindings(a, b BindingID) error {
	if a.Context != b.Context {
		return fmt.Errorf("action map: cannot swap bindings across contexts")
	}
	c, first, err := m.editable(a)
	if err != nil {
		return err
	}
	_, second, err := m.editable(b)
	if err != nil {
		return err
	}
	first.Button, second.Button = second.Button, first.Button
	c.buttons[first.Button] = m.Action(a.Action)
	c.buttons[second.Button] = m.Action(b.Action)
	return nil
}

// ResetProfile restores the original buttons and stick response without changing enabled
// contexts or discarding physical input state.
func (m *ActionMap) ResetProfile() {
	m.response = m.defaultResponse
	for _, c := range m.contexts {
		clear(c.buttons)
		for i := range c.order {
			b := &c.order[i]
			b.Button = b.Default
			c.buttons[b.Button] = m.Action(b.ID.Action)
		}
	}
}

type bindingOverride struct {
	BindingID
	buttonConfig
}

type actionProfile struct {
	Bindings     []bindingOverride `json:"bindings"`
	MoveResponse *StickResponse    `json:"move_response,omitempty"`
}

// MarshalProfile returns JSON containing only the changes from the game
// defaults, in configuration order. The caller owns storage of the bytes.
func (m *ActionMap) MarshalProfile() ([]byte, error) {
	var p actionProfile
	if m.response != m.defaultResponse {
		p.MoveResponse = &m.response
	}
	for _, c := range m.contexts {
		for i := range c.order {
			b := &c.order[i]
			if b.Button != b.Default {
				p.Bindings = append(p.Bindings, bindingOverride{b.ID, buttonConfig{b.Button.Device.String(), &b.Button.Code}})
			}
		}
	}
	return json.Marshal(p)
}

// LoadProfile replaces all overrides with the output of MarshalProfile.
// Unlisted slots use their defaults. A malformed profile, unknown slot,
// locked binding or duplicate button leaves the entire map unchanged.
func (m *ActionMap) LoadProfile(data []byte) error {
	var p actionProfile
	if err := json.Unmarshal(data, &p, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("action map: profile: %w", err)
	}
	if p.Bindings == nil {
		return fmt.Errorf("action map: profile needs a bindings array")
	}

	// Check final assignments together. Applying overrides one at a time
	// would reject a swap or a longer rotation.
	pending := make(map[BindingID]InputButton, len(p.Bindings))
	for _, change := range p.Bindings {
		id := change.BindingID
		if _, ok := pending[id]; ok {
			return fmt.Errorf("action map: duplicate override %+v", id)
		}
		button, err := change.button()
		if err != nil {
			return fmt.Errorf("action map: binding %+v: %w", id, err)
		}
		pending[id] = button
	}
	next := slices.Clone(m.contexts)
	for i := range next {
		c := &next[i]
		c.order = slices.Clone(c.order)
		c.buttons = make(map[InputButton]Action, len(c.order))
		for j := range c.order {
			b := &c.order[j]
			b.Button = b.Default
			if button, ok := pending[b.ID]; ok {
				if b.Locked {
					return fmt.Errorf("action map: binding %+v is locked", b.ID)
				}
				b.Button = button
				delete(pending, b.ID)
			}
			if c.buttons[b.Button] != 0 {
				return fmt.Errorf("action map: duplicate %s button %d in %q", b.Button.Device, b.Button.Code, c.name)
			}
			c.buttons[b.Button] = m.Action(b.ID.Action)
		}
	}
	if len(pending) != 0 {
		for _, change := range p.Bindings {
			if _, ok := pending[change.BindingID]; ok {
				return fmt.Errorf("action map: unknown binding %+v", change.BindingID)
			}
		}
	}
	if p.MoveResponse != nil {
		if err := m.SetMoveResponse(*p.MoveResponse); err != nil {
			return err
		}
	} else {
		m.response = m.defaultResponse
	}
	m.contexts = next
	return nil
}

package character

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// FaceMorphs lists the controls on the worn head and face. An expression
// leaves clothing, hair and other independent morphs alone.
func (a *Assembly) FaceMorphs() []string {
	var names []string
	if a != nil {
		for _, part := range a.Parts {
			if strings.EqualFold(part.Slot, "head") || strings.EqualFold(part.Slot, "face") {
				names = append(names, part.Morphs...)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// StoreFace records all controls, including zeroes, so applying a saved
// expression also restores neutral brows and lips after previous edits.
func (e *Editor) StoreFace(index int) error {
	names := e.asm.FaceMorphs()
	if len(names) == 0 {
		return errors.New("no morphs on the head or face")
	}
	return e.Edit(fmt.Sprintf("Store face %d", index), func(p *Preset) error {
		if p.Faces == nil {
			p.Faces = make(map[int]map[string]float64)
		}
		values := make(map[string]float64, len(names))
		for _, name := range names {
			values[name] = p.Weights[name]
		}
		p.Faces[index] = values
		return nil
	})
}

// ApplyFace restores one expression in a single journal edit. Retain saved
// expressions through swaps, but refuse to silently lose a missing channel.
func (e *Editor) ApplyFace(index int) error {
	values := e.preset.Faces[index]
	if len(values) == 0 {
		return fmt.Errorf("face %d is empty", index)
	}
	names := e.asm.FaceMorphs()
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !slices.Contains(names, name) {
			return fmt.Errorf("face %d needs morph %q", index, name)
		}
	}
	return e.Edit(fmt.Sprintf("Apply face %d", index), func(p *Preset) error {
		if p.Weights == nil {
			p.Weights = make(map[string]float64)
		}
		for name, v := range values {
			if v == 0 {
				delete(p.Weights, name)
			} else {
				p.Weights[name] = v
			}
		}
		return nil
	})
}

// Package characters assembles modular character descriptions and samples
// facial animation tracks without a renderer, audio device or asset loader.
package characters

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rig defines the attachment order. BindPose is an importer-supplied identity
// for the skeleton's reference transforms, independent of the rig name.
type Rig struct {
	ID       string `json:"id"`
	BindPose string `json:"bind_pose"`
	Slots    []Slot `json:"slots"`
}

// Slot accepts at most one part. Empty slots must be explicitly optional.
// Attach names the joint that imported parts must be skinned to or nested
// under, such as eyes and teeth under the head.
type Slot struct {
	ID       string `json:"id"`
	Optional bool   `json:"optional,omitempty"`
	Attach   string `json:"attach,omitempty"`
}

// Part references an asset by stable ID. Source and Rights record provenance
// declared by the caller. Matching morph names on different parts share a control.
type Part struct {
	ID       string   `json:"id"`
	Slot     string   `json:"slot"`
	Rig      string   `json:"rig"`
	BindPose string   `json:"bind_pose"`
	Source   string   `json:"source"`
	Rights   string   `json:"rights"`
	Morphs   []string `json:"morphs,omitempty"`
}

// Preset contains references and initial morph values. Unset controls start at zero.
type Preset struct {
	ID      string             `json:"id"`
	Parts   []string           `json:"parts"`
	Weights map[string]float64 `json:"weights,omitempty"`
}

// Character is an immutable assembly snapshot. Construct it with Assemble.
type Character struct {
	parts    []Part
	preset   Preset
	controls []string
}

func validID(id string) bool {
	return id != "" && utf8.ValidString(id) && strings.TrimSpace(id) == id && strings.IndexFunc(id, unicode.IsControl) < 0
}

func validWeight(w float64) bool { return !math.IsNaN(w) && w >= 0 && w <= 1 }

func copyPart(p Part) Part {
	p.Morphs = slices.Clone(p.Morphs)
	return p
}

// Assemble resolves one preset. Catalog IDs must be unique, but the catalog
// may contain assets for other rigs. Compatibility is checked on selected parts.
func Assemble(rig Rig, catalog []Part, preset Preset) (*Character, error) {
	if !validID(rig.ID) || !validID(rig.BindPose) || len(rig.Slots) == 0 {
		return nil, fmt.Errorf("invalid rig %q, bind pose or slots", rig.ID)
	}
	if !validID(preset.ID) || len(preset.Parts) == 0 {
		return nil, fmt.Errorf("invalid or empty preset %q", preset.ID)
	}
	slots := make(map[string]int, len(rig.Slots))
	for i, slot := range rig.Slots {
		if _, exists := slots[slot.ID]; !validID(slot.ID) || exists {
			return nil, fmt.Errorf("invalid or duplicate slot %q", slot.ID)
		}
		slots[slot.ID] = i
	}
	index := make(map[string]int, len(catalog))
	for i, p := range catalog {
		if _, exists := index[p.ID]; !validID(p.ID) || exists {
			return nil, fmt.Errorf("invalid or duplicate part ID %q", p.ID)
		}
		index[p.ID] = i
	}
	selected := make([]Part, len(rig.Slots))
	controls := make(map[string]struct{})
	for _, id := range preset.Parts {
		i, ok := index[id]
		if !ok {
			return nil, fmt.Errorf("unknown part %q", id)
		}
		p := catalog[i]
		slot, ok := slots[p.Slot]
		switch {
		case !ok:
			return nil, fmt.Errorf("part %q needs unknown slot %q", id, p.Slot)
		case selected[slot].ID != "":
			return nil, fmt.Errorf("parts %q and %q compete for slot %q", selected[slot].ID, id, p.Slot)
		case p.Rig != rig.ID:
			return nil, fmt.Errorf("part %q has rig %q, expected %q", id, p.Rig, rig.ID)
		case p.BindPose != rig.BindPose:
			return nil, fmt.Errorf("part %q has bind pose %q, expected %q", id, p.BindPose, rig.BindPose)
		case !validID(p.Source) || !validID(p.Rights):
			return nil, fmt.Errorf("part %q needs source and rights metadata", id)
		}
		seen := make(map[string]bool, len(p.Morphs))
		for _, m := range p.Morphs {
			if !validID(m) || seen[m] {
				return nil, fmt.Errorf("part %q has invalid or duplicate morph %q", id, m)
			}
			seen[m] = true
			controls[m] = struct{}{}
		}
		selected[slot] = copyPart(p)
	}
	c := &Character{preset: Preset{ID: preset.ID, Weights: maps.Clone(preset.Weights)}, controls: slices.Sorted(maps.Keys(controls))}
	for i, slot := range rig.Slots {
		p := selected[i]
		if p.ID == "" {
			if slot.Optional {
				continue
			}
			return nil, fmt.Errorf("missing part for slot %q", slot.ID)
		}
		c.parts = append(c.parts, p)
		c.preset.Parts = append(c.preset.Parts, p.ID)
	}
	for _, name := range slices.Sorted(maps.Keys(preset.Weights)) {
		if _, ok := controls[name]; !ok {
			return nil, fmt.Errorf("unknown morph %q", name)
		}
		if !validWeight(preset.Weights[name]) {
			return nil, fmt.Errorf("invalid weight for morph %q", name)
		}
	}
	return c, nil
}

// Parts returns a deep copy in rig slot order, omitting empty slots.
func (c *Character) Parts() []Part {
	out := slices.Clone(c.parts)
	for i, p := range out {
		out[i] = copyPart(p)
	}
	return out
}

// Preset returns a serializable snapshot in rig slot order.
func (c *Character) Preset() Preset {
	return Preset{ID: c.preset.ID, Parts: slices.Clone(c.preset.Parts), Weights: maps.Clone(c.preset.Weights)}
}

// Package rulechange shares a scene's proposed graph edits between Studio
// and the headless logic command. The scene remains the source of truth.
package rulechange

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

const (
	Suffix   = ".rules.json"
	MaxBytes = 128 << 10
)

// Proposal is ordered for review. Each entity may appear only once.
type Proposal []Change

type Change struct {
	Entity string   `json:"entity"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// Target contains only stable identifiers and immutable program handles.
type Target struct {
	ID             uuid.UUID
	Base, Proposed core.Array
}

func Load(scene string) (Proposal, error) {
	f, err := os.Open(scene + Suffix)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(buf) > MaxBytes {
		return nil, fmt.Errorf("rule proposal exceeds %d bytes", MaxBytes)
	}
	var p Proposal
	if err := json.Unmarshal(buf, &p, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("rule proposal: %w", err)
	}
	return p, nil
}

// Resolve checks all live components before a single write. Unrelated
// edits may stay unsaved. Matching names never retarget a stored change.
func (p Proposal) Resolve(st world.Store) ([]Target, error) {
	if len(p) == 0 {
		return nil, fmt.Errorf("provide at least one graph edit")
	}
	targets := make([]Target, len(p))
	seen := make(map[uuid.UUID]bool, len(p))
	for i, change := range p {
		id, err := uuid.Parse(change.Entity)
		if err != nil || id == (uuid.UUID{}) {
			return nil, fmt.Errorf("invalid proposal entity %q", change.Entity)
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate proposal entity %s", id)
		}
		seen[id] = true
		obj, ok := st.Lookup(id)
		if !ok {
			return nil, fmt.Errorf("proposal entity %s is missing", id)
		}
		base, err := change.validate(st, obj)
		if err != nil {
			return nil, fmt.Errorf("edit %d (%s): %w", i+1, id, err)
		}
		targets[i] = Target{ID: id, Base: base}
	}
	// Avoid interning programs from a batch whose last edit is invalid.
	for i, change := range p {
		data, err := gameplay.EncodeRules(change.After)
		if err != nil {
			return nil, err
		}
		targets[i].Proposed = data
	}
	return targets, nil
}

func (c Change) validate(st world.Store, obj world.Entity) (core.Array, error) {
	g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
	if !ok {
		return core.Array{}, fmt.Errorf("no gameplay graph")
	}
	if c.Before == nil || len(c.After) == 0 {
		return core.Array{}, fmt.Errorf("expected original and proposed rules")
	}
	lines, err := gameplay.Rules(g.Nodes)
	if err != nil {
		return core.Array{}, err
	}
	if slices.Equal(lines, c.After) {
		return core.Array{}, fmt.Errorf("proposed rules already match the graph")
	}
	if !slices.Equal(lines, c.Before) {
		return core.Array{}, fmt.Errorf("rules changed since this proposal was created")
	}
	nodes, err := gameplay.Compile(c.After)
	if err != nil {
		return core.Array{}, err
	}
	return g.Nodes, gameplay.ValidateComponents(st, obj, nodes)
}

// Preview installs a complete proposal on a disposable simulation copy.
func (p Proposal) Preview(st world.Store) error {
	targets, err := p.Resolve(st)
	if err != nil {
		return err
	}
	for _, t := range targets {
		e, _ := st.Lookup(t.ID)
		st.Get(e, gameplay.GraphComponentID).(*gameplay.Graph).Nodes = t.Proposed
	}
	st.Touch()
	return nil
}

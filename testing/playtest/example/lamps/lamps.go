// Package lamps is a minimal second project for the playtest runner. It
// has nothing in common with Waterworks: a scene of lamps, named actions
// that change them and named predicates that check them. A project
// registers its own actions and predicates; scenarios refer to them by
// name, so the same scenario runs from the command line and the editor.
package lamps

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/testing/playtest"
)

// Scene is the authored document: lamps by id and whether each starts lit.
// The runner never changes a Scene; each simulation decodes its own copy.
type Scene struct {
	Lamps map[string]bool `json:"lamps"`
}

// DecodeScene reads a scene and rejects unknown fields and trailing data.
func DecodeScene(data []byte) (*Scene, error) {
	var s Scene
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF || s.Lamps == nil {
		return nil, errors.New("invalid scene")
	}
	return &s, nil
}

// Encode returns the scene's canonical bytes. Map keys are sorted, so
// equal scenes encode equally.
func (s *Scene) Encode() ([]byte, error) {
	return json.Marshal(s)
}

// State is one simulation's world.
type State struct {
	Tick  uint64
	Lamps map[string]bool
	rng   *rand.Rand
}

// Lit reports whether the lamp exists and is on.
func (st *State) Lit(id string) bool { return st.Lamps[id] }

// Rand is the session's seeded random source.
func (st *State) Rand() *rand.Rand { return st.rng }

// Hash digests the tick and every lamp in id order.
func (st *State) Hash() string {
	h := sha256.New()
	fmt.Fprintf(h, "tick=%d\n", st.Tick)
	for _, id := range slices.Sorted(maps.Keys(st.Lamps)) {
		fmt.Fprintf(h, "%s=%t\n", id, st.Lamps[id])
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Action changes the state. Ticks is how long it takes, at least one.
type Action struct {
	Ticks func(Step) uint64
	Apply func(*State, Step) error
}

// Predicate checks the state after a step.
type Predicate func(*State, string) bool

// Project is the set of names a scenario may use.
type Project struct {
	Actions    map[string]Action
	Predicates map[string]Predicate
}

// Step is one scenario input with an optional expectation afterwards.
type Step struct {
	Action string  `json:"action"`
	Target string  `json:"target,omitempty"`
	Ticks  uint64  `json:"ticks,omitempty"`
	Expect *Expect `json:"expect,omitempty"`
}

// Expect names a registered predicate and its target.
type Expect struct {
	Predicate string `json:"predicate"`
	Target    string `json:"target,omitempty"`
}

// Scenario is the portable test: a seed and steps.
type Scenario struct {
	Seed  uint64 `json:"seed"`
	Steps []Step `json:"steps"`
}

// Limits bound a scenario so a run always ends.
const (
	MaxSteps = 256
	MaxTicks = 100_000
)

// Default registers the lamps project's actions and predicates.
func Default() Project {
	one := func(Step) uint64 { return 1 }
	return Project{
		Actions: map[string]Action{
			"toggle": {Ticks: one, Apply: func(st *State, s Step) error {
				if _, ok := st.Lamps[s.Target]; !ok {
					return fmt.Errorf("no lamp %q", s.Target)
				}
				st.Lamps[s.Target] = !st.Lamps[s.Target]
				return nil
			}},
			"wait": {Ticks: func(s Step) uint64 { return max(s.Ticks, 1) }, Apply: func(*State, Step) error { return nil }},
			// flicker toggles one lamp picked by the seeded source.
			"flicker": {Ticks: one, Apply: func(st *State, _ Step) error {
				ids := slices.Sorted(maps.Keys(st.Lamps))
				if len(ids) == 0 {
					return errors.New("no lamps")
				}
				id := ids[st.rng.IntN(len(ids))]
				st.Lamps[id] = !st.Lamps[id]
				return nil
			}},
		},
		Predicates: map[string]Predicate{
			"lit":  func(st *State, id string) bool { return st.Lit(id) },
			"dark": func(st *State, id string) bool { _, ok := st.Lamps[id]; return ok && !st.Lit(id) },
		},
	}
}

// Parse decodes a scenario and rejects unknown names, unknown fields and
// unbounded runs.
func (p Project) Parse(r io.Reader) (Scenario, error) {
	var sc Scenario
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return Scenario{}, err
	}
	if dec.Decode(new(json.RawMessage)) != io.EOF {
		return Scenario{}, errors.New("trailing data")
	}
	if len(sc.Steps) == 0 || len(sc.Steps) > MaxSteps {
		return Scenario{}, errors.New("step count out of range")
	}
	var ticks uint64
	for _, s := range sc.Steps {
		a, ok := p.Actions[s.Action]
		if !ok {
			return Scenario{}, fmt.Errorf("unknown action %q", s.Action)
		}
		if s.Expect != nil {
			if _, ok := p.Predicates[s.Expect.Predicate]; !ok {
				return Scenario{}, fmt.Errorf("unknown predicate %q", s.Expect.Predicate)
			}
		}
		if s.Ticks > MaxTicks {
			return Scenario{}, errors.New("too many ticks")
		}
		if ticks += a.Ticks(s); ticks > MaxTicks {
			return Scenario{}, errors.New("too many ticks")
		}
	}
	return sc, nil
}

// Suite runs scenarios against the scene encoded in scene. Each simulation
// decodes a fresh state from those bytes, so nothing a run does reaches
// the caller's scene.
func (p Project) Suite(scene []byte) playtest.Suite[Scenario] {
	return playtest.Suite[Scenario]{
		Parse:    p.Parse,
		Simulate: func(ctx context.Context, sc Scenario, c *playtest.Case) error { return p.simulate(ctx, scene, sc, c) },
	}
}

func (p Project) simulate(ctx context.Context, scene []byte, sc Scenario, c *playtest.Case) error {
	doc, err := DecodeScene(scene)
	if err != nil {
		return err
	}
	st := &State{Lamps: doc.Lamps, rng: rand.New(rand.NewPCG(sc.Seed, 0))}
	c.Seed = sc.Seed
	c.Hash = st.Hash()
	var done []string
	for i, s := range sc.Steps {
		c.Step, c.Action, c.Previous = i+1, s.Action, strings.Join(done, ",")
		a := p.Actions[s.Action]
		if err := a.Apply(st, s); err != nil {
			return err
		}
		for range a.Ticks(s) {
			if err := ctx.Err(); err != nil {
				return err
			}
			st.Tick++
		}
		c.Tick, c.Hash = st.Tick, st.Hash()
		if e := s.Expect; e != nil && !p.Predicates[e.Predicate](st, e.Target) {
			c.Predicate = e.Predicate
			return fmt.Errorf("expected %s %s", e.Predicate, e.Target)
		}
		done = append(done, s.Action)
	}
	return nil
}

// Lab is the editor-facing entry point. It runs scenarios against the
// open, possibly unsaved scene. A run reads a snapshot of the scene taken
// when it starts; a cancelled run returns an error and no result.
type Lab struct {
	Project Project
	Scene   *Scene
}

// Run runs one scenario given as bytes, as the editor holds it.
func (l Lab) Run(ctx context.Context, name string, data []byte) (playtest.Case, error) {
	snapshot, err := l.Scene.Encode()
	if err != nil {
		return playtest.Case{}, err
	}
	c, _, err := l.Project.Suite(snapshot).RunData(ctx, name, data)
	return c, err
}

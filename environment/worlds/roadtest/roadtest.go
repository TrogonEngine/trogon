// Package roadtest runs portable playtest scenarios on generated road
// networks. A scenario names a seed and steps: "walk" follows the roads
// from where the character stands to a landmark, one tick per metre, and
// checks every step against the character's play limits; the "at"
// predicate checks which landmark the character stands on. The same
// scenario runs from the command line and the editor through
// playtest.Suite.
package roadtest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Step is one scenario input with an optional expectation afterwards.
type Step struct {
	Action string  `json:"action"`
	Target string  `json:"target,omitempty"`
	Expect *Expect `json:"expect,omitempty"`
}

// Expect names a predicate and its target landmark.
type Expect struct {
	Predicate string `json:"predicate"`
	Target    string `json:"target,omitempty"`
}

// Scenario is the portable test: a world seed and steps.
type Scenario struct {
	Seed  uint64 `json:"seed"`
	Steps []Step `json:"steps"`
}

// MaxSteps bounds a scenario. A walk is bounded by the region.
const MaxSteps = 256

// Project runs scenarios on the networks that Roads generates, sampling
// the terrain on Workers goroutines. Results do not depend on Workers.
type Project struct {
	Roads   *worlds.Roads
	Workers int
}

// landmarks lists every landmark name the configuration can produce.
func (p Project) landmarks() map[string]bool {
	c := p.Roads.Config()
	names := map[string]bool{worlds.HubName: true}
	for k := range c.Landmarks {
		names[fmt.Sprintf("landmark/%d", k)] = true
	}
	for name := range c.Authored {
		names[name] = true
	}
	return names
}

// Parse decodes a scenario and rejects unknown fields, actions,
// predicates and landmarks, and runs without steps or with too many.
func (p Project) Parse(r io.Reader) (Scenario, error) {
	var sc Scenario
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return Scenario{}, err
	}
	if dec.More() {
		return Scenario{}, errors.New("trailing data")
	}
	if len(sc.Steps) == 0 || len(sc.Steps) > MaxSteps {
		return Scenario{}, errors.New("step count out of range")
	}
	names := p.landmarks()
	for _, s := range sc.Steps {
		if s.Action != "walk" {
			return Scenario{}, fmt.Errorf("unknown action %q", s.Action)
		}
		if !names[s.Target] {
			return Scenario{}, fmt.Errorf("unknown landmark %q", s.Target)
		}
		if e := s.Expect; e != nil && (e.Predicate != "at" || !names[e.Target]) {
			return Scenario{}, fmt.Errorf("unknown predicate %q or landmark %q", e.Predicate, e.Target)
		}
	}
	return sc, nil
}

// Suite runs scenarios through the playtest runner.
func (p Project) Suite() playtest.Suite[Scenario] {
	return playtest.Suite[Scenario]{Parse: p.Parse, Simulate: p.simulate}
}

// hash digests the tick and the character's cell.
func hash(tick uint64, at procedural.Cell) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "tick=%d\nat=%d,%d\n", tick, at.X, at.Z)))
}

// simulate generates the network for the scenario's seed and walks it
// from the hub. A seed whose landmarks are out of reach fails with the
// generator's diagnostic, which names the seed, the blocked cell and the
// rule.
func (p Project) simulate(ctx context.Context, sc Scenario, c *playtest.Case) error {
	c.Seed = sc.Seed
	n, err := p.Roads.Generate(ctx, sc.Seed, p.Workers)
	if err != nil {
		return err
	}
	ch := p.Roads.Config().Character
	at, tick := n.Landmarks[0].Cell, uint64(0)
	c.Hash = hash(tick, at)
	var done []string
	for i, s := range sc.Steps {
		c.Step, c.Action, c.Previous = i+1, s.Action, strings.Join(done, ",")
		l, _ := n.Landmark(s.Target)
		route := n.Route(at, l.Cell)
		if route == nil {
			return fmt.Errorf("seed %d: no road from %d,%d to %s", sc.Seed, at.X, at.Z, s.Target)
		}
		for _, next := range route[1:] {
			if err := ctx.Err(); err != nil {
				return err
			}
			from, _, _ := n.Ground(at)
			to, b, _ := n.Ground(next)
			if rule, v, limit := ch.Step(from, to, b); rule != "" {
				return fmt.Errorf("seed %d: blocked at cell %d,%d from %d,%d by rule %s (%d cm, limit %d cm)",
					sc.Seed, next.X, next.Z, at.X, at.Z, rule, v, limit)
			}
			at = next
			tick++
		}
		c.Tick, c.Hash = tick, hash(tick, at)
		if e := s.Expect; e != nil {
			want, _ := n.Landmark(e.Target)
			if at != want.Cell {
				c.Predicate = e.Predicate
				return fmt.Errorf("expected at %s", e.Target)
			}
		}
		done = append(done, s.Action)
	}
	return nil
}

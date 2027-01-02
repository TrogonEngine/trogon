package code

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Test records inputs before a tick and assertions after that tick.
type Test struct {
	scene *Scene
	spec  scenario.Scenario
	tick  int
	err   error
}

func (s *Scene) Test(name string) *Test {
	t := &Test{scene: s, spec: scenario.Scenario{Name: name}}
	s.tests = append(s.tests, t)
	return t
}

// Tests returns the scenarios in declaration order. Treat them as read-only.
func (s *Scene) Tests() []scenario.Scenario {
	tests := make([]scenario.Scenario, len(s.tests))
	for i, t := range s.tests {
		tests[i] = t.spec
	}
	return tests
}

func (t *Test) At(tick int) *Test { t.tick = tick; return t }

func (t *Test) target(e *Entity) string {
	if e == nil || e.scene != t.scene {
		t.err = fmt.Errorf("tick %d: expected an entity from this scene", t.tick)
		return ""
	}
	return e.ID().String()
}

func (t *Test) Interact(e *Entity) *Test {
	t.spec.Inputs = append(t.spec.Inputs, scenario.Input{Tick: t.tick, Entity: t.target(e), Action: "interact"})
	return t
}
func (t *Test) Signal(e *Entity, channel int) *Test {
	t.spec.Inputs = append(t.spec.Inputs, scenario.Input{Tick: t.tick, Entity: t.target(e), Action: "signal", Channel: channel})
	return t
}

func (t *Test) expect(e *Entity, c scenario.Check) *Test {
	c.Tick, c.Entity = t.tick, t.target(e)
	t.spec.Checks = append(t.spec.Checks, c)
	return t
}

func (t *Test) Position(e *Entity, axis Axis, want float32) *Test {
	var c scenario.Check
	switch axis {
	case X:
		c.X = &want
	case Y:
		c.Y = &want
	case Z:
		c.Z = &want
	default:
		t.err = fmt.Errorf("tick %d: invalid position axis %d", t.tick, axis)
	}
	return t.expect(e, c)
}
func (t *Test) Intensity(e *Entity, want float32) *Test {
	return t.expect(e, scenario.Check{Intensity: &want})
}
func (t *Test) Flag(e *Entity, want bool) *Test {
	return t.expect(e, scenario.Check{Flag: &want})
}

// An empty channel list asserts that no signals were observed.
func (t *Test) Sent(e *Entity, channels ...int) *Test {
	return t.expect(e, scenario.Check{Sent: append([]int{}, channels...)})
}
func (t *Test) Pending(e *Entity, channels ...int) *Test {
	return t.expect(e, scenario.Check{Pending: append([]int{}, channels...)})
}
func (t *Test) Received(e *Entity, channels ...int) *Test {
	return t.expect(e, scenario.Check{Received: append([]int{}, channels...)})
}

// RunTests runs every case on a fresh world. A failed expectation returns
// the complete reports and a non-nil error suitable for a Go test.
func (s *Scene) RunTests() ([]scenario.Report, error) {
	p, err := s.Program()
	if err != nil {
		return nil, err
	}
	return p.RunTests()
}

// RunTests runs each case from a separate copy of the program's store.
func (p *Program) RunTests() ([]scenario.Report, error) {
	if len(p.Tests) == 0 {
		return nil, fmt.Errorf("%s has no tests", p.Name)
	}
	var reports []scenario.Report
	var first error
	for _, spec := range p.Tests {
		st := store.NewStore(p.Store.Types())
		if _, err := world.Clone(st, p.Store, core.SnapshotPersist, nil); err != nil {
			return nil, err
		}
		run, err := spec.Start(st)
		if err != nil {
			return nil, err
		}
		for !run.Done() {
			if err := run.Step(st); err != nil {
				return nil, fmt.Errorf("%s: %w", spec.Name, err)
			}
		}
		reports = append(reports, run.Report)
		for _, c := range run.Report.Checks {
			if !c.OK && first == nil {
				location := ""
				lines := p.Locations[uuid.MustParse(c.ID)]
				if c.Operation > 0 && c.Operation <= len(lines) && lines[c.Operation-1] != "" {
					location = lines[c.Operation-1] + ": "
				}
				first = fmt.Errorf("%s%s at tick %d: %s.%s expected %v, got %v", location, spec.Name, c.Tick, c.Entity, c.Field, c.Expected, c.Actual)
			}
		}
	}
	return reports, first
}

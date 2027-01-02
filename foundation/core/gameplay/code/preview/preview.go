// Package preview transfers a compiled Go scene between a trusted local
// builder and a running tool. This stream is private to a build, never a
// project file. The game itself does not depend on the preview protocol.
package preview

import (
	"encoding/gob"
	"fmt"
	"io"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
)

type packet struct {
	Name      string
	World     []byte
	Locations code.SourceMap
	Tests     []scenario.Scenario
	Present   []byte
}

// Gob omits zero-valued fields and empty slices. An explicit false, 0
// or empty signal set is an assertion, so retain its presence separately.
func fields(c scenario.Check) byte {
	var mask byte
	for i, ok := range [...]bool{c.X != nil, c.Y != nil, c.Z != nil, c.Intensity != nil, c.Flag != nil, c.Sent != nil, c.Pending != nil, c.Received != nil} {
		if ok {
			mask |= 1 << i
		}
	}
	return mask
}

func restore(c *scenario.Check, mask byte) {
	for i, f := range [...]**float32{&c.X, &c.Y, &c.Z, &c.Intensity} {
		if mask&(1<<i) != 0 && *f == nil {
			*f = new(float32)
		}
	}
	if mask&16 != 0 && c.Flag == nil {
		c.Flag = new(bool)
	}
	for i, f := range [...]*[]int{&c.Sent, &c.Pending, &c.Received} {
		if mask&(32<<i) != 0 && *f == nil {
			*f = []int{}
		}
	}
}

// Write evaluates no test inputs. A mismatched expectation must still
// reach Studio so the user can inspect the trace.
func Write(w io.Writer, scene *code.Scene) error {
	built, err := scene.Program()
	if err != nil {
		return err
	}
	p := packet{Name: built.Name, World: world.AppendWorld(nil, built.Store, core.ScenePersist), Locations: built.Locations, Tests: built.Tests}
	for _, test := range p.Tests {
		for _, c := range test.Checks {
			p.Present = append(p.Present, fields(c))
		}
	}
	return gob.NewEncoder(w).Encode(p)
}

// Read decodes into a fresh store. Only call this on the output of a
// trusted local process built for the same engine.
func Read(r io.Reader) (*code.Program, error) {
	var p packet
	if err := gob.NewDecoder(r).Decode(&p); err != nil {
		return nil, err
	}
	st, err := code.NewStore()
	if err != nil {
		return nil, err
	}
	if err := world.LoadWorld(st, p.World, core.ScenePersist); err != nil {
		return nil, err
	}
	if p.Name == "" || st.Len() == 0 {
		return nil, fmt.Errorf("empty Go preview")
	}
	for i := range st.Len() {
		obj := st.At(i)
		g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		if !ok {
			continue
		}
		nodes, err := gameplay.Decode(g.Nodes)
		if err != nil {
			return nil, err
		}
		if err := gameplay.ValidateComponents(st, obj, nodes); err != nil {
			return nil, err
		}
		if len(nodes) != len(p.Locations[st.ID(obj)]) {
			return nil, fmt.Errorf("incomplete Go source map")
		}
	}
	for _, test := range p.Tests {
		for i := range test.Checks {
			if len(p.Present) == 0 {
				return nil, fmt.Errorf("missing check fields")
			}
			restore(&test.Checks[i], p.Present[0])
			p.Present = p.Present[1:]
		}
		if _, err := test.Start(st); err != nil {
			return nil, fmt.Errorf("%s: %w", test.Name, err)
		}
	}
	if len(p.Present) != 0 {
		return nil, fmt.Errorf("unexpected check fields")
	}
	return &code.Program{Name: p.Name, Store: st, Locations: p.Locations, Tests: p.Tests}, nil
}

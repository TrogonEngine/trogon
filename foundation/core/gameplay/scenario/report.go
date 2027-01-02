package scenario

import (
	"math"
	"math/bits"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

const Tolerance = 1e-5

type Report struct {
	Name   string   `json:"name"`
	Ticks  int      `json:"ticks"`
	Passed int      `json:"passed"`
	Failed int      `json:"failed"`
	Checks []Result `json:"checks"`
}

// Result retains only the checked graph's immutable program and path.
// Operation and Rule identify a relevant instruction when one exists.
// All public operation, rule and tick numbers start at one.
type Result struct {
	Tick      int            `json:"tick"`
	Entity    string         `json:"entity"`
	ID        string         `json:"id"`
	Field     string         `json:"field"`
	Expected  any            `json:"expected"`
	Actual    any            `json:"actual"`
	OK        bool           `json:"ok"`
	Operation int            `json:"operation,omitzero"`
	Rule      int            `json:"rule,omitzero"`
	Source    string         `json:"source,omitzero"`
	Visited   []int          `json:"visited"`
	Passed    []int          `json:"passed"`
	Trace     gameplay.Trace `json:"-"`
}

func numbers(mask uint32) []int {
	var ids []int
	for mask != 0 {
		ids = append(ids, bits.TrailingZeros32(mask)+1)
		mask &= mask - 1
	}
	return ids
}

func (c assertion) evaluate(st world.Store, t gameplay.Trace) Result {
	g := c.g
	obj, _ := st.Lookup(g.id)
	result := Result{Tick: c.tick, Entity: g.name, ID: g.id.String(), Field: c.field, Expected: c.want, Trace: t, Visited: numbers(t.Visited), Passed: numbers(t.Passed)}
	var channels uint32
	axis := strings.Index("xyz", c.field)
	switch want := c.want.(type) {
	case float32:
		var actual float32
		if axis >= 0 {
			actual = st.Get(obj, world.TransformComponentID).(*world.Transform).Position[axis]
		} else {
			actual = st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight).Intensity
		}
		result.Actual = actual
		result.OK = math.Abs(float64(actual)-float64(want)) <= Tolerance
	case bool:
		v := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph).Flag
		result.Actual, result.OK = v, v == want
	case uint32:
		actual := t.Received
		switch c.field {
		case "sent":
			actual = t.Sent
		case "pending":
			actual = st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph).Pending
		}
		result.Expected, result.Actual, result.OK = numbers(want), numbers(actual), actual == want
		channels = actual ^ want
		if channels == 0 {
			channels = actual
		}
	}
	// Prefer the last executed writer. For a missing signal it is useful
	// to show its declared port even when a guard skipped that operation.
	for i, n := range g.nodes {
		match := false
		switch c.field {
		case "x", "y", "z":
			match = n.Axis == axis && (n.Op == gameplay.Move || n.Op == gameplay.Set || n.Op == gameplay.Approach)
		case "intensity":
			match = n.Op == gameplay.Light
		case "flag":
			match = n.Op == gameplay.Toggle
		case "pending", "received":
			match = n.Op == gameplay.Receive
		case "sent":
			match = n.Op == gameplay.Send
		}
		if !match || n.HasChannel() && channels != 0 && gameplay.Signal(n.Channel)&channels == 0 {
			continue
		}
		if t.Passed&(1<<i) != 0 || n.HasChannel() && result.Operation == 0 {
			result.Operation = i + 1
			line := g.mapping[i]
			result.Rule, result.Source = line+1, g.lines[line]
		}
	}
	return result
}

package placement

import (
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)

func TestInvalidObjects(t *testing.T) {
	const parent = `{"world.parent":{"entity":{"$ref":"a"}}}`
	for name, items := range map[string][]*tool.Object{
		"empty":      nil,
		"missing":    {nil},
		"too many":   make([]*tool.Object, MaxObjects+1),
		"too large":  {{Components: strings.Repeat(" ", 4<<20) + "{}"}},
		"no fields":  {{Components: "{}"}},
		"bad fields": {{Components: `{"x":null}`}},
		"name":       {{Name: strings.Repeat("x", 256), Components: "{}"}},
		"coords":     {{Components: "{}", Position: []float64{1, 2}}},
		"overflow":   {{Components: "{}", Position: []float64{1, 2, math.MaxFloat64}}},
		"duplicate":  {{Key: "a", Components: parent}, {Key: "a", Components: parent}},
		"absent":     {{Components: parent}},
		"cycle":      {{Key: "a", Components: parent}},
	} {
		var p Plan
		if err := p.populate(items); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

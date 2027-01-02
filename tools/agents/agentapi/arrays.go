//go:build agentapi

package agentapi

import (
	"encoding/json"
	"encoding/json/jsontext"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// arrayInput holds a checked command until it is applied. Neither the array
// nor its strings enter process-wide intern tables during a preview.
type arrayInput struct {
	kind  core.ValueKind
	items []core.Value
	texts []string
}

func decodeArray(f *core.FieldSchema, raw json.RawMessage) (*arrayInput, error) {
	values, texts, err := world.ParseArrayItems(f, jsontext.Value(raw))
	if err != nil {
		return nil, err
	}
	return &arrayInput{kind: f.Element, items: values, texts: texts}, nil
}

func (a *arrayInput) value() (core.Value, error) {
	var v core.Array
	var err error
	if a.kind == core.KindText {
		v, err = core.NewTextArray(a.texts)
	} else {
		v, err = core.NewArray(a.kind, a.items)
	}
	if err != nil {
		return core.Value{}, err
	}
	return core.ArrayValue(v), nil
}

func (a *arrayInput) encode() json.RawMessage {
	if len(a.texts) > 0 {
		b, _ := json.Marshal(a.texts)
		return b
	}
	return appendArray(nil, len(a.items), func(i int) core.Value { return a.items[i] })
}

func appendArray(b []byte, n int, at func(int) core.Value) []byte {
	b = append(b, '[')
	for i := range n {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendValue(b, at(i))
	}
	return append(b, ']')
}

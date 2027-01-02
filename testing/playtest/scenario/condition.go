package scenario

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// Predicate compares a JSON pointer in a game's public state with a value.
type Predicate struct {
	At    string          `json:"at"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// Find returns the part of a decoded state that a JSON pointer names.
func Find(state any, at string) (any, bool) {
	path, err := pointer(at)
	if err != nil {
		return nil, false
	}
	return find(state, path)
}

func pointer(at string) ([]string, error) {
	if !strings.HasPrefix(at, "/") {
		return nil, fmt.Errorf("at %q: want a JSON pointer such as /player/x", at)
	}
	path := strings.Split(at[1:], "/")
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	for i := range path {
		path[i] = unescape.Replace(path[i])
	}
	return path, nil
}

func find(state any, path []string) (any, bool) {
	for _, part := range path {
		switch v := state.(type) {
		case map[string]any:
			next, ok := v[part]
			if !ok {
				return nil, false
			}
			state = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			state = v[i]
		default:
			return nil, false
		}
	}
	return state, true
}

// Test is a compiled [Predicate].
type Test struct {
	src   Predicate
	path  []string
	want  any
	num   float64
	found bool // the state had the place at least once
	last  any
}

// Compile checks a test. Nil is no test.
func Compile(t *Predicate) (*Test, error) {
	if t == nil {
		return nil, nil
	}
	c := &Test{src: *t}
	var err error
	if c.path, err = pointer(t.At); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(t.Value, &c.want); err != nil {
		return nil, fmt.Errorf("value: %w", err)
	}
	switch t.Op {
	case "eq", "ne":
	case "lt", "le", "gt", "ge":
		var ok bool
		if c.num, ok = c.want.(float64); !ok {
			return nil, fmt.Errorf("%s compares numbers", t.Op)
		}
	default:
		return nil, fmt.Errorf("unknown op %q: use eq, ne, lt, le, gt or ge", t.Op)
	}
	return c, nil
}

func (t *Test) Holds(state any) bool {
	state, ok := find(state, t.path)
	if !ok {
		return false
	}
	t.found, t.last = true, state
	switch t.src.Op {
	case "eq":
		return reflect.DeepEqual(state, t.want)
	case "ne":
		return !reflect.DeepEqual(state, t.want)
	}
	x, ok := state.(float64)
	switch {
	case !ok:
		return false
	case t.src.Op == "lt":
		return x < t.num
	case t.src.Op == "le":
		return x <= t.num
	case t.src.Op == "gt":
		return x > t.num
	}
	return x >= t.num
}

// Unmet says how far the state was from the test.
func (t *Test) Unmet() string {
	if !t.found {
		return "the state never had " + t.src.At
	}
	last, _ := json.Marshal(t.last)
	if len(last) > 200 {
		last = []byte("...")
	}
	return fmt.Sprintf("%s is %s", t.src.At, last)
}

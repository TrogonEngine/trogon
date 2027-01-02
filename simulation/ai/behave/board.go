package behave

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
)

// Data is what the blackboard and arguments hold. In a [Spec] the types are
// called bool, int, float, point and entity.
type Data interface {
	bool | int | float64 | mgl32.Vec3 | uuid.UUID
}

// Key names one entry of the blackboard, for [State.Get] and [State.Set]. It
// comes from [Tree.Key] or [Args.Key] and fits only states of that tree.
type Key[T Data] struct{ at int }

// Input is an argument of an action or condition: a constant, or an entry of
// the blackboard that is read again each time. See [Tick.Read].
type Input[T Data] struct {
	key   Key[T] // counted from 1, or 0 for a constant
	value T
}

func kindOf[T Data]() core.ValueKind {
	var v T
	return toValue(v).Kind()
}

func toValue[T Data](v T) core.Value {
	switch p := any(&v).(type) {
	case *bool:
		return core.BoolValue(*p)
	case *int:
		return core.IntValue(int64(*p))
	case *float64:
		return core.Float64Value(*p)
	case *mgl32.Vec3:
		return core.Vec3Value(*p)
	case *uuid.UUID:
		return core.UUIDValue(*p)
	}
	panic("unreachable")
}

func fromValue[T Data](v core.Value) (out T) {
	switch p := any(&out).(type) {
	case *bool:
		*p = v.Bool()
	case *int:
		*p = int(v.Int())
	case *float64:
		*p = v.Float64()
	case *mgl32.Vec3:
		*p = v.Vec3()
	case *uuid.UUID:
		*p = v.UUID()
	}
	return out
}

func typeName(k core.ValueKind) string {
	switch k {
	case core.KindBool:
		return "bool"
	case core.KindInt:
		return "int"
	case core.KindFloat64:
		return "float"
	case core.KindVec3:
		return "point"
	case core.KindUUID:
		return "entity"
	}
	return k.String()
}

func zeroOf(name string) (core.Value, bool) {
	switch name {
	case "bool":
		return core.BoolValue(false), true
	case "int":
		return core.IntValue(0), true
	case "float":
		return core.Float64Value(0), true
	case "point":
		return core.Vec3Value([3]float32{}), true
	case "entity":
		return core.UUIDValue(uuid.UUID{}), true
	}
	return core.Value{}, false
}

// convert reads a constant of a Spec, from Go or from JSON.
func convert(raw any, kind core.ValueKind) (core.Value, error) {
	wrong := fmt.Errorf("%v is not of type %s", raw, typeName(kind))
	switch kind {
	case core.KindBool:
		if b, ok := raw.(bool); ok {
			return core.BoolValue(b), nil
		}
	case core.KindInt:
		if f, ok := number(raw); ok && f == math.Trunc(f) && math.Abs(f) <= 1<<53 {
			return core.IntValue(int64(f)), nil
		}
	case core.KindFloat64:
		if f, ok := number(raw); ok {
			return core.Float64Value(f), nil
		}
	case core.KindVec3:
		var v [3]float32
		switch p := raw.(type) {
		case mgl32.Vec3:
			v = p
		case []any:
			if len(p) != len(v) {
				return core.Value{}, wrong
			}
			for i := range v {
				f, ok := number(p[i])
				if !ok {
					return core.Value{}, wrong
				}
				v[i] = float32(f)
			}
		default:
			return core.Value{}, wrong
		}
		for _, f := range v {
			if f-f != 0 {
				return core.Value{}, wrong
			}
		}
		return core.Vec3Value(v), nil
	case core.KindUUID:
		switch p := raw.(type) {
		case uuid.UUID:
			return core.UUIDValue(p), nil
		case string:
			if id, err := uuid.Parse(p); err == nil {
				return core.UUIDValue(id), nil
			}
		}
	}
	return core.Value{}, wrong
}

func number(raw any) (float64, bool) {
	switch n := raw.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, n-n == 0
	}
	return 0, false
}

// layout is the blackboard of a tree.
type layout struct {
	names []string
	start []core.Value
}

func (l *layout) find(name string, kind core.ValueKind) (int, error) {
	i := slices.Index(l.names, name)
	switch {
	case i < 0 && len(l.names) == 0:
		return 0, fmt.Errorf("$%s: the board is empty", name)
	case i < 0:
		return 0, fmt.Errorf("$%s is not on the board, which has %s", name, strings.Join(l.names, ", "))
	case kind != 0 && l.start[i].Kind() != kind:
		return 0, fmt.Errorf("$%s is of type %s, not %s", name, typeName(l.start[i].Kind()), typeName(kind))
	}
	return i, nil
}

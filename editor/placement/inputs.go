package placement

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/mods/luatool"
	lua "github.com/yuin/gopher-lua"
)

// Inputs are overrides for fields declared by a trusted Lua tool.
// Values are JSON scalars (float64, string or bool).
type Inputs map[string]any

type Parameter struct {
	Name           string
	Value, Default any
	Min, Max       float64
	Integer        bool
}

func ParseInputs(data []byte) (Inputs, error) {
	var v Inputs
	if len(data) > 64<<10 || json.Unmarshal(data, &v) != nil || v == nil || len(v) > 64 {
		return nil, errors.New("expected a JSON object with up to 64 inputs and 64 KiB")
	}
	for k, value := range v {
		if !luatool.ValidName(k) {
			return nil, fmt.Errorf("invalid input name %q", k)
		}
		switch value.(type) {
		case bool, string, float64:
		default:
			return nil, fmt.Errorf("%s needs a number, text or boolean", k)
		}
	}
	return v, nil
}

func (p Parameter) check(value any) (lua.LValue, error) {
	switch fallback := p.Default.(type) {
	case float64:
		v, ok := value.(float64)
		if !ok || !(v >= p.Min && v <= p.Max) || math.IsInf(v, 0) || p.Integer && math.Trunc(v) != v {
			kind := "number"
			if p.Integer {
				kind = "whole number"
			}
			return nil, fmt.Errorf("%s needs a %s between %g and %g", p.Name, kind, p.Min, p.Max)
		}
		return lua.LNumber(v), nil
	case bool:
		v, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("%s needs a boolean", p.Name)
		}
		return lua.LBool(v), nil
	case string:
		v, ok := value.(string)
		if !ok || len(v) > 255 || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return nil, fmt.Errorf("%s needs text up to 255 bytes", p.Name)
		}
		return lua.LString(v), nil
	default:
		return nil, fmt.Errorf("invalid input type %T", fallback)
	}
}

// input(name, default) takes a boolean or string. A number also needs
// minimum and maximum bounds. The optional fifth argument requires integers.
func (p *Plan) input(values Inputs, seen map[string]bool) lua.LGFunction {
	return func(l *lua.LState) int {
		name := l.CheckString(1)
		if !luatool.ValidName(name) || seen[name] || len(seen) >= 64 {
			l.RaiseError("use up to 64 uniquely named inputs, invalid or duplicate name %q", name)
		}
		field := Parameter{Name: name}
		switch v := l.Get(2).(type) {
		case lua.LString:
			field.Default = string(v)
		case lua.LBool:
			field.Default = bool(v)
		case lua.LNumber:
			field.Default = float64(v)
			field.Min, field.Max = float64(l.CheckNumber(3)), float64(l.CheckNumber(4))
			field.Integer = l.OptBool(5, false)
			if l.GetTop() > 5 || math.IsInf(field.Min, 0) || math.IsInf(field.Max, 0) {
				l.RaiseError("expected finite bounds and an optional integer flag")
			}
		default:
			l.RaiseError("input %s needs a boolean, string or number", name)
		}
		if _, numeric := field.Default.(float64); !numeric && l.GetTop() != 2 {
			l.RaiseError("only numeric inputs take bounds")
		}
		if _, err := field.check(field.Default); err != nil {
			l.RaiseError("invalid default: %s", err)
		}
		field.Value = field.Default
		if v, ok := values[name]; ok {
			field.Value = v
		}
		value, err := field.check(field.Value)
		if err != nil {
			l.RaiseError("%s", err)
		}
		p.Parameters = append(p.Parameters, field)
		seen[name] = true
		l.Push(value)
		return 1
	}
}

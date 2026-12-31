package tool

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Inputs maps field names to JSON numbers, text or switches.
type Inputs map[string]any

type Parameter struct {
	Name           string
	Value, Default any
	Min, Max       float64
	Integer        bool
}

var namePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

func ValidName(name string) bool { return namePattern.MatchString(name) }

func ParseInputs(data []byte) (Inputs, error) {
	var v Inputs
	if len(data) > 64<<10 || json.Unmarshal(data, &v) != nil || v == nil || len(v) > 64 {
		return nil, errors.New("expected a JSON object with up to 64 inputs and 64 KiB")
	}
	for k, value := range v {
		if !ValidName(k) {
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

func (p Parameter) check(value any) error {
	switch p.Default.(type) {
	case float64:
		v, ok := value.(float64)
		if !ok || !(v >= p.Min && v <= p.Max) || math.IsInf(p.Min, 0) || math.IsInf(p.Max, 0) || p.Integer && math.Trunc(v) != v {
			kind := "number"
			if p.Integer {
				kind = "whole number"
			}
			return fmt.Errorf("%s needs a %s between %g and %g", p.Name, kind, p.Min, p.Max)
		}
	case bool:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s needs a boolean", p.Name)
		}
	case string:
		v, ok := value.(string)
		if !ok || len(v) > 255 || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return fmt.Errorf("%s needs text up to 255 bytes", p.Name)
		}
	default:
		return fmt.Errorf("invalid input type %T", p.Default)
	}
	return nil
}

func (p Parameter) resolve(in Inputs) (any, error) {
	if err := p.check(p.Default); err != nil {
		return nil, fmt.Errorf("invalid default: %w", err)
	}
	if v, ok := in[p.Name]; ok {
		return v, p.check(v)
	}
	return p.Default, nil
}

// Validate checks the fields returned by a tool against the requested values.
func (in Inputs) Validate(fields []Parameter) error {
	seen := map[string]bool{}
	for _, p := range fields {
		if !ValidName(p.Name) || seen[p.Name] || len(seen) >= 64 {
			return fmt.Errorf("use up to 64 uniquely named inputs, invalid or duplicate name %q", p.Name)
		}
		seen[p.Name] = true
		v, err := p.resolve(in)
		if err != nil {
			return err
		}
		if p.Value != v {
			return fmt.Errorf("unexpected value for input %q", p.Name)
		}
	}
	for key := range in {
		if !seen[key] {
			return fmt.Errorf("unknown placement input %q", key)
		}
	}
	return nil
}

func (b *Builder) input(p Parameter) any {
	if b.err != nil {
		return p.Default
	}
	if len(b.result.Parameters) >= 64 {
		b.err = errors.New("a tool may declare up to 64 inputs")
		return p.Default
	}
	p.Value, b.err = p.resolve(b.inputs)
	if b.err != nil {
		return p.Default
	}
	b.result.Parameters = append(b.result.Parameters, p)
	return p.Value
}

func (b *Builder) Int(name string, value, min, max int) int {
	return int(b.input(Parameter{Name: name, Default: float64(value), Min: float64(min), Max: float64(max), Integer: true}).(float64))
}

func (b *Builder) Number(name string, value, min, max float64) float64 {
	return b.input(Parameter{Name: name, Default: value, Min: min, Max: max}).(float64)
}

func (b *Builder) Text(name, value string) string {
	return b.input(Parameter{Name: name, Default: value}).(string)
}

func (b *Builder) Bool(name string, value bool) bool {
	return b.input(Parameter{Name: name, Default: value}).(bool)
}

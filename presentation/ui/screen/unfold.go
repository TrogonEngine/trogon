package screen

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Unfold returns the effects that a look in the file consists of, as they are
// now, for a tool that puts them in its place. Lengths are rounded to a
// thousandth of a pixel.
func (v *View) Unfold(look *Node) ([]*Node, error) {
	effects := v.looks[look]
	if effects == nil {
		return nil, fmt.Errorf("%s is not a look", look.Type)
	}
	types := map[string]*Type{}
	for _, t := range effectTypes() {
		types[t.Name] = t
	}
	var nodes []*Node
	for _, fx := range effects() {
		n, err := effectNode(types, fx)
		if err != nil {
			return nil, fmt.Errorf("%s cannot be taken apart: %w", look.Type, err)
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

// effectNode writes an effect as a file has it, without what is the default.
func effectNode(types map[string]*Type, fx textfx.Effect) (*Node, error) {
	v := reflect.Indirect(reflect.ValueOf(fx))
	if !v.IsValid() {
		return nil, errors.New("an effect is empty")
	}
	t := types[v.Type().Name()]
	if t == nil {
		return nil, fmt.Errorf("a %s is made by the program", v.Type().Name())
	}
	with := t.with
	n, plain := &Node{Type: t.Name, OneLine: true}, with("", Value{})
	for i := range t.Props {
		p := &t.Props[i]
		is, was := propField(v, p.Name), propField(plain, p.Name)
		if reflect.DeepEqual(is.Interface(), was.Interface()) {
			continue
		}
		x, number := is.Interface().(float32)
		if number && (p.Name == "speed" || p.Name == "delay") && x == 0 && was.Float() != 0 {
			continue // both mean the default
		}
		if number && x < 0 && was.Float() == 0 && propField(with(p.Name, NumberValue(0)), p.Name).Float() < 0 {
			n.Set(p.Name, NumberValue(0)) // how textfx says none
			continue
		}
		if v := fieldValue(p, is); v.Kind != NoValue {
			n.Set(p.Name, v)
		}
	}
	return n, nil
}

// with makes an effect of the type with at most one property.
func (t *Type) with(prop string, value Value) reflect.Value {
	b := &builder{Options: Options{Library: &Library{types: map[string]*Type{t.Name: t}}, Look: &Look{}}}
	a := &Args{b: b, node: &Node{Type: t.Name}, values: map[string]bound{}, quiet: true}
	if prop != "" {
		a.values[prop] = bound{Value: value}
	}
	return reflect.ValueOf(t.Effect(a))
}

// DefaultOf returns the value of a property of an effect that a file does not
// set. Its Kind is [NoValue] if a file cannot say it, such as for the color of
// the text.
func (t *Type) DefaultOf(prop string) Value {
	p := t.prop(prop)
	if p == nil || t.Effect == nil {
		return Value{}
	}
	plain := t.with("", Value{})
	if is := plain.Kind() == reflect.Struct; !is || plain.Type().Name() != t.Name || plain.Type().PkgPath() != reflect.TypeFor[textfx.Fill]().PkgPath() {
		return Value{} // made by the program
	}
	v := fieldValue(p, propField(plain, prop))
	if v.Kind == NoValue || !reflect.DeepEqual(t.with(prop, v).Interface(), plain.Interface()) {
		return Value{}
	}
	return v
}

// fieldValue writes the field of an effect as a file has it, if it can.
func fieldValue(p *Prop, is reflect.Value) Value { //nolint:cyclop // one case after the other
	switch x := is.Interface().(type) {
	case float32:
		return shortNumber(x)
	case time.Duration:
		return shortNumber(float32(x.Seconds()))
	case int:
		return NumberValue(float64(max(x, 0)))
	case uint32:
		return NumberValue(float64(x))
	case bool:
		return NameValue(fmt.Sprint(x))
	case widget.Color:
		return ColorValue(x)
	case []widget.Color:
		all := Value{Kind: List}
		for _, c := range x {
			all.List = append(all.List, ColorValue(c))
		}
		switch {
		case len(x) == 1 && p.Kind == KindColor:
			return all.List[0]
		case len(x) > 1 && p.Kind == KindColors, len(x) == 1 && p.Name == wordMirror:
			return all
		}
	case []float32:
		all := Value{Kind: List}
		for _, f := range x {
			all.List = append(all.List, shortNumber(f))
		}
		if len(x) > 0 {
			return all
		}
	default: // a choice
		if p.Kind == KindChoice && is.CanUint() && is.Uint() < uint64(len(p.Choices)) {
			return NameValue(p.Choices[is.Uint()])
		}
	}
	return Value{}
}

// propField returns the field of an effect that a property of a file sets.
func propField(v reflect.Value, prop string) reflect.Value {
	if rest, ok := strings.CutPrefix(prop, wordMirror); ok {
		if rest == "" {
			rest = "Colors"
		}
		return v.FieldByName("Mirror").FieldByName(rest)
	}
	name := strings.ToUpper(prop[:1]) + prop[1:]
	if f := v.FieldByName(name); f.IsValid() {
		return f
	}
	paint := v.FieldByName("Paint")
	if name == "Color" {
		return paint.FieldByName("Colors")
	}
	if f := paint.FieldByName(name); f.IsValid() {
		return f
	}
	return paint.FieldByName(strings.TrimPrefix(name, "Color")) // colorAngle, colorSpeed
}

func shortNumber(f float32) Value {
	return NumberValue(math.Round(float64(f)*1000)/1000 + 0) // no -0
}

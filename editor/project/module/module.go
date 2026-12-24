// Package module describes optional project settings without a dependency on Studio.
// Plugins register a Page during app construction. A host resolves the same page
// before it constructs its runtime plugins.
package module

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// Values holds one JSON payload per provider. Only the provider's own
// fields are interpreted. Editing a field retains unknown sibling keys.
type Values map[string]json.RawMessage

func (v Values) Clone() Values {
	c := maps.Clone(v)
	for id, raw := range c {
		c[id] = bytes.Clone(raw)
	}
	return c
}

// Option is a discrete bool, int or string value. Label is optional.
type Option struct {
	Value any
	Label string
}

// Field describes an enumerated setting. Default determines the type and
// Options defines the exact allowed set (including the default).
// Requires, if set, names a boolean switch on this page.
type Field struct {
	ID, Label, Help, Unit string
	Default               any
	Options               []Option
	PerPlatform           bool
	Requires              string
}

func (f Field) Display(v any) string {
	for _, o := range f.Options {
		if o.Value == v && o.Label != "" {
			return o.Label
		}
	}
	if on, ok := v.(bool); ok {
		if on {
			return "On"
		}
		return "Off"
	}
	return strings.TrimSpace(fmt.Sprint(v) + " " + f.Unit)
}

// Page IDs namespace fields on disk and in the settings panel.
// ApplyAt describes when the consuming host reads these settings.
type Page struct {
	ID, Label, ApplyAt string
	Fields             []Field
}

func (p Page) Clone() Page {
	p.Fields = slices.Clone(p.Fields)
	for i := range p.Fields {
		p.Fields[i].Options = slices.Clone(p.Fields[i].Options)
	}
	return p
}

var key = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)

// Check verifies the schema, independent of registration order.
func (p Page) Check() error {
	if !key.MatchString(p.ID) || strings.TrimSpace(p.Label) == "" || strings.TrimSpace(p.ApplyAt) == "" || len(p.Fields) == 0 {
		return fmt.Errorf("module %q needs a valid ID, label, activation time and fields", p.ID)
	}
	fields := map[string]Field{}
	for _, f := range p.Fields {
		name := p.ID + "/" + f.ID
		if !key.MatchString(f.ID) || strings.TrimSpace(f.Label) == "" || len(f.Options) < 2 {
			return fmt.Errorf("invalid setting %s", name)
		}
		if _, ok := fields[f.ID]; ok {
			return fmt.Errorf("duplicate setting %s", name)
		}
		fields[f.ID] = f
		switch f.Default.(type) {
		case bool, int, string:
		default:
			return fmt.Errorf("unsupported type for %s", name)
		}
		seen, labels := map[any]bool{}, map[string]bool{}
		for _, o := range f.Options {
			if reflect.TypeOf(o.Value) != reflect.TypeOf(f.Default) {
				return fmt.Errorf("inconsistent option type for %s", name)
			}
			label := f.Display(o.Value)
			if seen[o.Value] || label == "" || labels[label] {
				return fmt.Errorf("ambiguous option for %s", name)
			}
			seen[o.Value], labels[label] = true, true
		}
		if !seen[f.Default] {
			return fmt.Errorf("default outside options for %s", name)
		}
	}
	for _, f := range p.Fields {
		if f.Requires == "" {
			continue
		}
		dep := fields[f.Requires]
		// A prerequisite must itself always be available. This also excludes cycles.
		if _, ok := dep.Default.(bool); !ok || dep.Requires != "" {
			return fmt.Errorf("%s/%s requires an independent switch %q", p.ID, f.ID, f.Requires)
		}
	}
	return nil
}

// Layer is ordered from least to most specific. Platform marks a target
// override, which only fields opting into PerPlatform can accept.
type Layer struct {
	Source   string
	Values   Values
	Platform bool
}

type Resolved struct {
	Value   any
	Source  string
	Enabled bool
}

func (v Values) fields(id string) (map[string]json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if raw, ok := v[id]; ok {
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, fmt.Errorf("module %q needs a JSON object", id)
		}
	}
	return fields, nil
}

func (f Field) parse(raw json.RawMessage) (any, error) {
	var v any
	var err error
	switch f.Default.(type) {
	case bool:
		var b bool
		err = json.Unmarshal(raw, &b)
		v = b
	case int:
		var n int
		err = json.Unmarshal(raw, &n)
		v = n
	case string:
		var s string
		err = json.Unmarshal(raw, &s)
		v = s
	}
	if err == nil && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		for _, o := range f.Options {
			if o.Value == v {
				return v, nil
			}
		}
	}
	return nil, fmt.Errorf("invalid value for %s", f.ID)
}

// Resolve applies layers in order and validates even shadowed values.
// A disabled field retains its configured value for later use. Consumers
// should check Enabled before applying it. Call Check once at registration.
func (p Page) Resolve(layers ...Layer) (map[string]Resolved, error) {
	out := make(map[string]Resolved, len(p.Fields))
	for _, f := range p.Fields {
		out[f.ID] = Resolved{f.Default, "Default", true}
	}
	for _, l := range layers {
		if _, ok := l.Values[p.ID]; !ok {
			continue
		}
		fields, err := l.Values.fields(p.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.Source, err)
		}
		for _, f := range p.Fields {
			raw, ok := fields[f.ID]
			if !ok {
				continue
			}
			if l.Platform && !f.PerPlatform {
				return nil, fmt.Errorf("%s: %s/%s cannot vary by platform", l.Source, p.ID, f.ID)
			}
			v, err := f.parse(raw)
			if err != nil {
				return nil, fmt.Errorf("%s: %s: %w", l.Source, p.ID, err)
			}
			out[f.ID] = Resolved{v, l.Source, true}
		}
	}
	for _, f := range p.Fields {
		if f.Requires != "" && out[f.Requires].Value != true {
			r := out[f.ID]
			r.Enabled = false
			out[f.ID] = r
		}
	}
	return out, nil
}

// Set writes a single override, or removes it for nil. Never modifies the
// destination if the new value or existing provider object is invalid.
func (p Page) Set(v *Values, id string, value any) error {
	i := slices.IndexFunc(p.Fields, func(f Field) bool { return f.ID == id })
	if i < 0 {
		return fmt.Errorf("unknown field %s/%s", p.ID, id)
	}
	fields, err := v.fields(p.ID)
	if err != nil {
		return err
	}
	if value == nil {
		if _, ok := fields[id]; !ok {
			return nil
		}
		delete(fields, id)
	} else {
		f := p.Fields[i]
		if !slices.ContainsFunc(f.Options, func(o Option) bool { return o.Value == value }) {
			return fmt.Errorf("invalid value for %s/%s", p.ID, id)
		}
		fields[id], err = json.Marshal(value)
		if err != nil {
			return err
		}
	}
	if len(fields) == 0 {
		delete(*v, p.ID)
		if len(*v) == 0 {
			*v = nil
		}
		return nil
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if *v == nil {
		*v = Values{}
	}
	(*v)[p.ID] = raw
	return nil
}

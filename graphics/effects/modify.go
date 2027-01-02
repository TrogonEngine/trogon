package effects

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Field is one number of an effect, for an inspector or a tuning script.
type Field struct {
	// Path is what [Effect.Set] takes, such as "sources.flame.speed",
	// "sources.flame.color.3" or "glows.glow.intensity".
	Path     string
	Value    float64
	Min, Max float64
	// Whole is set for counts and ticks.
	Whole bool
}

// Fields lists every number of the effect's sources and glows with the range
// that Validate accepts. Curves, bursts and floors are not in it, but Set
// reaches them too.
func (e Effect) Fields() []Field {
	var out []Field
	add := func(prefix string, limits []limit) {
		for _, l := range limits {
			for i, v := range l.v {
				out = append(out, Field{Path: prefix + l.path(i), Value: float64(v), Min: float64(l.lo), Max: float64(l.hi)})
			}
		}
	}
	whole := func(path string, v, lo, hi int) {
		out = append(out, Field{Path: path, Value: float64(v), Min: float64(lo), Max: float64(hi), Whole: true})
	}
	for i := range e.Sources {
		s := &e.Sources[i]
		at := "sources." + pathName(s.Name, i) + "."
		whole(at+"count", s.Count, 0, maxCount)
		whole(at+"duration", int(s.Duration), 1, maxTicks)
		whole(at+"lifetime", int(s.Lifetime), 1, maxTicks)
		whole(at+"look.atlas.0", int(s.Look.Atlas[0]), 0, maxAtlas)
		whole(at+"look.atlas.1", int(s.Look.Atlas[1]), 0, maxAtlas)
		whole(at+"look.flipbook.frames", int(s.Look.Flipbook.Frames), 0, math.MaxUint16)
		add(at, s.limits())
	}
	for i := range e.Glows {
		g := &e.Glows[i]
		at := "glows." + pathName(g.Name, i) + "."
		whole(at+"life", int(g.Life), 0, maxTicks)
		add(at, g.limits())
	}
	return out
}

// pathName is how a path names an element of a list. A name with a dot would
// read as two steps of the path, so its number stands for it.
func pathName(name string, i int) string {
	if strings.Contains(name, ".") {
		return strconv.Itoa(i)
	}
	return name
}

// Set returns a copy of the effect with one value changed. The path follows
// the JSON names, with a source, glow or shader by its name or number, and by
// its number alone if the name has a dot:
// "sources.flame.speed", "sources.0.bursts.1.count", "sources.smoke.look".
// The value is what JSON holds there, such as 2.5, "ground" or a whole object
// as a [Look]. An index one past the end of a list adds to it. Set refuses a
// value that makes the effect invalid, and so must not pass through one: set
// both at once by setting their parent.
func (e Effect) Set(path string, value any) (Effect, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return Effect{}, fmt.Errorf("effects: set %q: %w", path, err)
	}
	out := e.clone()
	if err := out.set(path, data); err != nil {
		return Effect{}, err
	}
	if err := out.Validate(); err != nil {
		return Effect{}, fmt.Errorf("effects: set %q: %w", path, err)
	}
	return out, nil
}

func (e *Effect) set(path string, data []byte) error {
	at := reflect.ValueOf(e).Elem()
	for key := range strings.SplitSeq(path, ".") {
		if at.Kind() == reflect.Pointer {
			if at.IsNil() {
				at.Set(reflect.New(at.Type().Elem()))
			}
			at = at.Elem()
		}
		next, err := child(at, key)
		if err != nil {
			return fmt.Errorf("effects: set %q: %w", path, err)
		}
		at = next
	}
	// Start from zero: a vector or object replaces the old one.
	fresh := reflect.New(at.Type())
	if err := json.Unmarshal(data, fresh.Interface(), json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("effects: set %q: %w", path, err)
	}
	at.Set(fresh.Elem())
	return nil
}

func child(v reflect.Value, key string) (reflect.Value, error) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ","); name == key {
				return v.Field(i), nil
			}
		}
		return v, fmt.Errorf("no field %q", key)
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if v.Index(i).Kind() != reflect.Struct {
				break
			}
			if name := v.Index(i).FieldByName("Name"); name.IsValid() && name.String() == key {
				return v.Index(i), nil
			}
		}
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i > v.Len() || i == v.Len() && v.Kind() == reflect.Array {
			return v, fmt.Errorf("no element %q in a list of %d", key, v.Len())
		}
		if i == v.Len() {
			v.Set(reflect.Append(v, reflect.Zero(v.Type().Elem())))
		}
		return v.Index(i), nil
	}
	return v, fmt.Errorf("%q: %s has no parts", key, v.Type())
}

// clone copies everything the effect points to.
func (e Effect) clone() Effect {
	e.Sources, e.Glows, e.Shaders = slices.Clone(e.Sources), slices.Clone(e.Glows), slices.Clone(e.Shaders)
	for i := range e.Sources {
		s := &e.Sources[i]
		s.Bursts, s.SizeOver, s.ColorOver = slices.Clone(s.Bursts), slices.Clone(s.SizeOver), slices.Clone(s.ColorOver)
		if s.Floor != nil {
			f := *s.Floor
			s.Floor = &f
		}
	}
	for i := range e.Glows {
		e.Glows[i].Over = slices.Clone(e.Glows[i].Over)
	}
	return e
}

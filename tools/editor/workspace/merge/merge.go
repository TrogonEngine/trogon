// Package merge performs structural three-way merges of scene and prefab
// files. Callers own file publication and must recheck all three inputs.
package merge

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type Side string

const (
	Ours   Side = "ours"
	Theirs Side = "theirs"
)

type Conflict struct {
	Path               string
	Reason             string
	Base, Ours, Theirs jsontext.Value
}

type Result struct {
	// Data is a canonical preview, never publish it with conflicts outstanding.
	Data      []byte
	Conflicts []Conflict
}

var ErrMarkers = errors.New("unresolved git conflict: open ours, open theirs, or run the structural merge")

func CheckMarkers(data []byte) error {
	for line := range bytes.Lines(data) {
		if bytes.HasPrefix(line, []byte("<<<<<<<")) {
			return ErrMarkers
		}
	}
	return nil
}

type merger struct {
	types     *world.Types
	choices   map[string]Side
	conflicts []Conflict
	orderErr  error
}

func (m *merger) choose(path, reason string, vals [3]jsontext.Value) Side {
	if s := m.choices[path]; s == Ours || s == Theirs {
		return s
	}
	m.conflicts = append(m.conflicts, Conflict{path, reason, vals[0], vals[1], vals[2]})
	return ""
}

// Scene parses and migrates all inputs before comparison. Choices are
// scoped to the exact input triple. Paths use JSON Pointer escaping and
// stable IDs for entities and indices for schema-defined array elements.
func Scene(types *world.Types, base, ours, theirs []byte, choices map[string]Side) (Result, error) {
	return SceneWithCodec(world.CurrentSceneCodec(types), base, ours, theirs, choices)
}

// SceneWithCodec merges under an explicit target schema. Check all version
// bounds before running any migrations. The same codec validates each input
// and the combined result, including the conflict preview.
func SceneWithCodec(codec world.SceneCodec, base, ours, theirs []byte, choices map[string]Side) (Result, error) {
	if codec.Version < 1 || codec.Types == nil {
		return Result{}, fmt.Errorf("%w: invalid scene codec", world.ErrScene)
	}
	m := merger{types: codec.Types, choices: choices}
	inputs := [3][]byte{base, ours, theirs}
	var docs [3]world.Document
	for _, data := range inputs {
		if err := CheckMarkers(data); err != nil {
			return Result{}, err
		}
		var h struct {
			Version int `json:"schema_version"`
		}
		if err := json.Unmarshal(data, &h); err != nil {
			return Result{}, err
		}
		if h.Version > codec.Version {
			return Result{Conflicts: []Conflict{{Path: "/", Reason: "newer schema_version"}}}, nil
		}
	}
	for i, data := range inputs {
		if err := normalizeInput(codec, data, &docs[i]); err != nil {
			return Result{}, fmt.Errorf("input %d: %w", i, err)
		}
	}
	out := world.Document{SchemaVersion: codec.Version}
	out.Entities = m.entities("/entities", docs[0].Entities, docs[1].Entities, docs[2].Entities)
	out.Instances = combine(&m, "/instances", docs[0].Instances, docs[1].Instances, docs[2].Instances, func(v world.DocInstance) string { return v.ID }, m.instance)
	m.parents(&docs, &out)
	out.Links = m.links(docs, &out)
	if m.orderErr != nil {
		return Result{}, m.orderErr
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return Result{}, err
	}
	sc, err := codec.Parse(raw)
	if err != nil {
		return Result{}, err
	}
	data, err := codec.Marshal(sc)
	return Result{data, m.conflicts}, err
}

// links merges the links tables per entity. A link whose entity the
// merged scene now holds itself (one side moved it in) is dropped.
func (m *merger) links(docs [3]world.Document, out *world.Document) map[string]string {
	var tables [3]map[string]jsontext.Value
	for i := range docs {
		tables[i] = map[string]jsontext.Value{}
		for k, v := range docs[i].Links {
			tables[i][k] = encoded(v)
		}
	}
	own := map[string]bool{}
	for _, e := range out.Entities {
		own[e.ID] = true
	}
	for _, in := range out.Instances {
		own[in.ID] = true
		for _, e := range in.Added {
			own[e.ID] = true
		}
	}
	var links map[string]string
	for k, v := range m.object("/links", tables, nil) {
		var scene string
		if own[k] || json.Unmarshal(v, &scene) != nil {
			continue
		}
		if links == nil {
			links = map[string]string{}
		}
		links[k] = scene
	}
	return links
}

func normalizeInput(codec world.SceneCodec, data []byte, doc *world.Document) error {
	sc, err := codec.Parse(data)
	if err != nil {
		return err
	}
	// A field rename can collapse an old override and an orphan onto
	// the same key. Parse sorts these keys, so duplicates are adjacent.
	// Reject them before combine's map can silently keep the last one.
	for i := range sc.Instances {
		inst := &sc.Instances[i]
		for j := 1; j < len(inst.Overrides); j++ {
			a, b := &inst.Overrides[j-1], &inst.Overrides[j]
			if a.Entity == b.Entity && a.Component == b.Component && a.Field == b.Field {
				return fmt.Errorf("%w: instance %s repeats override %s %s.%s", world.ErrScene, inst.ID, b.Entity, b.Component, b.Field)
			}
		}
	}
	canonical, err := codec.Marshal(sc)
	if err != nil {
		return err
	}
	return json.Unmarshal(canonical, doc)
}

func escape(s string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(s) }

// Every item comes from a validated document. Use deterministic JSON
// equality for nested objects, retaining absent vs present distinctions.
func encoded(v any) jsontext.Value {
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	return b
}

func combine[T any](m *merger, path string, b, o, t []T, key func(T) string, descend func(string, [3]T) T) []T {
	entries := map[string][3]*T{}
	for i, list := range [][]T{b, o, t} {
		for j := range list {
			k := key(list[j])
			row := entries[k]
			row[i] = &list[j]
			entries[k] = row
		}
	}
	var result []T
	for _, k := range slices.Sorted(maps.Keys(entries)) {
		row := entries[k]
		vals := [3]jsontext.Value{}
		for i, v := range row {
			if v != nil {
				vals[i] = encoded(*v)
			}
		}
		p := path + "/" + escape(k)
		pick := 1
		switch {
		case bytes.Equal(vals[1], vals[2]), bytes.Equal(vals[0], vals[2]):
		case bytes.Equal(vals[0], vals[1]):
			pick = 2
		case descend != nil && row[0] != nil && row[1] != nil && row[2] != nil:
			result = append(result, descend(p, [3]T{*row[0], *row[1], *row[2]}))
			continue
		default:
			why := "different values"
			if row[0] == nil {
				why = "concurrent additions"
			} else if row[1] == nil || row[2] == nil {
				why = "delete versus edit"
			}
			for i, v := range row {
				if v != nil {
					switch x := any(*v).(type) {
					case member:
						vals[i] = x.Value
					case world.DocOverride:
						vals[i] = x.Value
					}
				}
			}
			if m.choose(p, why, vals) == Theirs {
				pick = 2
			}
		}
		if row[pick] != nil {
			result = append(result, *row[pick])
		}
	}
	return result
}

type member struct {
	Name  string
	Value jsontext.Value
}

func memberKey(v member) string { return v.Name }
func (m *merger) object(p string, objects [3]map[string]jsontext.Value, descend func(string, [3]member) member) map[string]jsontext.Value {
	var lists [3][]member
	for i, obj := range objects {
		for k, v := range obj {
			lists[i] = append(lists[i], member{k, v})
		}
	}
	out := map[string]jsontext.Value{}
	for _, v := range combine(m, p, lists[0], lists[1], lists[2], memberKey, descend) {
		out[v.Name] = v.Value
	}
	return out
}

func (m *merger) component(p string, c [3]member) member {
	var fields [3]map[string]jsontext.Value
	for i, v := range c {
		if v.Value.Kind() != '{' || json.Unmarshal(v.Value, &fields[i]) != nil {
			if m.choose(p, "opaque component", [3]jsontext.Value{c[0].Value, c[1].Value, c[2].Value}) == Theirs {
				return c[2]
			}
			return c[1]
		}
	}
	field := func(path string, a [3]member) member {
		v := m.field(path, c[0].Name, a[0].Name, [3]jsontext.Value{a[0].Value, a[1].Value, a[2].Value})
		return member{a[0].Name, v}
	}
	return member{c[0].Name, encoded(m.object(p, fields, field))}
}

func (m *merger) instance(p string, a [3]world.DocInstance) world.DocInstance {
	scalar := func(name, b, o, t string) string {
		switch {
		case o == b:
			return t
		case t == b || o == t:
			return o
		}
		if m.choose(p+"/"+name, "different values", [3]jsontext.Value{encoded(b), encoded(o), encoded(t)}) == Theirs {
			return t
		}
		return o
	}
	b, o, t := a[0], a[1], a[2]
	removed, overrides := m.prefabChanges(p, a)
	return world.DocInstance{ID: b.ID, Prefab: scalar("prefab", b.Prefab, o.Prefab, t.Prefab), Parent: scalar("parent", b.Parent, o.Parent, t.Parent),
		Added:   m.entities(p+"/added", b.Added, o.Added, t.Added),
		Removed: removed, Overrides: overrides}
}

// A prefab removal masks every override for the entity. Resolve a new
// removal against a concurrent edit as a single choice before merging
// individual fields, otherwise the edited override silently becomes orphaned.
func (m *merger) prefabChanges(path string, inputs [3]world.DocInstance) ([]string, []world.DocOverride) {
	type changes struct {
		Removed   bool                `json:"removed"`
		Overrides []world.DocOverride `json:"overrides"`
	}
	byID := make(map[string]*[3]changes)
	for i, in := range inputs {
		get := func(id string) *changes {
			if byID[id] == nil {
				byID[id] = new([3]changes)
			}
			return &byID[id][i]
		}
		for _, id := range in.Removed {
			get(id).Removed = true
		}
		for _, v := range in.Overrides {
			c := get(v.Entity)
			c.Overrides = append(c.Overrides, v)
		}
	}
	key := func(v world.DocOverride) string { return v.Entity + "/" + escape(v.Component) + "/" + escape(v.Field) }
	var removed []string
	var overrides []world.DocOverride
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		c := byID[id]
		b, o, t := c[0], c[1], c[2]
		if !b.Removed && o.Removed != t.Removed {
			edit := o
			if o.Removed {
				edit = t
			}
			if len(edit.Overrides) > 0 && !bytes.Equal(encoded(edit.Overrides), encoded(b.Overrides)) {
				side := m.choose(path+"/removed/"+escape(id), "delete versus edit",
					[3]jsontext.Value{encoded(b), encoded(o), encoded(t)})
				if side == Theirs {
					o = t
				} else {
					t = o
				}
			}
		}
		drop := o.Removed
		if o.Removed == b.Removed {
			drop = t.Removed
		}
		if drop {
			removed = append(removed, id)
		}
		overrides = append(overrides, combine(m, path+"/overrides", b.Overrides, o.Overrides, t.Overrides, key, m.override)...)
	}
	return removed, overrides
}

package world

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"slices"
)

// Document is a scene file as JSON before its values are decoded: the
// form migrations work on. Component and field values stay raw JSON, so a
// migration can rename, reshape or fill in anything without the current
// schemas.
type Document struct {
	SchemaVersion int           `json:"schema_version"`
	Entities      []DocEntity   `json:"entities"`
	Instances     []DocInstance `json:"instances,omitzero"`
	// Links is the links table (see Scene.Links): entity ID to the GUID
	// of the scene that holds it.
	Links map[string]string `json:"links,omitzero"`
}

// DocEntity is one entity of a [Document].
type DocEntity struct {
	ID         string                    `json:"id"`
	Components map[string]jsontext.Value `json:"components"`
}

// DocInstance is one prefab instance of a [Document].
type DocInstance struct {
	ID        string        `json:"id"`
	Prefab    string        `json:"prefab"`
	Parent    string        `json:"parent,omitzero"`
	Overrides []DocOverride `json:"overrides,omitzero"`
	Removed   []string      `json:"removed,omitzero"`
	Added     []DocEntity   `json:"added,omitzero"`
}

// DocOverride is one override of a [DocInstance].
type DocOverride struct {
	Entity    string         `json:"entity"`
	Component string         `json:"component"`
	Field     string         `json:"field"`
	Value     jsontext.Value `json:"value"`
}

// Migration turns a document of version From into version From+1. It is a
// pure function of the document: no files, no clock, no engine state, so
// it can run on archived fixtures in tests and on a whole project in
// memory before anything is written (blueprint §7, §15.7).
type Migration struct {
	From  int
	Name  string
	Apply func(*Document) error
}

// Migrations is the ordered chain of scene migrations a build knows.
type Migrations struct {
	steps []Migration // ascending From
}

// SceneMigrations returns the scene migrations of this build: every step
// from schema_version 1 up to [SceneVersion]. Version 1 is the first, so
// there are none yet; each format change adds its step here, with an
// archived fixture of the old version in testdata/scenes.
func SceneMigrations() *Migrations { return &Migrations{} }

// Add adds a step. Each From may be added once.
func (m *Migrations) Add(step Migration) error {
	if step.Apply == nil || step.From < 1 {
		return fmt.Errorf("%w: migration %q needs a From of 1 or more and a function", ErrScene, step.Name)
	}
	i, found := slices.BinarySearchFunc(m.steps, step.From, func(s Migration, from int) int { return cmp.Compare(s.From, from) })
	if found {
		return fmt.Errorf("%w: two migrations from version %d (%q, %q)", ErrScene, step.From, m.steps[i].Name, step.Name)
	}
	m.steps = slices.Insert(m.steps, i, step)
	return nil
}

// Migrate runs every step from doc's version up to version to, in order,
// and sets doc's version. A missing step fails, and so does a failing one;
// doc may then be partly migrated, so callers migrate a copy and write
// nothing until every file of the project migrated.
func (m *Migrations) Migrate(doc *Document, to int) error {
	for doc.SchemaVersion < to {
		var step *Migration
		if m != nil {
			if i, ok := slices.BinarySearchFunc(m.steps, doc.SchemaVersion, func(s Migration, from int) int { return cmp.Compare(s.From, from) }); ok {
				step = &m.steps[i]
			}
		}
		if step == nil {
			return fmt.Errorf("%w: no migration from schema_version %d", ErrScene, doc.SchemaVersion)
		}
		if err := step.Apply(doc); err != nil {
			return fmt.Errorf("%w: migration %q from version %d: %w", ErrScene, step.Name, step.From, err)
		}
		// Only the chain advances the version. A step that rewrites it could
		// silently skip a required conversion or cause it to run forever.
		if doc.SchemaVersion != step.From {
			return fmt.Errorf("%w: migration %q changed schema_version from %d to %d", ErrScene, step.Name, step.From, doc.SchemaVersion)
		}
		doc.SchemaVersion++
	}
	return nil
}

// RenameComponent renames a component in every entity of doc, added
// entities and overrides included: a helper for migrations.
func RenameComponent(doc *Document, from, to string) {
	rename := func(es []DocEntity) {
		for i := range es {
			if v, ok := es[i].Components[from]; ok {
				delete(es[i].Components, from)
				es[i].Components[to] = v
			}
		}
	}
	rename(doc.Entities)
	for i := range doc.Instances {
		in := &doc.Instances[i]
		rename(in.Added)
		for j := range in.Overrides {
			if in.Overrides[j].Component == from {
				in.Overrides[j].Component = to
			}
		}
	}
}

// EditComponent calls fn with the fields of every instance of a component
// in doc's entities and added entities, keyed by field name, and stores
// what fn leaves. Overrides of the component are not visited: rename their
// fields with RenameOverrideField.
func EditComponent(doc *Document, name string, fn func(fields map[string]jsontext.Value) error) error {
	edit := func(es []DocEntity) error {
		for i := range es {
			raw, ok := es[i].Components[name]
			if !ok {
				continue
			}
			var fields map[string]jsontext.Value
			if err := jsonUnmarshal(raw, &fields); err != nil {
				return fmt.Errorf("entity %s component %q: %w", es[i].ID, name, err)
			}
			if err := fn(fields); err != nil {
				return fmt.Errorf("entity %s component %q: %w", es[i].ID, name, err)
			}
			out, err := jsonMarshal(fields)
			if err != nil {
				return err
			}
			es[i].Components[name] = out
		}
		return nil
	}
	if err := edit(doc.Entities); err != nil {
		return err
	}
	for i := range doc.Instances {
		if err := edit(doc.Instances[i].Added); err != nil {
			return err
		}
	}
	return nil
}

// RenameOverrideField renames a field in every override of a component.
func RenameOverrideField(doc *Document, component, from, to string) {
	for i := range doc.Instances {
		for j := range doc.Instances[i].Overrides {
			o := &doc.Instances[i].Overrides[j]
			if o.Component == component && o.Field == from {
				o.Field = to
			}
		}
	}
}

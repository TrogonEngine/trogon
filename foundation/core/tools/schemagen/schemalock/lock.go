// Package schemalock reads, updates and checks schema.lock: the checked-in
// record of every component and field ID ever issued, and of the persisted
// layout of each component version (blueprint §7, §15.10).
//
// The lock enforces three rules:
//
//   - An ID is never reissued. A component or field ID keeps its stable
//     name forever; an ID whose field or component was removed stays in the
//     lock as retired and cannot be used again. A component that moved to
//     another package is not removed: it keeps its ID and name there.
//   - A stable name keeps its ID: renaming the Go type or field changes
//     nothing, but giving a known name a new ID is refused.
//   - A component's persisted layout (see core.ComponentSchema.Fingerprint)
//     changes only together with a version bump. A changed layout at the
//     same version is refused, and so is a version that goes down.
//   - A field's meaning stays put at the same version. Enum values and
//     flag bits may only be appended; a reference type and a linear
//     colour tag may be added to a field that had none but never changed
//     or dropped. Anything else needs a version bump and a migration,
//     because stored integers and UUIDs would silently change meaning.
//
// A game's lock also records the first ID of its namespace (first_id).
// Every component in that lock must be at or above it, and the boundary
// never moves once recorded, so the engine and game locks stay disjoint
// (blueprint §7).
//
// tools/schemagen calls [File.Update] on every go generate run and writes
// the result back; CI's drift check then fails if the lock changed and the
// change was not committed, and code owners review every change to it.
// Tests call [File.Check] to prove the generated code matches the lock.
package schemalock

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// Version is the version of the lock file format.
const Version = 1

// File is the content of a schema.lock file.
type File struct {
	LockVersion int `json:"lock_version"`
	// FirstID is the first component ID of a game namespace, or zero for
	// the engine's lock.
	FirstID    uint32      `json:"first_id,omitempty"`
	Components []Component `json:"components"` // in ascending ID order
}

// Component is the lock's record of one component ID.
type Component struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"`
	Package string `json:"package"`
	GoType  string `json:"go_type"`
	Version uint32 `json:"version"`
	// Fingerprint is core.ComponentSchema.Fingerprint of Version, in hex.
	Fingerprint string  `json:"fingerprint"`
	Retired     bool    `json:"retired,omitempty"`
	Fields      []Field `json:"fields"` // in ascending ID order, retired ones included
}

// Field is the lock's record of one field ID.
type Field struct {
	ID    uint32 `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Class string `json:"class"`
	// Element and MaxItems describe an array field.
	Element  string `json:"element,omitempty"`
	MaxItems uint32 `json:"max_items,omitempty"`
	// The semantic refinements of core.FieldSchema, applied to each
	// element of an array.
	Reference string `json:"reference,omitempty"`
	Enum      string `json:"enum,omitempty"`
	Flags     string `json:"flags,omitempty"`
	Colour    bool   `json:"colour,omitempty"`
	Retired   bool   `json:"retired,omitempty"`
}

// record returns the lock's record of a field schema.
func record(sf *core.FieldSchema) Field {
	f := Field{ID: uint32(sf.ID), Name: sf.Name, Kind: sf.Kind.String(), Class: sf.Class.String(),
		Reference: sf.Reference, Enum: sf.Enum, Flags: sf.Flags, Colour: sf.Colour}
	if sf.Kind == core.KindArray {
		f.Element, f.MaxItems = sf.Element.String(), sf.MaxItems
	}
	return f
}

// same reports whether two records describe the same field, ignoring
// retirement.
func (f Field) same(g Field) bool {
	f.Retired, g.Retired = false, false
	return f == g
}

// meaningChange describes how next changes the meaning of the values old
// stored, or returns "" when every stored value keeps its meaning.
func meaningChange(old, next Field) string {
	appended := func(was, now string) bool {
		if was == "" {
			return true
		}
		a, b := strings.Split(was, "|"), strings.Split(now, "|")
		return now != "" && len(b) >= len(a) && slices.Equal(a, b[:len(a)])
	}
	switch {
	case !appended(old.Enum, next.Enum):
		return fmt.Sprintf("enum values %q became %q (values may only be appended)", old.Enum, next.Enum)
	case !appended(old.Flags, next.Flags):
		return fmt.Sprintf("flag bits %q became %q (bits may only be appended)", old.Flags, next.Flags)
	case old.Reference != "" && old.Reference != next.Reference:
		return fmt.Sprintf("reference %q became %q", old.Reference, next.Reference)
	case old.Colour && !next.Colour:
		return "the linear colour tag was dropped"
	}
	return ""
}

// Source is one component as the generator found it in Go source.
type Source struct {
	Schema core.ComponentSchema
	GoType string
}

// Load reads a lock file. A missing file is an empty lock.
func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &File{LockVersion: Version}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse decodes a lock file.
func Parse(b []byte) (*File, error) {
	var f File
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("schema.lock: %w", err)
	}
	if f.LockVersion != Version {
		return nil, fmt.Errorf("schema.lock: lock_version %d, this tool reads %d", f.LockVersion, Version)
	}
	return &f, nil
}

// Marshal encodes the lock canonically: sorted, indented, ending in a
// newline.
func (f *File) Marshal() []byte {
	f.LockVersion = Version
	slices.SortFunc(f.Components, func(a, b Component) int { return cmp.Compare(a.ID, b.ID) })
	for i := range f.Components {
		slices.SortFunc(f.Components[i].Fields, func(a, b Field) int { return cmp.Compare(a.ID, b.ID) })
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		panic(err) // plain structs always marshal
	}
	return append(b, '\n')
}

func fingerprint(s *core.ComponentSchema) string { return fmt.Sprintf("%016x", s.Fingerprint()) }

// Update records the components of package pkg, as found in its source,
// and returns every rule they break, joined. On error the lock may be
// partly updated and must not be written. A component of pkg that is in
// the lock but no longer in the source is marked retired; its fields keep
// their own marks, for when it turns up in another package.
func (f *File) Update(pkg string, srcs []Source) error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	seen := map[uint32]bool{}
	for _, src := range srcs {
		s := src.Schema
		seen[uint32(s.ID)] = true
		if f.FirstID != 0 && uint32(s.ID) < f.FirstID {
			bad("component %q: ID %d is below this lock's first game ID %d", s.Name, s.ID, f.FirstID)
			continue
		}
		i := slices.IndexFunc(f.Components, func(c Component) bool { return c.ID == uint32(s.ID) })
		if j := slices.IndexFunc(f.Components, func(c Component) bool { return c.Name == s.Name }); j >= 0 && j != i {
			bad("component %q: the name was issued ID %d; it cannot take ID %d", s.Name, f.Components[j].ID, s.ID)
			continue
		}
		if i < 0 {
			f.Components = append(f.Components, Component{ID: uint32(s.ID), Name: s.Name})
			i = len(f.Components) - 1
		}
		c := &f.Components[i]
		switch {
		case c.Name != s.Name:
			bad("component ID %d was issued to %q; %q cannot reuse it", s.ID, c.Name, s.Name)
			continue
		case c.Retired && c.Package == pkg:
			bad("component ID %d (%q) is retired and cannot be used again", s.ID, c.Name)
			continue
		case c.Package != "" && c.Package != pkg:
			// The component moved to another package: allowed, its data
			// is keyed by ID. It is retired by now if the package it left
			// was generated first. A second definition in two packages is
			// caught when the registry rejects the duplicate ID.
		}
		fp := fingerprint(&s)
		// Field rules first, on a copy, so both kinds of problem are
		// reported together.
		next := *c
		next.Retired = false
		next.Fields = slices.Clone(c.Fields)
		ferr := next.updateFields(&s, c.Version != 0 && s.Version == c.Version)
		var verr error
		switch {
		case c.Version == 0:
			// New component.
		case s.Version < c.Version:
			verr = fmt.Errorf("component %q: version %d is below the locked version %d", s.Name, s.Version, c.Version)
		case s.Version == c.Version && fp != c.Fingerprint:
			verr = fmt.Errorf("component %q: its persisted fields changed but its version did not; bump version=%d to %d in its //god3:component line", s.Name, c.Version, c.Version+1)
		}
		if ferr != nil || verr != nil {
			errs = append(errs, ferr, verr)
			continue
		}
		next.Package, next.GoType, next.Version, next.Fingerprint = pkg, src.GoType, s.Version, fp
		*c = next
	}
	for i := range f.Components {
		c := &f.Components[i]
		if c.Package == pkg && !seen[c.ID] && !c.Retired {
			c.Retired = true
		}
	}
	return errors.Join(errs...)
}

// updateFields checks and records the fields of one component. At the
// same version, a field's meaning may only be extended (see meaningChange).
func (c *Component) updateFields(s *core.ComponentSchema, sameVersion bool) error {
	var errs []error
	present := map[uint32]bool{}
	for _, sf := range s.Fields {
		present[uint32(sf.ID)] = true
		i := slices.IndexFunc(c.Fields, func(f Field) bool { return f.ID == uint32(sf.ID) })
		if j := slices.IndexFunc(c.Fields, func(f Field) bool { return f.Name == sf.Name }); j >= 0 && j != i {
			errs = append(errs, fmt.Errorf("component %q field %q: the name was issued ID %d; it cannot take ID %d", s.Name, sf.Name, c.Fields[j].ID, sf.ID))
			continue
		}
		rec := record(&sf)
		if i < 0 {
			c.Fields = append(c.Fields, rec)
			continue
		}
		switch old := c.Fields[i]; {
		case old.Name != sf.Name:
			errs = append(errs, fmt.Errorf("component %q: field ID %d was issued to %q; %q cannot reuse it", s.Name, sf.ID, old.Name, sf.Name))
		case old.Retired:
			errs = append(errs, fmt.Errorf("component %q: field ID %d (%q) is retired and cannot be used again", s.Name, sf.ID, old.Name))
		case sameVersion && sf.Class.Persisted() && meaningChange(old, rec) != "":
			errs = append(errs, fmt.Errorf("component %q field %q: %s but its version did not change; bump version=%d to %d and add a migration",
				s.Name, sf.Name, meaningChange(old, rec), s.Version, s.Version+1))
		default:
			c.Fields[i] = rec
		}
	}
	for i := range c.Fields {
		if !present[c.Fields[i].ID] {
			c.Fields[i].Retired = true
		}
	}
	return errors.Join(errs...)
}

// Check proves that schemas, as registered at run time, match the lock:
// each is in the lock, not retired, at the locked version, with the locked
// fingerprint and field IDs. It returns every mismatch, joined.
func (f *File) Check(schemas []core.ComponentSchema) error {
	var errs []error
	for _, s := range schemas {
		if f.FirstID != 0 && uint32(s.ID) < f.FirstID {
			errs = append(errs, fmt.Errorf("component %q (ID %d) is below this lock's first game ID %d", s.Name, s.ID, f.FirstID))
			continue
		}
		i := slices.IndexFunc(f.Components, func(c Component) bool { return c.ID == uint32(s.ID) })
		if i < 0 {
			errs = append(errs, fmt.Errorf("component %q (ID %d) is not in schema.lock; run go generate", s.Name, s.ID))
			continue
		}
		c := &f.Components[i]
		if c.Name != s.Name || c.Retired || c.Version != s.Version || c.Fingerprint != fingerprint(&s) {
			errs = append(errs, fmt.Errorf("component %q (ID %d) does not match schema.lock (locked: %q, version %d, fingerprint %s, retired %v); run go generate",
				s.Name, s.ID, c.Name, c.Version, c.Fingerprint, c.Retired))
			continue
		}
		for _, sf := range s.Fields {
			j := slices.IndexFunc(c.Fields, func(lf Field) bool { return lf.ID == uint32(sf.ID) })
			if j < 0 || c.Fields[j].Retired || !c.Fields[j].same(record(&sf)) {
				errs = append(errs, fmt.Errorf("component %q field %q (ID %d) does not match schema.lock", s.Name, sf.Name, sf.ID))
			}
		}
	}
	return errors.Join(errs...)
}

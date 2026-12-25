package document

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/world"
)

// A level manifest is authored by the game outside the ECS registry.
// Keep the canonical payload in the same journal as field edits.
type opaqueEdit struct {
	Entity        uuid.UUID
	Component     string
	Before, After []byte
}

func (d *Document) opaque(id uuid.UUID, name string) (*world.SceneComponent, error) {
	for i := range d.original.Entities {
		ent := &d.original.Entities[i]
		if ent.ID != id {
			continue
		}
		for j := range ent.Components {
			c := &ent.Components[j]
			if c.Name == name && !c.Known() {
				return c, nil
			}
		}
	}
	return nil, fmt.Errorf("no opaque %s on %s", name, id)
}

// OpaqueEntities lists, in ID order, the entities that carry the opaque
// component name.
func (d *Document) OpaqueEntities(name string) []uuid.UUID {
	var ids []uuid.UUID
	for _, e := range d.original.Entities {
		if slices.ContainsFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == name && !c.Known() }) {
			ids = append(ids, e.ID)
		}
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids
}

func (d *Document) Opaque(id uuid.UUID, name string) ([]byte, error) {
	c, err := d.opaque(id, name)
	if err != nil {
		return nil, err
	}
	return bytes.Clone(c.Raw), nil
}

func (d *Document) SetOpaque(label string, id uuid.UUID, name string, data []byte) error {
	before, err := d.Opaque(id, name)
	if err != nil {
		return err
	}
	after := jsontext.Value(bytes.Clone(data))
	if err := after.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		return nil
	}
	change := &opaqueEdit{id, name, before, after}
	if err := d.applyOpaque(change); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendRecord(record{Label: label, Opaque: change})
}

func (d *Document) applyOpaque(change *opaqueEdit) error {
	c, err := d.opaque(change.Entity, change.Component)
	if err != nil {
		return err
	}
	if !bytes.Equal(c.Raw, change.Before) || !jsontext.Value(change.After).IsValid() {
		return fmt.Errorf("stale or invalid %s", change.Component)
	}
	c.Raw = bytes.Clone(change.After)
	d.structural++

	return nil
}

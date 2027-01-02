package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A level manifest is authored by the game outside the ECS registry.
// Keep the canonical payload in the same journal as field edits.
// A payload can be large and an edit of it small, as one stroke on a tile map,
// so only the parts that differ are kept, with the digests of the whole.
type opaqueEdit struct {
	Entity    uuid.UUID
	Component string
	Spans     []span
	Was, Is   []byte
}

func newOpaqueEdit(id uuid.UUID, name string, before, after []byte) *opaqueEdit {
	was, is := sha256.Sum256(before), sha256.Sum256(after)
	return &opaqueEdit{id, name, spans(before, after), was[:], is[:]}
}

// reversed is the edit that takes e back.
func (e *opaqueEdit) reversed() *opaqueEdit {
	return &opaqueEdit{e.Entity, e.Component, reversed(e.Spans), e.Is, e.Was}
}

// opaqueAfter is the payload that change makes of what the document holds now.
func (d *Document) opaqueAfter(change *opaqueEdit) ([]byte, error) {
	c, err := d.opaque(change.Entity, change.Component)
	if err != nil {
		return nil, err
	}
	was := sha256.Sum256(c.Raw)
	after, ok := splice(c.Raw, change.Spans)
	is := sha256.Sum256(after)
	if !ok || !bytes.Equal(was[:], change.Was) || !bytes.Equal(is[:], change.Is) || !jsontext.Value(after).IsValid() {
		return nil, fmt.Errorf("stale or invalid %s", change.Component)
	}
	return after, nil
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
	change := newOpaqueEdit(id, name, before, after)
	if err := d.applyOpaque(change); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendRecord(record{Label: label, Opaque: change})
}

func (d *Document) applyOpaque(change *opaqueEdit) error {
	after, err := d.opaqueAfter(change)
	if err != nil {
		return err
	}
	c, err := d.opaque(change.Entity, change.Component)
	if err != nil {
		return err
	}
	c.Raw = after
	d.structural++
	return nil
}

package document

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/core"
)

// FieldMigrations is an optional app resource installed alongside the
// component types. A step maps one field from version From to From+1.
// Even an unchanged field must be explicitly carried forward. Never infer
// compatibility from an ID that the new layout could have reused.
type FieldMigrations map[FieldVersion]func(core.FieldID, core.Value) (core.FieldID, core.Value, error)

type FieldVersion struct {
	Component core.ComponentID
	From      uint32
}

// Decode the original bytes each time. Old undo offsets, checksums and
// recovery cursors must remain valid after replaying on a newer build.
func (d *Document) commands(r record, back bool) ([]core.Command, error) {
	types := d.w.App().Schemas()
	steps, _ := d.w.App().Resource[FieldMigrations]()
	cmds := make([]core.Command, 0, len(r.Changes))
	for _, w := range r.Changes {
		b := w.After
		if back || w.Elements != nil {
			b = w.Before
		}
		dec := core.NewFieldDecoder(b)
		if !dec.Next() || dec.Field() != w.Ref.Field {
			return nil, errors.New("invalid journal field")
		}
		cmd := core.Command{Field: w.Ref, Value: dec.Value()}
		if dec.Next() || dec.Err() != nil {
			return nil, errors.New("invalid journal value")
		}
		if w.Elements != nil {
			if len(w.After) != 0 {
				return nil, errors.New("journal has both array patch and replacement")
			}
			after, err := w.Elements.apply(cmd.Value)
			if err != nil {
				return nil, err
			}
			if !back {
				cmd.Value = after
			}
		}
		schema, ok := types.Component(w.Ref.Component)
		if !ok {
			return nil, fmt.Errorf("journal component missing for %s", w.Ref)
		}
		// Pre-versioned journals used the original schemas.
		from := w.Version
		if from == 0 {
			from = 1
		}
		if from > schema.Version {
			return nil, fmt.Errorf("journal %s needs version %d, have %d", schema.Name, from, schema.Version)
		}
		for ; from < schema.Version; from++ {
			step := steps[FieldVersion{w.Ref.Component, from}]
			if step == nil {
				return nil, fmt.Errorf("missing journal migration for %s from version %d", schema.Name, from)
			}
			var err error
			cmd.Field.Field, cmd.Value, err = step(cmd.Field.Field, cmd.Value)
			if err != nil {
				return nil, fmt.Errorf("journal migration for %s from version %d: %w", schema.Name, from, err)
			}
		}
		cmds = append(cmds, cmd)
	}
	if back {
		slices.Reverse(cmds)
	}
	return cmds, nil
}

package document

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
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
// A write that leaves a field of a prefab instance inherited gives it what
// the prefab holds now. local says for each such field whether it ends as an
// override of the scene (see restoring).
func (d *Document) commands(r record, back bool) (cmds []core.Command, local map[core.FieldRef]bool, err error) {
	types := d.w.App().Schemas()
	steps, _ := d.w.App().Resource[FieldMigrations]()
	cmds = make([]core.Command, 0, len(r.Changes))
	for _, w := range r.Changes {
		b := w.After
		if back || w.Elements != nil {
			b = w.Before
		}
		dec := core.NewFieldDecoder(b)
		if !dec.Next() || dec.Field() != w.Ref.Field {
			return nil, nil, errors.New("invalid journal field")
		}
		cmd := core.Command{Field: w.Ref, Value: dec.Value()}
		if dec.Next() || dec.Err() != nil {
			return nil, nil, errors.New("invalid journal value")
		}
		if w.Elements != nil {
			if len(w.After) != 0 {
				return nil, nil, errors.New("journal has both array patch and replacement")
			}
			after, err := w.Elements.apply(cmd.Value)
			if err != nil {
				return nil, nil, err
			}
			if !back {
				cmd.Value = after
			}
		}
		schema, ok := types.Component(w.Ref.Component)
		if !ok {
			return nil, nil, fmt.Errorf("journal component missing for %s", w.Ref)
		}
		// Pre-versioned journals used the original schemas.
		from := w.Version
		if from == 0 {
			from = 1
		}
		if from > schema.Version {
			return nil, nil, fmt.Errorf("journal %s needs version %d, have %d", schema.Name, from, schema.Version)
		}
		for ; from < schema.Version; from++ {
			step := steps[FieldVersion{w.Ref.Component, from}]
			if step == nil {
				return nil, nil, fmt.Errorf("missing journal migration for %s from version %d", schema.Name, from)
			}
			var err error
			cmd.Field.Field, cmd.Value, err = step(cmd.Field.Field, cmd.Value)
			if err != nil {
				return nil, nil, fmt.Errorf("journal migration for %s from version %d: %w", schema.Name, from, err)
			}
		}
		if d.IsInstance(cmd.Field.Entity) {
			own := w.LocalAfter
			if back {
				own = w.LocalBefore
			}
			if base, ok := d.baseField(cmd.Field); ok && !own {
				cmd.Value = base
			}
			if local == nil {
				local = make(map[core.FieldRef]bool)
			}
			// Back, the first of several writes to the field comes last.
			if _, again := local[cmd.Field]; !again || !back {
				local[cmd.Field] = own
			}
		}
		cmds = append(cmds, cmd)
	}
	if back {
		slices.Reverse(cmds)
	}
	return cmds, local, nil
}

// restoring applies a step from the journal: the fields in local become
// overrides, or inherited, as it says and not by their values.
func (d *Document) restoring(local map[core.FieldRef]bool, apply func() error) error {
	d.restore = local
	defer func() { d.restore = nil }()
	return apply()
}

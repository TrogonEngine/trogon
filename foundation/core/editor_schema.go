package core

import (
	"fmt"
	"slices"
)

// EditorComponentKey identifies a schema-backed editor column. Its access
// checks must not alias those of any native Go component or another column.
func EditorComponentKey(id ComponentID) TypeID { return TypeID{editorColumn(id)} }

type editorColumn ComponentID

func (id editorColumn) typeName() string { return fmt.Sprintf("editor.component[%d]", id) }

// ExtendGame accepts additional game schemas and fields at an editor safe
// point. Existing field IDs, names, constraints and storage must stay valid
// for open worlds, pending undo records and snapshots.
func (r *SchemaRegistry) ExtendGame(first ComponentID, schemas ...ComponentSchema) error {
	next := *r
	next.comps = slices.Clone(r.comps)
	var fresh []ComponentSchema
	for _, s := range schemas {
		i, ok := next.index(s.ID)
		if !ok {
			fresh = append(fresh, s)
			continue
		}
		old := next.comps[i]
		if old.ID < first || old.Name != s.Name {
			return fmt.Errorf("%w: %d already identifies %s", ErrSchema, old.ID, old.Name)
		}
		if errs := s.validate(); len(errs) > 0 {
			return errs[0]
		}
		for _, prior := range old.Fields {
			f, ok := s.Field(prior.ID)
			if !ok || !sameEditorField(prior, *f) {
				return fmt.Errorf("%w: %s.%s changed or was removed. Reopen the project after updating its scenes", ErrSchema, old.Name, prior.Name)
			}
		}
		s.Fields = slices.Clone(s.Fields)
		next.comps[i] = s
	}
	if err := next.RegisterGame(first, fresh...); err != nil {
		return err
	}
	*r = next
	return nil
}

func sameEditorField(a, b FieldSchema) bool {
	a.Doc, a.Unit, a.Colour = b.Doc, b.Unit, b.Colour
	return a == b
}

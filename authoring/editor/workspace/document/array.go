package document

import (
	"errors"

	"github.com/trogonengine/trogon/authoring/editor/internal/arraydiff"
	"github.com/trogonengine/trogon/foundation/core"
)

// Keep one complete before image. This makes every record independently
// recoverable, even across schema migrations or multiple writes to the
// same array in one batch. Indices are one-based in the field stream.
type arrayPatch struct {
	Length int
	Edits  []byte
}

func journalWrite(version uint32, change core.FieldChange) write {
	w := write{Version: version, Ref: change.Field, Before: core.AppendField(nil, change.Field.Field, change.Before)}
	if change.Before.Kind() == core.KindArray && change.After.Kind() == core.KindArray {
		b, a := change.Before.Array(), change.After.Array()
		n, m := b.Len(), a.Len()
		if b.Element() == a.Element() && !arraydiff.Shifted(n, m, b.At, a.At) {
			p := &arrayPatch{Length: m}
			for i := range m {
				v := a.At(i)
				if i >= n || b.At(i) != v {
					p.Edits = core.AppendField(p.Edits, core.FieldID(i+1), v)
				}
			}
			w.Elements = p
			return w
		}
	}
	w.After = core.AppendField(nil, change.Field.Field, change.After)
	return w
}

// Decode and check the entire patch before the command bus can mutate
// the world. Appends must supply every element after the old end.
func (p *arrayPatch) apply(base core.Value) (core.Value, error) {
	if p.Length < 0 || p.Length > core.MaxArrayLen || base.Kind() != core.KindArray {
		return core.Value{}, errors.New("invalid journal array patch")
	}
	a := base.Array()
	values := make([]core.Value, p.Length)
	for i := range min(len(values), a.Len()) {
		values[i] = a.At(i)
	}
	d := core.NewFieldDecoder(p.Edits)
	for d.Next() {
		if d.Field() > core.FieldID(len(values)) || d.Value().Kind() != a.Element() {
			return core.Value{}, errors.New("invalid journal array element")
		}
		values[d.Field()-1] = d.Value()
	}
	if err := d.Err(); err != nil {
		return core.Value{}, err
	}
	next, err := core.NewArray(a.Element(), values)
	if err != nil {
		return core.Value{}, err
	}
	return core.ArrayValue(next), nil
}

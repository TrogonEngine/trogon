package studio

import "github.com/trogonengine/trogon/foundation/core"

const (
	noteComponentID core.ComponentID = 300
	noteName                         = "studio.note"
)

// Note is a text about an object for the people who build the scene. Like
// world.editor_info, its field is for the editor only: scene files keep it,
// a bake and a save leave it out. Games do not know the component, so what
// they load of a scene skips it.
type Note struct {
	Text core.Text
}

func (Note) Schema() core.ComponentSchema {
	return core.ComponentSchema{ID: noteComponentID, Name: noteName, Version: 1,
		Doc:    "Note is a text about an object for the people who build the scene.",
		Fields: []core.FieldSchema{{ID: 1, Name: "text", Kind: core.KindText, Class: core.Editor}}}
}

func (n *Note) GetField(id core.FieldID) (core.Value, bool) {
	if id == 1 {
		return core.TextValue(n.Text), true
	}
	return core.Value{}, false
}

func (n *Note) SetField(id core.FieldID, v core.Value) error {
	if id != 1 {
		return core.UnknownField(noteName, id)
	}
	if v.Kind() != core.KindText {
		return core.KindMismatch(noteName, id, core.KindText, v)
	}
	n.Text = v.Text()
	return nil
}

// HashState leaves the text out: it is no state of the simulation.
func (n *Note) HashState(h *core.StateHasher) { h.Uint32(uint32(noteComponentID)) }

func (n *Note) AppendState(dst []byte, classes core.ClassMask) []byte {
	if classes.Has(core.Editor) {
		dst = core.AppendField(dst, 1, core.TextValue(n.Text))
	}
	return dst
}

func (n *Note) DecodeState(src []byte, classes core.ClassMask) error {
	d := core.NewFieldDecoder(src)
	for d.Next() {
		if d.Field() != 1 {
			continue
		}
		if !classes.Has(core.Editor) {
			return core.ClassNotStored(noteName, 1, core.Editor)
		}
		if err := n.SetField(1, d.Value()); err != nil {
			return err
		}
	}
	return d.Err()
}

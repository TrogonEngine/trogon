package document

import "errors"

// CanCopy reports whether the edits of this scene lie in this scene alone. A
// move between scenes or a changed prefab has to be saved first: a copy of
// one side would lose the other one.
func (d *Document) CanCopy() error {
	if len(d.pendingMoves) > 0 || len(d.prefabWrites) > 0 {
		return errors.New("save all first: other files wait for the changes of this scene")
	}
	return nil
}

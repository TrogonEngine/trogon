package document

// EditorUnsaved reports whether d holds unsaved changes that are not an
// agent's: an editor edit, an undo or redo, an external change waiting to
// be merged or relinked references since the last save. An agent's
// doc.save is refused while it does (blueprint §10, "busy, reason
// human_unsaved"), so it never writes the human's work for them.
func (d *Document) EditorUnsaved() (bool, error) {
	if !d.Dirty() {
		return false, nil
	}
	if d.pendingMerge || d.relinked {
		return true, nil
	}
	for i := d.history.cursor; i > 0; i-- {
		rev, err := d.revisionAt(i)
		if err != nil {
			return false, err
		}
		if rev == d.saved {
			return false, nil // every step since the save was an agent's
		}
		s, err := d.at(i - 1)
		if err != nil {
			return false, err
		}
		r, err := d.journal.read(s)
		if err != nil {
			return false, err
		}
		if a := (applied{r, s.offset + 1}); !a.agent() || r.Direction != 0 {
			return true, nil
		}
	}
	// The saved step is not behind the cursor: the editor undid past it.
	return d.saved != 0, nil
}

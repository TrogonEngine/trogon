package document

// Changes counts the steps between the last save and now: what would be lost
// without another save. It says 1 when only the file itself changed, and -1
// when the steps cannot be counted, as after an undo and a new edit.
func (d *Document) Changes() int {
	if !d.Dirty() {
		return 0
	}
	if d.current == d.saved {
		return 1 // a merge or a new link waits to be written
	}
	for i := d.history.cursor; i >= 0; i-- {
		if rev, err := d.revisionAt(i); err != nil {
			return -1
		} else if rev == d.saved {
			return d.history.cursor - i
		}
	}
	for i := d.history.cursor + 1; ; i++ {
		// Undone past the save: as many steps back as were taken.
		if rev, err := d.revisionAt(i); err != nil || rev == 0 {
			return -1
		} else if rev == d.saved {
			return i - d.history.cursor
		}
	}
}

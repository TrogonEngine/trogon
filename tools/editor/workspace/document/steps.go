package document

// A Step is one entry of the undo history of the open documents together.
type Step struct {
	Label string
	// Document names the document that changed. A move between two of them
	// is one step, listed under the one that is undone first.
	Document string
}

// Steps lists what Navigate would undo and redo, in its order and up to
// limit each way: undo has the latest step first, redo the next one. It reads
// the journals and changes nothing.
func Steps(docs []*Document, limit int) (undo, redo []Step, err error) {
	var branch int64
	at := make(map[*Document]int, len(docs))
	for _, d := range docs {
		branch = max(branch, d.lastEdit)
	}
	for _, dir := range []int{-1, 1} {
		for _, d := range docs {
			at[d] = d.history.cursor
		}
		for len(undo) < limit && dir < 0 || len(redo) < limit && dir > 0 {
			var chosen *Document
			var r record
			for _, d := range docs {
				i := at[d]
				if dir < 0 {
					i--
				} else if d.branch < branch || i >= d.redoEnd {
					continue
				}
				if i < 0 || i >= d.history.count {
					continue
				}
				h, err := d.at(i)
				if err != nil {
					return nil, nil, err
				}
				next, err := d.journal.read(h)
				if err != nil {
					return nil, nil, err
				}
				if chosen == nil || dir < 0 && next.Order > r.Order || dir > 0 && next.Order < r.Order {
					chosen, r = d, next
				}
			}
			if chosen == nil {
				break
			}
			at[chosen] += dir
			if r.Peer != "" {
				for _, d := range docs {
					if d.w.Name() == r.Peer {
						at[d] += dir
					}
				}
			}
			step := Step{Label: r.Label, Document: chosen.w.Name()}
			if dir < 0 {
				undo = append(undo, step)
			} else {
				redo = append(redo, step)
			}
		}
	}
	return undo, redo, nil
}

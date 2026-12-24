package document

import (
	"errors"
	"fmt"
	"time"
)

// Keep journal offsets in the existing bounded pages. Only the adjacent
// record of each open document is needed to merge their histories.
type commitClock struct{ last int64 }

func (d *Document) clock() *commitClock {
	app := d.w.App()
	c, ok := app.Resource[*commitClock]()
	if !ok {
		c = new(commitClock)
		app.SetResource(c)
	}
	return c
}

func (d *Document) nextOrder() int64 {
	c := d.clock()
	c.last = max(time.Now().UnixNano(), c.last+1)
	return c.last
}

func (d *Document) observeOrder(r record) {
	if r.Direction == 0 {
		d.lastEdit = r.Order
	}
	d.branch, d.redoEnd = r.Branch, r.RedoEnd
	if r.Branch == 0 {
		d.redoEnd = d.history.count
	}
	c := d.clock()
	c.last = max(c.last, r.Order, r.Branch)
}

var ErrPaired = errors.New("move requires both room histories")

func (d *Document) adjacent(dir int) (record, error) {
	i := d.history.cursor
	if dir < 0 {
		i--
	}
	h, err := d.at(i)
	if err != nil {
		return record{}, err
	}
	return d.journal.read(h)
}

// Navigate merges scene undo in commit order regardless of the active tab.
// A new human edit cuts off redo in every other document, including after
// reopening the workspace. An older journal without order uses tab order.
func Navigate(docs []*Document, redo bool) error {
	return NavigateChecked(docs, redo, nil)
}

// NavigateChecked lets the game validate a proposed manifest before the
// journal cursor or any live document changes.
func NavigateChecked(docs []*Document, redo bool, check func(*Document, string, []byte) error) error {
	dir := -1
	if redo {
		dir = 1
	}
	var branch int64
	for _, d := range docs {
		branch = max(branch, d.lastEdit)
	}
	var chosen *Document
	var r record
	for _, d := range docs {
		if redo && (d.branch < branch || d.history.cursor >= d.redoEnd) {
			continue
		}
		if !redo && d.history.cursor == 0 || redo && d.history.cursor == d.history.count {
			continue
		}
		next, err := d.adjacent(dir)
		if err != nil {
			return err
		}
		if chosen == nil || !redo && next.Order > r.Order || redo && next.Order < r.Order {
			chosen, r = d, next
		}
	}
	if chosen == nil {
		return ErrHistory
	}
	if r.Peer == "" {
		if change := r.Opaque; change != nil && check != nil {
			payload := change.Before
			if redo {
				payload = change.After
			}
			if err := check(chosen, change.Component, payload); err != nil {
				return err
			}
		}
		chosen.startBranch(branch)
		return chosen.navigate(dir)
	}
	for _, peer := range docs {
		if peer.w.Name() != r.Peer {
			continue
		}
		other, err := peer.adjacent(dir)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrPaired, err)
		}
		if other.Order != r.Order || other.Peer != chosen.w.Name() || other.Remove == r.Remove || redo && (peer.branch < branch || peer.history.cursor >= peer.redoEnd) {
			return ErrPaired
		}
		return transfer(chosen, peer, r, other, dir, branch)
	}
	return fmt.Errorf("%w: open %s", ErrPaired, r.Peer)
}

func (d *Document) startBranch(branch int64) {
	if d.branch < branch {
		d.redoEnd = d.history.cursor
		d.branch = branch
	}
}

// A move stores the original payload on each side. Undo may need a
// different parent and local transform than the destination used.
func transfer(a, b *Document, ra, rb record, dir int, branch int64) error {
	if dir < 0 {
		ra.Remove = !ra.Remove
		rb.Remove = !rb.Remove
	}
	if ra.Remove {
		a, b = b, a
		ra, rb = rb, ra
	}
	if a == b || ra.Remove || !rb.Remove || len(ra.Entities) == 0 || len(rb.Entities) == 0 {
		return ErrPaired
	}
	ra.Direction, rb.Direction = dir, dir
	target := func(d *Document) (uint64, error) {
		if dir == 0 {
			return uint64(d.journal.end) + 1, nil
		}
		return d.revisionAt(d.history.cursor + dir)
	}
	ta, err := target(a)
	if err != nil {
		return err
	}
	tb, err := target(b)
	if err != nil {
		return err
	}
	// Instantiate first. A malformed payload or duplicate never removes
	// the source. applyEntities validates all removals before touching them.
	if err := a.applyEntities(ra); err != nil {
		return err
	}
	if err := b.applyEntities(rb); err != nil {
		ra.Remove = true
		return errors.Join(err, a.applyEntities(ra))
	}
	a.current, b.current = ta, tb
	a.startBranch(branch)
	b.startBranch(branch)
	// Even on a disk failure both in-memory journals must advance together.
	return errors.Join(a.appendRecord(ra), b.appendRecord(rb))
}

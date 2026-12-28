package document

import (
	"bufio"
	"bytes"
	"io"
)

// Keep at most 64 KiB of undo offsets per document. Values live only in
// the journal. The byte offset uniquely identifies a revision across forks.
const historyBytes = 64 << 10

type step struct{ offset, size int64 }
type history struct {
	page                 [historyBytes / 16]step
	first, cursor, count int
}

// push is advance for the newest record. The page follows new steps, so that
// a long session does not read the journal again to undo the latest ones.
func (h *history) push(dir int, s step) error {
	if half := len(h.page) / 2; dir == 0 && h.cursor == h.first+len(h.page) {
		copy(h.page[:half], h.page[half:])
		h.first += half
	}
	return h.advance(dir, s)
}

func (h *history) advance(dir int, s step) error {
	switch dir {
	case 0:
		if h.cursor >= h.first && h.cursor < h.first+len(h.page) {
			h.page[h.cursor-h.first] = s
		}
		h.cursor++
		h.count = h.cursor
	case -1:
		if h.cursor == 0 {
			return ErrHistory
		}
		h.cursor--
	case 1:
		if h.cursor >= h.count {
			return ErrHistory
		}
		h.cursor++
	default:
		return ErrHistory
	}
	return nil
}

// Rebuild only the requested page, including branch replacements, from
// the append-only log. A failed disk write may leave a tail still in RAM.
func (d *Document) at(i int) (step, error) {
	h := &d.history
	if i < 0 || i >= h.count {
		return step{}, ErrHistory
	}
	if i < h.first || i >= h.first+len(h.page) {
		j := &d.journal
		tmp := history{first: max(0, i-len(h.page)/2)}
		var readers []io.Reader
		synced, lines := j.snapshot()
		if synced > 0 {
			f, err := j.openLog()
			if err != nil {
				return step{}, err
			}
			defer f.Close()
			readers = append(readers, io.LimitReader(f, synced))
		}
		for _, b := range lines {
			readers = append(readers, bytes.NewReader(b))
		}
		rd := bufio.NewReader(io.MultiReader(readers...))
		var offset int64
		for n := 0; n < j.count; n++ {
			line, err := rd.ReadBytes('\n')
			if err != nil {
				return step{}, err
			}
			size := int64(len(line))
			if n >= j.barrier {
				r, err := decodeAt(line, offset)
				j.decoded++
				if err != nil {
					return step{}, err
				}
				if err := tmp.advance(r.Direction, step{offset, size}); err != nil {
					return step{}, err
				}
			}
			offset += size
		}
		if tmp.cursor != h.cursor || tmp.count != h.count || offset != j.end {
			return step{}, ErrHistory
		}
		*h = tmp
	}
	return h.page[i-h.first], nil
}
func (d *Document) revisionAt(cursor int) (uint64, error) {
	if cursor == 0 {
		return 0, nil
	}
	s, err := d.at(cursor - 1)
	if err != nil {
		return 0, err
	}
	return uint64(s.offset) + 1, nil
}

package document

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"time"
)

// A checkpoint is what the records up to a save leave in memory. The save
// marker holds it, so opening a document reads only the records after the last
// save, however long it was worked on. Undo still reads the older ones.
type checkpoint struct {
	Cursor, Count    int
	First            int    // the first step of Steps
	Steps            []byte // varints: offset from the step before, and size
	LastEdit, Branch int64
	RedoEnd          int
	Crossings        map[int64]int `json:",omitempty"`
	Requests         []liveRequest `json:",omitempty"`
}

type liveRequest struct {
	requestKey
	Expires, Offset, Size int64
}

var errCheckpoint = errors.New("invalid save marker")

// checkpoint is taken on the document thread, with the journal position it
// belongs to.
func (d *Document) checkpoint() *checkpoint {
	c := &checkpoint{Requests: d.journal.liveRequests()}
	h := &d.history
	if h.count == 0 {
		return c // new, or nothing to undo since a merge
	}
	c.Cursor, c.Count, c.First = h.cursor, h.count, h.first
	c.LastEdit, c.Branch, c.RedoEnd = d.lastEdit, d.branch, d.redoEnd
	c.Crossings = maps.Clone(d.crossings)
	var last int64
	for i := h.first; i < min(h.count, h.first+len(h.page)); i++ {
		s := h.page[i-h.first]
		c.Steps = binary.AppendVarint(c.Steps, s.offset-last)
		c.Steps = binary.AppendVarint(c.Steps, s.size)
		last = s.offset
	}
	return c
}

func (j *journal) liveRequests() []liveRequest {
	var out []liveRequest
	now := time.Now().UnixMilli()
	for key, r := range j.requests {
		if r.expires > now {
			out = append(out, liveRequest{key, r.expires, r.step.offset, r.step.size})
		}
	}
	return out
}

// resume takes the document to the last save without reading its records. Each
// is checked when it is read, and only the lengths of the files are now.
func (d *Document) resume(m marker) error {
	j, c, h := &d.journal, m.State, &d.history
	var start int64
	for _, s := range m.Segments {
		info, err := os.Stat(j.path + partSuffix(start))
		if err != nil {
			return err
		}
		if info.Size() != s.End-start {
			return fmt.Errorf("journal segment ending at record %d: %w", s.Count, ErrExternal)
		}
		start = s.End
	}
	inside := func(s step) bool { return s.offset >= 0 && s.size > 0 && s.offset <= start-s.size }
	if c.Cursor < 0 || c.Cursor > c.Count || c.Count > m.Count || len(m.Segments) == 0 && m.Count != 0 || c.First < 0 || c.First > c.Count || len(c.Requests) > maxRequests {
		return errCheckpoint
	}
	h.first, h.cursor, h.count = c.First, c.Cursor, c.Count
	data := c.Steps
	var last int64
	for i := range min(c.Count-c.First, len(h.page)) {
		offset, n := binary.Varint(data)
		if n <= 0 {
			return errCheckpoint
		}
		size, k := binary.Varint(data[n:])
		s := step{last + offset, size}
		if k <= 0 || !inside(s) {
			return errCheckpoint
		}
		h.page[i], last, data = s, s.offset, data[n+k:]
	}
	if len(data) != 0 {
		return errCheckpoint
	}
	now := time.Now().UnixMilli()
	for _, r := range c.Requests {
		s := step{r.Offset, r.Size}
		if !r.valid() || !inside(s) {
			return errCheckpoint
		}
		if r.Expires > now {
			j.remember(&receipt{requestKey: r.requestKey, Expires: r.Expires}, s)
		}
	}
	j.count, j.end, j.synced = m.Count, start, start
	d.lastEdit, d.branch, d.redoEnd, d.crossings = c.LastEdit, c.Branch, c.RedoEnd, c.Crossings
	clock := d.clock()
	clock.last = max(clock.last, c.LastEdit, c.Branch)
	var err error
	d.saved, err = d.revisionAt(h.cursor)
	return err
}

// openTail opens the records after the last save. There may be none.
func (j *journal) openTail() (io.ReadCloser, error) {
	f, err := os.Open(j.path + partSuffix(j.tail()))
	if errors.Is(err, os.ErrNotExist) {
		return io.NopCloser(strings.NewReader("")), nil
	}
	return f, err
}

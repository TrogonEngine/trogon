package document

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Records are immutable, checksummed lines. Only offsets and unsynced
// writes stay in RAM. Undo reads the original batch from disk.
type journal struct {
	// ioMu serializes explicit barriers and the background writer. mu
	// protects the pending prefix and its status, never filesystem calls.
	ioMu, mu sync.Mutex
	stop     chan struct{}
	since    time.Time
	failure  error
	write    func(*os.File, []byte) (int, error)
	path     string
	barrier  int
	count    int
	synced   int64
	end      int64
	pending  [][]byte
	segments []segment
	preimage []byte
	requests map[requestKey]requestIndex // app thread only
	decoded  int                         // records read by scanning, for the tests
	// sealed holds the records from sealEnd on in memory while a save
	// that seals the active file there is in flight: they belong to the
	// file that save starts, which exists only once it is accepted.
	sealed  bool
	sealEnd int64
}
type record struct {
	// Position binds the checksummed payload to its one-based absolute
	// byte position across sealed segments. Zero identifies legacy lines.
	Position  int64          `json:",omitempty"`
	Request   *receipt       `json:",omitempty"`
	Promotion *promotionEdit `json:",omitempty"`
	Opaque    *opaqueEdit    `json:",omitempty"`
	Parents   []parentChange `json:",omitempty"`
	Order     int64          `json:",omitempty"`
	Peer      string         `json:",omitempty"`
	// Pair is what a room move wrote to the journal of the other room. The
	// two files reach the disk apart, so each can restore the other.
	Pair     *record       `json:",omitempty"`
	Branch   int64         `json:",omitempty"`
	RedoEnd  int           `json:",omitempty"`
	Lights   []lightRecord `json:",omitempty"`
	Entities []byte        `json:",omitempty"`
	// Replaced holds the entities a step took out when it added Entities:
	// applying the record swaps one set for the other. Either may be
	// empty. Changes then holds the same step's writes to the fields of
	// other entities, and Remove turns the whole record around.
	Replaced []byte `json:",omitempty"`
	Remove   bool   `json:",omitempty"`
	// Links records, on the side a move removes entities from, the scene
	// they went to, so references left behind stay qualified on replay.
	Links     map[uuid.UUID]uuid.UUID `json:",omitempty"`
	Label     string
	Direction int
	Changes   []write

	// Reverts lists the Positions of the records this one takes back, out
	// of history order (see author.go). By names who asked: "editor" or an
	// agent ID. Redo marks the editor's redo of such a revert.
	Reverts []int64 `json:",omitempty"`
	By      string  `json:",omitempty"`
	Redo    bool    `json:",omitempty"`
}

// structural reports a step that adds or takes out whole entities.
func (r *record) structural() bool { return len(r.Entities) > 0 || len(r.Replaced) > 0 }

type write struct {
	// A value alone cannot distinguish an omitted default from an explicit one.
	Omitted bool `json:",omitempty"`
	// Whether a field of a prefab instance was an override of the scene
	// before the write and is one after it. The value cannot tell: an
	// override may equal what the prefab holds.
	LocalBefore   bool   `json:",omitempty"`
	LocalAfter    bool   `json:",omitempty"`
	Version       uint32 `json:",omitempty"`
	Ref           core.FieldRef
	Before, After []byte
	Elements      *arrayPatch `json:",omitempty"`
}
type envelope struct {
	Size int `json:",omitempty"`
	Hash [32]byte
	Data json.RawMessage
}
type marker struct {
	Segments []segment `json:",omitempty"`
	Base     [32]byte
	Count    int
	Barrier  int
	State    *checkpoint `json:",omitempty"`
}

func (d *Document) recordFields(label string, dir int, parents []parentChange) error {
	return d.appendFields(record{Label: label, Direction: dir, Parents: parents})
}

func (d *Document) appendFields(r record) error {
	types := d.w.App().Schemas()
	last := make(map[core.FieldRef]int) // the latest write of each instance field
	for _, c := range d.changes {
		s, _ := types.Component(c.Field.Component)
		w := journalWrite(s.Version, c)
		if original := d.sourceComponent(c.Field.Entity, s.Name); original != nil {
			w.Omitted = !hasSourceField(original, c.Field.Field)
		}
		if d.IsInstance(c.Field.Entity) {
			base, _ := d.baseField(c.Field)
			if i, again := last[c.Field]; again {
				r.Changes[i].LocalAfter = c.Before != base
				w.LocalBefore = c.Before != base
			} else {
				w.LocalBefore = d.before[c.Field]
			}
			w.LocalAfter = d.overridden(c.Field, base, c.After)
			last[c.Field] = len(r.Changes)
		}
		r.Changes = append(r.Changes, w)
	}
	d.changes = nil
	return d.appendRecord(r)
}
func (d *Document) appendRecord(r record) error {
	if r.Direction == 0 {
		if r.Request != nil {
			r.Request.Revision = d.Revision()
		}
		if r.Order == 0 {
			r.Order = d.nextOrder()
		}
		r.Branch, r.RedoEnd = r.Order, d.history.cursor+1
	} else {
		r.Request = nil // Navigation never issues a second receipt.
		r.Branch, r.RedoEnd = d.branch, d.redoEnd
	}
	r.Position = d.journal.end + 1
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	line, err := json.Marshal(envelope{Size: len(data), Hash: sha256.Sum256(data), Data: data})
	if err != nil {
		return err
	}
	j := &d.journal
	line = append(line, '\n')
	s := step{j.end, int64(len(line))}
	if err := d.history.push(r.Direction, s); err != nil {
		return err
	}
	j.remember(r.Request, s)
	d.observeOrder(r)
	d.trackMove(r)
	j.count++
	j.end += int64(len(line))
	j.mu.Lock()
	if len(j.pending) == 0 {
		j.since = time.Now()
	}
	j.pending = append(j.pending, line)
	async := j.stop != nil
	j.mu.Unlock()
	if async {
		return nil
	}
	return j.flush()
}

// StartJournalWriter opts a document into 100 ms group commits. A nil
// group keeps per-record durability. Save, Close and RetryJournal always
// wait for pending edits, regardless of mode.
func (d *Document) StartJournalWriter(group *core.TaskGroup) error {
	if group == nil {
		return nil
	}
	j := &d.journal
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.stop != nil {
		return errors.New("journal writer already running")
	}
	stop := make(chan struct{})
	err := group.Go("document journal", func(ctx context.Context) error {
		defer func() {
			j.mu.Lock()
			j.stop = nil
			j.mu.Unlock()
		}()
		timer := time.NewTicker(100 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return j.flush()
			case <-stop:
				return nil
			case <-timer.C:
				if err := j.flush(); err != nil {
					timer.Reset(time.Second)
				} else {
					timer.Reset(100 * time.Millisecond)
				}
			}
		}
	})
	if err == nil {
		j.stop = stop
	}
	return err
}

// JournalStatus describes the durable prefix and any delayed tail.
// The editor reads it on the document thread.
func (d *Document) JournalStatus() (records int, delayed bool, failure error) {
	j := &d.journal
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.count - len(j.pending), len(j.pending) > 0 && time.Since(j.since) >= time.Second, j.failure
}

func (j *journal) snapshot() (int64, [][]byte) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.synced, j.pending
}

// unsealed is the part of the pending records a flush may write now.
func (j *journal) unsealed() (int64, [][]byte) {
	j.mu.Lock()
	defer j.mu.Unlock()
	lines := j.pending
	if j.sealed {
		n, end := 0, j.synced
		for n < len(lines) && end+int64(len(lines[n])) <= j.sealEnd {
			end += int64(len(lines[n]))
			n++
		}
		lines = lines[:n]
	}
	return j.synced, lines
}

// seal holds back the records appended from now on until unseal.
func (j *journal) seal() {
	j.mu.Lock()
	j.sealed, j.sealEnd = true, j.end
	j.mu.Unlock()
}

// unseal releases the held records, after a failed save or, through
// rotate, together with the segment table of an accepted one.
func (j *journal) unseal() {
	j.ioMu.Lock()
	j.mu.Lock()
	j.sealed = false
	j.mu.Unlock()
	j.ioMu.Unlock()
}

func (j *journal) flush() error {
	j.ioMu.Lock()
	defer j.ioMu.Unlock()
	start, lines := j.unsealed()
	if len(lines) == 0 {
		return nil
	}
	// Appends can run while this immutable prefix is being written.
	end, err := j.writeLines(start, lines)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.failure = err
	if err == nil {
		j.synced = end
		j.pending = j.pending[len(lines):]
		if len(j.pending) == 0 {
			j.pending = nil
		}
	}
	return err
}

func (j *journal) writeLines(start int64, lines [][]byte) (int64, error) {
	if err := j.persistBase(); err != nil {
		return start, err
	}
	path, local := j.locate(start)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return start, err
	}
	defer f.Close()

	if _, err = f.Seek(local, io.SeekStart); err != nil {
		return start, err
	}
	write := j.write
	if write == nil {
		write = (*os.File).Write
	}
	for _, b := range lines {
		n, err := write(f, b)
		if err != nil {
			return start, err
		}
		if n != len(b) {
			return start, io.ErrShortWrite
		}
		start += int64(n)
	}
	if err = f.Sync(); err != nil {
		return start, err
	}
	return start, nil
}

func (d *Document) markSaved() error {
	j := &d.journal
	m, err := d.journalPosition().marker(d.base, 0)
	if err != nil {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err = core.WriteFileAtomic(j.path+".base", b); err == nil {
		j.rotate(m)
	}
	return err
}

func decodeAt(line []byte, offset int64) (record, error) {
	var e envelope
	if err := json.Unmarshal(line, &e); err != nil {
		return record{}, err
	}
	if sha256.Sum256(e.Data) != e.Hash {
		return record{}, errors.New("journal checksum mismatch")
	}
	var r record
	if err := json.Unmarshal(e.Data, &r); err != nil {
		return record{}, err
	}
	if r.Position != 0 || e.Size != 0 {
		if e.Size != len(e.Data) {
			return record{}, errors.New("journal payload size mismatch")
		}
		if r.Position != offset+1 {
			return record{}, fmt.Errorf("journal position %d, expected %d", r.Position, offset+1)
		}
	}
	return r, nil
}

func (j *journal) read(s step) (record, error) {
	off, lines := j.snapshot()
	if s.offset >= off {
		for _, b := range lines {
			if off == s.offset {
				return decodeAt(b, s.offset)
			}
			off += int64(len(b))
		}
		return record{}, ErrHistory
	}
	path, local := j.locate(s.offset)
	f, err := os.Open(path)
	if err != nil {
		return record{}, err
	}
	defer f.Close()
	line := make([]byte, s.size)
	if _, err := f.ReadAt(line, local); err != nil {
		return record{}, err
	}
	return decodeAt(line, s.offset)
}

func (d *Document) readJournal(recovery Recovery) error {
	j := &d.journal
	if err := os.MkdirAll(filepath.Dir(j.path), 0700); err != nil {
		return err
	}
	b, err := os.ReadFile(j.path + ".base")
	if errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(j.path); !errors.Is(err, os.ErrNotExist) {
			return ErrRecovery
		}
		return d.markSaved()
	}
	if err != nil {
		return err
	}
	var m marker
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if err := m.validate(); err != nil {
		return err
	}
	j.segments = m.Segments
	j.barrier = m.Barrier
	var f io.ReadCloser
	if m.State != nil {
		if err := d.resume(m); err != nil {
			return err
		}
		f, err = j.openTail()
	} else {
		f, err = j.openLog()
		if errors.Is(err, os.ErrNotExist) && m.Count == 0 {
			return d.markSaved()
		}
	}
	if err != nil {
		return err
	}
	defer f.Close()
	last, err := j.cursor()
	if err != nil {
		return err
	}
	if last.Record > m.Count && last.Base == d.base && !recovery.Replay && !recovery.Safe {
		return fmt.Errorf("previous replay stopped at record %d, use -recover-safe to recover through %d: %w", last.Record, last.Record-1, ErrRecovery)
	}
	var quarantine string
	rd := bufio.NewReader(f)
	for {
		line, err := rd.ReadBytes('\n')
		if err == io.EOF && len(line) == 0 {
			break
		}
		if err == io.EOF && j.count >= m.Count && m.Base == d.base {
			if !recovery.Safe {
				return fmt.Errorf("incomplete journal tail, use -recover-safe: %w", ErrRecovery)
			}
			quarantine = "Incomplete write"
			break
		}
		if err != nil {
			return fmt.Errorf("journal record %d: %w", j.count+1, err)
		}
		i := j.count
		if i >= m.Count {
			if m.Base != d.base {
				return ErrExternal
			}
			if !recovery.Replay && !recovery.Safe {
				return ErrRecovery
			}
		}
		if recovery.Safe && last.Base == d.base && i >= m.Count && last.Record == i+1 {
			if last.Offset != j.end {
				return ErrExternal
			}
			quarantine = "Interrupted replay"
			break
		}
		r, err := decodeAt(line, j.end)
		j.decoded++
		if err == nil && r.Request != nil {
			err = j.restoreRequest(r, step{j.end, int64(len(line))})
		}
		if err != nil {
			if recovery.Safe && i >= m.Count {
				quarantine = "Invalid checksum or record"
				break
			}
			return fmt.Errorf("journal record %d: %w", i+1, err)
		}
		// External changes fence undo, but never invalidate a receipt.
		if i < j.barrier {
			j.count++
			j.end += int64(len(line))
			j.synced = j.end
			continue
		}
		if i >= m.Count {
			var cmd []core.Command
			var local map[core.FieldRef]bool
			if r.Promotion == nil && r.Opaque == nil && !r.structural() && len(r.Lights) == 0 {
				cmd, local, err = d.commands(r, false)
				if err != nil {
					return fmt.Errorf("journal record %d: %w", i+1, err)
				}
			}
			if err := d.checkpointReplay(); err != nil {
				return err
			}
			if recovery.beforeApply != nil {
				recovery.beforeApply(i + 1)
			}
			if r.Promotion != nil {
				if err := d.applyPromotion(r.Promotion, r.Direction < 0); err != nil {
					return err
				}
			} else if r.Opaque != nil {
				if err := d.applyOpaque(r.Opaque); err != nil {
					return err
				}
			} else if len(r.Lights) > 0 {
				if err := d.applyLights(r); err != nil {
					return err
				}
			} else if r.structural() {
				if err := d.applyEntities(r); err != nil {
					return err
				}
			} else {
				if err := d.restoring(local, func() error { return d.applyFields(r.Label, cmd, r.Parents) }); err != nil {
					return err
				}
				d.restoreOmissions(r.Changes)
			}
		}
		if err := d.history.push(r.Direction, step{j.end, int64(len(line))}); err != nil {
			return err
		}
		d.observeOrder(r)
		if i >= m.Count {
			d.trackMove(r)
			// Only an interrupted command belongs in the replay cursor.
			// A later torn line or bad checksum must not cause safe mode
			// to quarantine the last successfully applied command.
			if err := os.Remove(j.path + ".cursor"); err != nil {
				return err
			}
		}
		j.count++
		j.end += int64(len(line))
		j.synced = j.end
		if j.count == m.Count {
			d.saved, err = d.revisionAt(d.history.cursor)
			if err != nil {
				return err
			}
		}
	}
	d.current, err = d.revisionAt(d.history.cursor)
	if err != nil {
		return err
	}
	if m.Count > j.count {
		return errors.New("journal shorter than save marker")
	}
	if m.Base != d.base {
		// No unsaved tail. Keep the old history as a barrier when the file
		// changed while closed, so undo cannot write over external work.
		d.history = history{}
		d.lastEdit, d.branch, d.redoEnd = 0, 0, 0
		d.current, d.saved = 0, 0
		j.barrier = j.count
		return d.markSaved()
	}
	if quarantine != "" {
		if err := f.Close(); err != nil {
			return err
		}
		if err := d.quarantine(quarantine); err != nil {
			return err
		}
	}
	if recovery.Safe || recovery.Replay {
		if err := os.Remove(j.path + ".cursor"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// RetryJournal drains a failed write without saving the scene or moving
// the undo cursor. Pending records remain available if the retry fails.
func (d *Document) RetryJournal() error { return d.journal.flush() }
func (d *Document) PendingJournal() int { _, lines := d.journal.snapshot(); return len(lines) }

package document

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Keep one immutable preimage for the active journal tail. It must reach
// disk before any record referencing it, including after segment rotation.
// Only the journal I/O thread touches preimage while the writer runs.
func (j *journal) persistBase() error {
	if j.preimage == nil {
		return nil
	}
	if err := core.WriteFileAtomic(j.path+".snapshot", j.preimage); err != nil {
		return err
	}
	j.preimage = nil
	return nil
}

// A changed checkout is never the input to replay. If an unsaved tail
// exists, restore its exact base in the edit world and defer publication
// to the same three-way merge used by a live document.
func replayBase(path string, disk []byte, recovery Recovery) ([]byte, bool, error) {
	if recovery.From != "" {
		return disk, false, nil
	}
	raw, err := os.ReadFile(path + ".base")
	if errors.Is(err, os.ErrNotExist) {
		return disk, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var m marker
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, false, err
	}
	if err := m.validate(); err != nil {
		return nil, false, err
	}
	if m.Base == sha256.Sum256(disk) {
		return disk, false, nil
	}
	if len(m.Segments) == 0 && m.Count != 0 {
		// Legacy unsegmented saves have no separately identifiable tail.
		return disk, false, nil
	}
	var offset int64
	if n := len(m.Segments); n != 0 {
		offset = m.Segments[n-1].End
	}
	info, err := os.Stat(path + partSuffix(offset))
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Size() == 0 {
		return disk, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !recovery.Replay && !recovery.Safe {
		return nil, false, fmt.Errorf("%w: %w", ErrExternal, ErrRecovery)
	}
	original, err := os.ReadFile(path + ".snapshot")
	if err != nil {
		return nil, false, fmt.Errorf("%w: missing journal base: %w", ErrExternal, err)
	}
	if sha256.Sum256(original) != m.Base {
		return nil, false, fmt.Errorf("%w: journal base checksum mismatch", ErrExternal)
	}
	return original, true, nil
}

// finishSave completes a Save All that ended after replacing this scene
// but before its save marker: the scene on disk then holds exactly the
// replayed edits. Merging it as an external change would take the
// document's own publication for someone else's, losing whatever the
// edits removed and the undo history. Any other disk change stays
// pending for the three-way merge.
func (d *Document) finishSave(disk []byte) error {
	// Do not advance the journal marker past an unpublished prefab.
	if len(d.prefabWrites) > 0 {
		return nil
	}
	ours, err := d.Snapshot()
	if err != nil || !bytes.Equal(ours, disk) {
		return err
	}
	if err := d.journal.flush(); err != nil {
		return err
	}
	write, next, err := d.markerWrite(sha256.Sum256(disk), false)
	if err != nil {
		return err
	}
	if err := write.publish(); err != nil {
		return err
	}
	d.accept(next, disk, nil)
	return nil
}

// PendingMerge reports an isolated replay awaiting a checked save.
func (d *Document) PendingMerge() bool { return d.pendingMerge }

// Save publishes changed sources before their owning scene. If the process
// stops between renames, expansion must start with the pre-save sources,
// even for an undo or several promotions to the same source. Only rewind
// in memory when the disk matches the complete tail's exact result. The
// regular replay still checks every transition and regenerates each edit.
func (d *Document) restorePrefabBases() error {
	raw, err := os.ReadFile(d.journal.path + ".base")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var m marker
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if err := m.validate(); err != nil {
		return err
	}
	if m.Base != d.base || len(m.Segments) == 0 && m.Count != 0 {
		return nil
	}
	var pos int64
	if n := len(m.Segments); n > 0 {
		pos = m.Segments[n-1].End
	}
	file, err := os.Open(d.journal.path + partSuffix(pos))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	rd := bufio.NewReader(file)
	pending := map[uuid.UUID]sceneWrite{}
	for {
		line, err := rd.ReadBytes('\n')
		if err == io.EOF && len(line) == 0 {
			break
		}
		if err != nil {
			return nil
		} // readJournal diagnoses torn or damaged tails
		r, err := decodeAt(line, pos)
		if err != nil {
			return nil
		}
		pos += int64(len(line))
		c := r.Promotion
		if c == nil {
			continue
		}
		before, after := c.Before, c.After
		if r.Direction < 0 {
			before, after = after, before
		}
		w, ok := pending[c.Source]
		if !ok {
			w.before = before
		} else if !bytes.Equal(w.after, before) {
			return ErrExternal
		}
		w.after = after
		pending[c.Source] = w
	}
	rewound := map[uuid.UUID]sceneWrite{}
	for id, edit := range pending {
		disk, err := d.files.file(id)
		if err != nil {
			return err
		}
		if bytes.Equal(disk.after, edit.before) {
			continue
		}
		if !bytes.Equal(disk.before, edit.after) || !bytes.Equal(disk.before, disk.after) {
			return ErrExternal
		}
		disk.after = edit.before
		rewound[id] = disk
		if d.prefabWrites == nil {
			d.prefabWrites = map[uuid.UUID]sceneWrite{}
		}
		d.files.assets[id] = disk
		d.prefabWrites[id] = disk
	}
	// Scenes opened before this one hold the published sources. They go back
	// too, and the replay brings all of them forward again.
	return d.showSources(rewound)
}

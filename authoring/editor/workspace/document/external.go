package document

import (
	"bytes"
	"crypto/sha256"

	"errors"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core"
)

// Source is an immutable snapshot for a background file monitor.
type Source struct {
	Path string
	Base [32]byte
}

func (d *Document) Source() Source { return Source{d.path, d.base} }

func (d *Document) accept(m marker, data []byte, r *replacement) {
	d.acceptSave(m, data, r, d.current)
	d.relinked = false
	d.pendingMoves = nil
}

// acceptSave marks revision as saved: the current one unless edits were
// made while a SavePlan wrote.
func (d *Document) acceptSave(m marker, data []byte, r *replacement, revision uint64) {
	d.journal.rotate(m)
	if data != nil {
		d.baseData = data
		d.journal.ioMu.Lock()
		d.journal.preimage = data
		d.journal.ioMu.Unlock()
		d.pendingMerge = false
	}
	d.saved, d.base = revision, m.Base
	if r != nil {
		if err := d.w.Commands().ReplaceDocument(func(rev uint64) { d.install(r, rev); d.saved = 0 }); err != nil {
			panic(err)
		}
	}
}

// InspectExternal reloads a clean document whose scene, or a prefab in it,
// changed on disk. In a dirty one it previews the conflicts of the scene, and
// returns [ErrExternal] if only a prefab changed. It never publishes a scene.
// The caller must still use Save to commit local work, even when there are no
// overlapping changes.
func (d *Document) InspectExternal(digest [32]byte) error {
	if digest == d.base {
		if err := d.CheckPrefabs(); !errors.Is(err, ErrExternal) || d.Dirty() {
			return err
		}
	}
	dir := filepath.Dir(d.path)
	if err := checkout.Check(dir, true); err != nil {
		return err
	}
	disk, err := os.ReadFile(d.path)
	if err != nil {
		return err
	}
	if sha256.Sum256(disk) != digest {
		return ErrExternal
	}
	if err := merge.CheckMarkers(disk); err != nil {
		return err
	}
	if d.Dirty() {
		ours, err := d.Snapshot()
		if err != nil {
			return err
		}
		_, _, err = d.reconcile(ours, disk, Resolution{})
		return err
	}
	if len(d.pendingMoves) > 0 {
		return ErrPaired
	}
	_, r, err := d.prepareExternal(disk)
	if err != nil {
		return err
	}
	j := &d.journal
	if err := j.flush(); err != nil {
		return err
	}
	write, next, err := d.markerWrite(digest, true)
	if err != nil {
		return err
	}
	err = core.WriteFileAtomicChecked(write.path, write.after, func() error {
		if err := checkout.Check(dir, true); err != nil {
			return err
		}
		for _, w := range []sceneWrite{write, {path: d.path, before: disk}} {
			data, err := os.ReadFile(w.path)
			if errors.Is(err, os.ErrNotExist) || err == nil && !bytes.Equal(data, w.before) {
				return ErrExternal
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.accept(next, disk, r)
	return nil
}

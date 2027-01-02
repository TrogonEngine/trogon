package document

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core"
)

// Recovery controls replay of edits after the last successful save.
type Recovery struct {
	From        string // Prior project-relative name of a moved scene.
	Replay      bool
	Safe        bool
	beforeApply func(int)
}

type cursor struct {
	Base   [32]byte
	Record int // One-based to match the console.
	Offset int64
}

func (j *journal) cursor() (cursor, error) {
	b, err := os.ReadFile(j.path + ".cursor")
	if errors.Is(err, os.ErrNotExist) {
		return cursor{}, nil
	}
	if err != nil {
		return cursor{}, err
	}
	var c cursor
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if c.Record < 1 || c.Offset < 0 {
		return c, errors.New("invalid replay cursor")
	}
	return c, nil
}
func (d *Document) checkpointReplay() error {
	j := &d.journal
	b, err := json.Marshal(cursor{d.base, j.count + 1, j.end})
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(j.path+".cursor", b)
}

// Archive the original before publishing the verified prefix. Never
// overwrite a saved revision or discard the suspect command and its tail.
func (d *Document) quarantine(reason string) error {
	j := &d.journal
	data, path, err := j.archive(j.end)
	if err != nil {
		return err
	}
	tail := j.tail()
	active := j.path + partSuffix(tail)
	if err := core.WriteFileAtomicChecked(active, data[tail:j.end], func() error {
		b, err := os.ReadFile(active)
		if err != nil {
			return err
		}
		if sha256.Sum256(b) != sha256.Sum256(data[tail:]) {
			return ErrExternal
		}
		return nil
	}); err != nil {
		return err
	}
	d.report = RecoveryNotice{Reason: reason, Record: j.count + 1, Archive: filepath.Base(path)}
	return nil
}

// RecoveryNotice refers to the original log under .engine/journal/archive.
// Keep machine-specific paths and the contents of edits out of the report.
type RecoveryNotice struct {
	Reason, Archive string
	Record          int
}

func (d *Document) RecoveryNotice() RecoveryNotice { return d.report }
func (d *Document) RecoveryReport() string {
	r := d.report
	if r.Record == 0 {
		return ""
	}
	return fmt.Sprintf("%s at record %d. Recovered through %d. Original journal in .engine/journal/archive/%s", r.Reason, r.Record, r.Record-1, r.Archive)
}

func journalPath(root, name string) string {
	return filepath.Join(root, ".engine", "journal", fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(name)))))
}

// importOrphan copies the old journal only for an explicitly located,
// byte-identical scene. The old files remain available after any failure.
func (d *Document) importOrphan(root, name string) error {
	if !filepath.IsLocal(name) || filepath.Ext(name) != ".scene" {
		return errors.New("expected a project-relative old scene path")
	}
	if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("old scene must be absent")
	}
	src, dst := journalPath(root, name), d.journal.path
	b, err := os.ReadFile(src + ".base")
	if err != nil {
		return err
	}
	var m marker
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if m.Base != d.base {
		return ErrExternal
	}
	if err := m.validate(); err != nil {
		return err
	}
	exts := []string{".base", ".cursor", ".snapshot"}
	for _, s := range m.Segments {
		exts = append(exts, partSuffix(s.End))
	}
	exts = append(exts, "")
	for _, ext := range exts {
		if _, err := os.Lstat(dst + ext); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("destination journal already exists: %s", dst)
		}
	}
	if _, err := os.Stat(src); err != nil {
		return err
	}
	// Publish the log last. Roll back our copies on a failed transfer.
	var created []string
	for _, ext := range exts {
		err = copyJournal(src+ext, dst+ext)
		if (ext == ".cursor" || ext == ".snapshot" || len(m.Segments) > 0 && ext == partSuffix(m.Segments[len(m.Segments)-1].End)) && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			for _, path := range created {
				_ = os.Remove(path)
			}
			return err
		}
		created = append(created, dst+ext)
	}
	return nil
}
func copyJournal(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	err = errors.Join(err, out.Close())
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}

// archive preserves the entire log, including the part past keep, before
// removing any active records. Reading verifies the sealed segments.
func (j *journal) archive(keep int64) ([]byte, string, error) {
	log, err := j.openLog()
	if err != nil {
		return nil, "", err
	}
	data, err := io.ReadAll(log)
	err = errors.Join(err, log.Close())
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) <= keep {
		return nil, "", ErrExternal
	}
	dir := filepath.Join(filepath.Dir(j.path), "archive")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.log", sha256.Sum256(data)))
	if err := core.WriteFileAtomic(path, data); err != nil {
		return nil, "", err
	}
	return data, path, nil
}

// DiscardChanges archives unsaved records across a closing workspace without
// touching project files or saved undo history. On success the caller must
// close the documents without editing them again.
func DiscardChanges(docs ...*Document) error {
	// Unlike Save All, discarding cannot complete a room move that was
	// published on one side before a crash. Truncating the remaining tail
	// would drop or duplicate the entity. Keep both histories intact.
	open := make(map[string]*Document, len(docs))
	for _, d := range docs {
		open[d.w.Name()] = d
	}
	for _, d := range docs {
		for order, name := range d.pendingMoves {
			if peer := open[name]; peer == nil || peer.pendingMoves[order] != d.w.Name() {
				return fmt.Errorf("%w: finish saving the move between %s and %s before discarding", ErrPaired, d.w.Name(), name)
			}
		}
	}
	var writes []sceneWrite
	for _, d := range docs {
		if err := d.RetryJournal(); err != nil {
			return err
		}
		j := &d.journal
		tail := j.tail()
		if tail == j.end {
			continue
		}
		if _, _, err := d.markerWrite(d.base, false); err != nil {
			return err
		}
		data, _, err := j.archive(tail)
		if err != nil {
			return err
		}
		if int64(len(data)) != j.end {
			return ErrExternal
		}
		writes = append(writes, sceneWrite{path: j.path + partSuffix(tail), before: data[tail:]})
	}
	// The same checked writes and rollback as a multi-scene save keep
	// both sides of a room move together if publication fails.
	return publishScenes(writes)
}

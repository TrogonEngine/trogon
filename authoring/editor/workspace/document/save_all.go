package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Undo and redo reuse the original order. Crossing the same move twice
// cancels its dependency, including after recovery from the last save.
func (d *Document) trackMove(r record) {
	if r.Peer == "" {
		return
	}
	if d.pendingMoves == nil {
		d.pendingMoves = map[int64]string{}
	}
	if _, ok := d.pendingMoves[r.Order]; ok {
		delete(d.pendingMoves, r.Order)
	} else {
		d.pendingMoves[r.Order] = r.Peer
	}
}

type sceneWrite struct {
	path          string
	before, after []byte
}

func (w sceneWrite) publish() error { return w.publishChecked(nil) }
func (w sceneWrite) publishChecked(guard func(string) error) error {
	return core.WriteProjectFile(w.path, w.after, func() error {
		if err := checkout.Check(filepath.Dir(w.path), false); err != nil {
			return err
		}
		if guard != nil {
			if err := guard(w.path); err != nil {
				return err
			}
		}
		disk, err := os.ReadFile(w.path)
		if errors.Is(err, os.ErrNotExist) || err == nil && !bytes.Equal(disk, w.before) {
			return ErrExternal
		}
		return err
	})
}

// SaveAll preflights every base before replacing anything. Keep the
// previous bytes until both scenes and save markers have been published.
// Rollback never overwrites a concurrent edit. Individual renames are
// atomic, but the filesystem cannot commit multiple files in one rename.
func SaveAll(docs []*Document) error { return saveDocuments(docs, false, nil) }

// Undoing back to the saved value leaves a clean scene but still appends
// records. Seal those on Save All without rewriting the scene bytes.
func saveDocuments(docs []*Document, checkClean bool, decisions map[*Document]Resolution) error {
	p, err := prepareSave(docs, checkClean, decisions, false)
	if err != nil {
		return err
	}
	p.Write() // Finish returns its error
	return p.Finish()
}

// ErrForeground reports that a save prepared with PrepareSave needs the
// document thread after all: a scene changed on disk and needs a merge,
// a Git conflict file lies next to it, or a prefab write or a move
// between rooms is pending. Nothing was published. Save again with
// SaveResolved, which does that work on the caller's goroutine.
var ErrForeground = errors.New("save needs the document thread")

// A SavePlan is one save of a set of documents, split so that the disk
// work leaves the document thread. PrepareSave takes what the save
// writes: each dirty scene's entities and the journal position it seals.
// Write may then run on any goroutine while the documents stay editable.
// Finish, back on the document thread, marks each document saved at the
// revision PrepareSave took: one edited in between stays dirty, and its
// new journal records go to the file that the save started.
type SavePlan struct {
	docs                   []*plannedSave
	decisions              map[*Document]Resolution
	checkClean, background bool
	err                    error
	done                   bool
}

type plannedSave struct {
	d            *Document
	name         string
	dirty        bool
	relinked     bool
	moves        bool
	revision     uint64 // Revision, to tell edits made during the write
	current      uint64 // the history revision the save marks as saved
	base         [32]byte
	ours         []byte // the captured scene, before canonicalScene
	journal      journalPosition
	types        *world.Types
	prefabs      bool // instances or prefab writes: check the sources
	used         map[uuid.UUID]sceneWrite
	pending      []pendingPrefab // prefab writes of the whole project
	prefabWrites map[uuid.UUID]sceneWrite

	// Set by Write.
	saved       bool
	data        []byte
	replacement *replacement
	marker      marker
	sidecar     []byte
}

// PrepareSave starts a save of docs, as SaveResolved without decisions
// would do it, for Write on another goroutine. Call it, and Finish, on
// the document thread. Until Finish the documents may be edited but not
// saved, discarded or closed.
func PrepareSave(docs []*Document) (*SavePlan, error) {
	return prepareSave(docs, false, nil, true)
}

func prepareSave(docs []*Document, checkClean bool, decisions map[*Document]Resolution, background bool) (*SavePlan, error) {
	open := make(map[string]*Document, len(docs))
	for _, d := range docs {
		name := d.w.Name()
		if open[name] != nil {
			return nil, fmt.Errorf("duplicate document %s", name)
		}
		if d.saving {
			return nil, fmt.Errorf("%s: a save is already in progress", name)
		}
		open[name] = d
	}
	p := &SavePlan{decisions: decisions, checkClean: checkClean, background: background}
	for _, d := range docs {
		if d.preview {
			continue
		}
		s := &plannedSave{
			d: d, name: d.w.Name(), dirty: d.Dirty(), relinked: d.relinked, moves: len(d.pendingMoves) > 0,
			revision: d.Revision(), current: d.current, base: d.base, journal: d.journalPosition(),
			// A promotion stays pending after the last instance is gone.
			prefabs: d.files != nil || len(d.prefabWrites) > 0, prefabWrites: maps.Clone(d.prefabWrites),
		}
		if s.dirty {
			var err error
			if s.ours, err = d.captureScene(); err != nil {
				return nil, err
			}
		}
		if s.prefabs {
			s.types = d.w.App().MustResource[*world.Types]()
			s.used, s.pending = d.usedSources(), d.peerPrefabWrites()
		}
		p.docs = append(p.docs, s)
	}
	for _, s := range p.docs {
		s.d.saving = true
		s.d.journal.seal()
	}
	return p, nil
}

// Write does the disk work of the save. It touches no document, except
// for the work of ErrForeground when the plan came from SaveResolved.
func (p *SavePlan) Write() error {
	p.err = p.write()
	return p.err
}

func (p *SavePlan) write() error {
	open := make(map[string]*Document, len(p.docs))
	for _, s := range p.docs {
		open[s.name] = s.d
	}
	var writes, markers []sceneWrite
	companions := map[string][]byte{}
	for _, s := range p.docs {
		path := s.d.path
		sidecar, err := readSidecar(path + merge.GitSidecarSuffix)
		if err != nil {
			return err
		}
		if !p.background {
			if sidecar, err = s.d.retireSidecar(sidecar); err != nil {
				return err
			}
		}
		if sidecar == nil && p.decisions[s.d].git != ([32]byte{}) {
			return ErrExternal
		}
		if sidecar == nil && !p.checkClean && !s.dirty && s.journal.end == s.journal.tail() {
			continue
		}
		if p.background && (sidecar != nil || len(s.prefabWrites) > 0 || s.moves) {
			return ErrForeground
		}
		if err := checkout.Check(filepath.Dir(path), false); err != nil {
			return err
		}
		if s.prefabs {
			files, err := readPrefabFiles(s.d.root, s.types, s.pending)
			if err != nil {
				return err
			}
			if err := checkSources(s.used, files); err != nil {
				return err
			}
			for _, w := range s.prefabWrites {
				if sidecar != nil {
					return ErrExternal
				}
				if err := checkSidecar(w.path+merge.GitSidecarSuffix, nil); err != nil {
					return err
				}
				companions[w.path] = nil
				writes = append(writes, w)
			}
		}
		// Only SaveResolved gets here with moves, on the document thread.
		if s.moves {
			for order, name := range s.d.pendingMoves {
				if err := s.d.checkPaired(open[name], order); err != nil {
					return fmt.Errorf("%w: %s", err, name)
				}
			}
		}
		if err := s.d.journal.flush(); err != nil {
			return err
		}
		var disk []byte
		if sidecar != nil {
			disk, err = readConflictFile(path, merge.MaxGitSceneBytes, false)
		} else {
			disk, err = os.ReadFile(path)
		}
		if errors.Is(err, os.ErrNotExist) || err == nil && sidecar == nil && !s.dirty && sha256.Sum256(disk) != s.base {
			return fmt.Errorf("%s: %w", s.name, ErrExternal)
		}
		if err != nil {
			return err
		}
		if len(s.prefabWrites) > 0 && sha256.Sum256(disk) != s.base {
			return ErrExternal
		}
		base := s.base
		if s.dirty || sidecar != nil {
			if p.background && sha256.Sum256(disk) != s.base {
				return ErrForeground
			}
			ours := s.ours
			if ours == nil {
				// A clean scene with a Git conflict, on the document thread.
				if ours, err = s.d.captureScene(); err != nil {
					return err
				}
			}
			data, err := canonicalScene(ours)
			if err != nil {
				return err
			}
			companions[path] = sidecar
			if sidecar != nil {
				data, s.replacement, err = s.d.resolveGit(data, disk, sidecar, p.decisions[s.d])
				if err != nil {
					return err
				}
			} else if sha256.Sum256(disk) != s.base {
				data, s.replacement, err = s.d.reconcile(data, disk, p.decisions[s.d])
				if err != nil {
					return err
				}
			}
			s.data = data
			base = sha256.Sum256(data)
			writes = append(writes, sceneWrite{path, disk, data})
		}
		write, prepared, err := markerWrite(s.journal, s.base, s.current, base, s.replacement != nil)
		if err != nil {
			return err
		}
		s.saved, s.marker, s.sidecar = true, prepared, sidecar
		markers = append(markers, write)
	}
	guard := func(path string) error {
		if companion, ok := companions[path]; ok {
			return checkSidecar(path+merge.GitSidecarSuffix, companion)
		}
		return nil
	}
	return publishChecked(append(writes, markers...), guard)
}

// Finish ends the save on the document thread and returns its error,
// that of Write included. Call it once for every plan, after Write.
func (p *SavePlan) Finish() error {
	if p.done {
		return errors.New("save already finished")
	}
	p.done = true
	for _, s := range p.docs {
		s.d.saving = false
	}
	if p.err != nil {
		for _, s := range p.docs {
			s.d.journal.unseal()
		}
		return p.err
	}
	var archiveErr error
	for _, s := range p.docs {
		d := s.d
		if !s.saved {
			d.journal.unseal()
			continue
		}
		edited := d.Revision() != s.revision
		d.acceptSave(s.marker, s.data, s.replacement, s.current)
		if s.relinked && !edited {
			d.relinked = false
		}
		if s.moves {
			d.pendingMoves = nil
		}
		if len(s.prefabWrites) > 0 {
			d.prefabWrites = nil
		}
		if s.sidecar != nil {
			if err := d.archiveSidecar(s.sidecar); err != nil {
				archiveErr = errors.Join(archiveErr, fmt.Errorf("saved %s but could not archive conflict: %w", d.path, err))
			}
		}
	}
	return archiveErr
}

// beforePublish lets a test end the process, in effect, just before a
// file of a save is replaced: no rollback runs and nothing else is written.
var beforePublish func(path string)

// checkPaired lets a room with a pending move save only together with
// the room on the other side. Normally both rooms are dirty with the same
// move pending. A Save All that ended part way can leave the peer saved,
// by its own marker or by finishSave on reopen, with its side of the move
// already on disk: then both rooms must agree on whether it is applied.
func (d *Document) checkPaired(peer *Document, order int64) error {
	if peer == nil {
		return ErrPaired
	}
	if peer.Dirty() && peer.pendingMoves[order] == d.w.Name() {
		return nil
	}
	if _, pending := peer.pendingMoves[order]; pending {
		return ErrPaired
	}
	ours, _, err := d.findMove(order, peer.w.Name())
	if err != nil {
		return err
	}
	theirs, _, err := peer.findMove(order, d.w.Name())
	if err != nil {
		return err
	}
	if ours != theirs {
		return ErrPaired
	}
	return nil
}

// findMove looks for the room move with this order and peer among the steps
// applied to d. Steps are in commit order, so the search stops at the first
// older one.
func (d *Document) findMove(order int64, peer string) (bool, record, error) {
	for i := d.history.cursor - 1; i >= 0; i-- {
		s, err := d.at(i)
		if err != nil {
			return false, record{}, err
		}
		r, err := d.journal.read(s)
		if err != nil {
			return false, record{}, err
		}
		if r.Order == order && r.Peer == peer {
			return true, r, nil
		}
		if r.Order != 0 && r.Order < order {
			break
		}
	}
	return false, record{}, nil
}

func publishScenes(writes []sceneWrite) error { return publishChecked(writes, nil) }
func publishChecked(writes []sceneWrite, guard func(string) error) error {
	for i, w := range writes {
		if beforePublish != nil {
			beforePublish(w.path)
		}
		if err := w.publishChecked(guard); err != nil {
			failure := fmt.Errorf("save %s: %w", w.path, err)
			// A directory sync failure can occur after a successful rename.
			if data, readErr := os.ReadFile(w.path); !errors.Is(err, ErrExternal) && readErr == nil && bytes.Equal(data, w.after) {
				i++
			}
			for j := i - 1; j >= 0; j-- {
				prev := writes[j]
				rollback := sceneWrite{prev.path, prev.after, prev.before}
				if err := rollback.publish(); err != nil {
					failure = errors.Join(failure, fmt.Errorf("restore %s: %w", prev.path, err))
				}
			}
			return failure
		}
	}
	return nil
}

func (d *Document) markerWrite(base [32]byte, barrier bool) (sceneWrite, marker, error) {
	return markerWrite(d.journalPosition(), d.base, d.current, base, barrier)
}

// markerWrite prepares the save marker for a journal at j, last saved
// at saved, that marks revision as saved with the scene digest base.
func markerWrite(j journalPosition, saved [32]byte, revision uint64, base [32]byte, barrier bool) (sceneWrite, marker, error) {
	w := sceneWrite{path: j.path + ".base"}
	var m marker
	old, err := os.ReadFile(w.path)
	if err != nil {
		return w, m, err
	}
	if err := json.Unmarshal(old, &m); err != nil {
		return w, m, err
	}
	if m.validate() != nil || m.Base != saved || m.Barrier != j.barrier || !slices.Equal(m.Segments, j.segments) {
		return w, m, ErrExternal
	}
	rev := revision
	if barrier {
		rev = 0
	}
	next, err := j.marker(base, rev)
	if err != nil {
		return w, m, err
	}
	if barrier {
		next.Barrier = next.Count
		next.State = &checkpoint{Requests: j.state.Requests}
	}
	w.before = old
	w.after, err = json.Marshal(next)
	return w, next, err
}

package character

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
)

// Editor is an open preset. Every edit is one undo step, written to the
// project journal before it returns, like scenes and screens
// ([document.FileJournal]). An edit that would not assemble records
// nothing. The editor reads part sources and never writes them.
type Editor struct {
	root, name string
	fsys       fs.FS
	journal    *document.FileJournal
	preset     *Preset
	asm        *Assembly
	problem    error // why the current preset does not assemble
	library    library
}

// Open opens the project-relative .character file name. With
// recovery.Replay it replays the edits a crash left unsaved; without it,
// such edits are an error wrapping [document.ErrRecovery]. A preset whose
// sources no longer assemble opens with [Editor.Problem] set.
func Open(app *core.App, root, name string, recovery document.Recovery) (*Editor, error) {
	if filepath.Ext(name) != ".character" || !filepath.IsLocal(name) {
		return nil, errors.New("expected a project-relative .character path")
	}
	name = filepath.Clean(name)
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		return nil, err
	}
	if _, err := Parse(data); err != nil {
		return nil, err
	}
	j, err := document.OpenCharacterJournal(app, root, name, data, recovery)
	if err != nil {
		return nil, err
	}
	e := &Editor{root: root, name: name, fsys: os.DirFS(root), journal: j}
	if err := e.reload(); err != nil {
		return nil, errors.Join(err, j.Document().Close())
	}
	return e, nil
}

func (e *Editor) reload() error {
	data, err := e.journal.Current()
	if err != nil {
		return err
	}
	p, err := Parse(data)
	if err != nil {
		return err
	}
	e.preset = p
	e.asm, e.problem = Assemble(e.fsys, p)
	return nil
}

// Path is the preset's project-relative path.
func (e *Editor) Path() string { return e.name }

// Preset is the current preset. Change it only through the editor.
func (e *Editor) Preset() *Preset { return e.preset }

// Assembly is the current character, nil when [Editor.Problem] is set.
func (e *Editor) Assembly() *Assembly { return e.asm }

// Problem is why the current preset does not assemble, if it does not.
func (e *Editor) Problem() error { return e.problem }

// Edit applies change to a copy of the preset and records the result as
// one undo step called label. The result must assemble; the rig's bind
// pose and the part order are normalized from the assembly. A failed
// change, or one that changes nothing, records nothing.
func (e *Editor) Edit(label string, change func(*Preset) error) error {
	p := e.preset.Clone()
	if err := change(p); err != nil {
		return err
	}
	p.invalidateCheckpoint(e.preset)
	if err := p.check(); err != nil {
		return err
	}
	asm, err := Assemble(e.fsys, p)
	if err != nil {
		return err
	}
	p.Rig, p.Parts = asm.Rig, asm.Character.Preset().Parts
	data, err := p.Marshal()
	if err != nil {
		return err
	}
	return errors.Join(e.journal.Edit(label, data), e.reload())
}

// Swap puts the part with the stable ID into its slot, replacing the
// slot's part, as one undo step. The empty ID with slot empties an
// optional slot. Weights of morphs the character no longer has are
// dropped and returned. An incompatible part, such as one with another
// bind pose or without its slot's attachment, returns the characters
// module's diagnostic and leaves the preset unchanged.
func (e *Editor) Swap(slot, id string) (dropped []string, err error) {
	if id != "" {
		src, _, err := SplitPart(id)
		if err != nil {
			return nil, err
		}
		imp, _, err := importSource(e.fsys, e.preset.sourceRig(), src)
		if err != nil {
			if i := slotIndex(e.preset, slot); i >= 0 && e.preset.Rig.Slots[i].Attach != "" {
				return nil, fmt.Errorf("part %q for slot %q at joint %q: %w", id, slot, e.preset.Rig.Slots[i].Attach, err)
			}
			return nil, fmt.Errorf("part %q for slot %q: %w", id, slot, err)
		}
		i := slices.IndexFunc(imp.Parts, func(p characters.Part) bool { return p.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("%s has no part %q", src, id)
		}
		if got := imp.Parts[i].Slot; got != slot {
			return nil, fmt.Errorf("part %q is for slot %q, not %q", id, got, slot)
		}
	}
	label := "Swap " + slot
	if id == "" {
		label = "Remove " + slot
	}
	err = e.Edit(label, func(p *Preset) error {
		parts := p.Parts[:0:0]
		for _, old := range p.Parts {
			if part, ok := e.slotOf(old); !ok || part != slot {
				parts = append(parts, old)
			}
		}
		if id != "" {
			parts = append(parts, id)
		}
		p.Parts = parts
		// Weights of morphs that went with the old part go too.
		asm, err := Assemble(e.fsys, &Preset{SchemaVersion: 1, ID: p.ID, Rig: p.Rig, Skeleton: p.Skeleton, Parts: parts})
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, w := range asm.Controls() {
			have[w.Morph] = true
		}
		for _, m := range p.sortedWeights() {
			if !have[m] {
				dropped = append(dropped, m)
				delete(p.Weights, m)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return dropped, nil
}

// slotOf is the slot of a part of the current assembly.
func (e *Editor) slotOf(id string) (string, bool) {
	if e.asm == nil {
		return "", false
	}
	for _, p := range e.asm.Parts {
		if p.ID == id {
			return p.Slot, true
		}
	}
	return "", false
}

// SetWeight sets a morph control's preset value, rounded to hundredths
// and clamped to 0..1, as one undo step. Zero removes the value.
func (e *Editor) SetWeight(morph string, v float64) error {
	v = max(0, min(1, math.Round(v*100)/100))
	return e.Edit("Set "+morph, func(p *Preset) error {
		if p.Weights == nil {
			p.Weights = map[string]float64{}
		}
		if v == 0 {
			delete(p.Weights, morph)
		} else {
			p.Weights[morph] = v
		}
		return nil
	})
}

// Candidates lists the library's parts for a slot. See [Candidates].
func (e *Editor) Candidates(slot string) ([]Candidate, error) {
	return e.library.candidates(e.fsys, e.preset, slot)
}

// Audition starts a line on a copy of the current preset.
func (e *Editor) Audition(line string) (*Audition, error) {
	return StartAudition(e.fsys, e.preset, line)
}

// Undo takes back the latest step.
func (e *Editor) Undo() error { return errors.Join(e.journal.Document().Undo(), e.reload()) }

// Redo applies the step Undo took back.
func (e *Editor) Redo() error { return errors.Join(e.journal.Document().Redo(), e.reload()) }

// Dirty reports edits since the last save.
func (e *Editor) Dirty() bool { return e.journal.Document().Dirty() }

// Snapshot is the canonical JSON of the current preset. Equal snapshots
// are equal presets.
func (e *Editor) Snapshot() ([]byte, error) { return e.journal.Current() }

// Records is the number of journal records, saved or not.
func (e *Editor) Records() int {
	n, _, _ := e.journal.Document().JournalStatus()
	return n
}

// Revision changes with every edit, undo and redo.
func (e *Editor) Revision() uint64 { return e.journal.Document().Revision() }

// Save writes the preset beside the file and renames it into place.
func (e *Editor) Save() error {
	data, err := e.preset.Marshal()
	if err != nil {
		return err
	}
	return e.journal.Save(data, func() error {
		path := filepath.Join(e.root, e.name)
		return core.WriteProjectFile(path, data, func() error {
			disk, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.Equal(disk, e.journal.Base()) && !bytes.Equal(disk, data) {
				return document.ErrExternal
			}
			return nil
		})
	})
}

// Close closes the journal. Unsaved edits stay in it for recovery.
func (e *Editor) Close() error { return e.journal.Document().Close() }

// FlushJournal makes pending preset edits durable without saving the preset.
func (e *Editor) FlushJournal() error { return e.journal.Document().RetryJournal() }

// JournalDocument returns the recovery document for a coordinated discard on exit.
func (e *Editor) JournalDocument() *document.Document { return e.journal.Document() }

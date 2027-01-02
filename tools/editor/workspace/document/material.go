package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"fmt"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// FileJournal journals a JSON file that is not a scene, such as a material
// or a screen, with the same opaque JSON command, recovery cursor,
// history and save markers as level manifests. Its editor owns validation
// and publication of the source file.
type FileJournal struct {
	doc    *Document
	id     uuid.UUID
	record string
}

const (
	materialRecord  = "editor.material"
	screenRecord    = "editor.screen"
	characterRecord = "editor.character"
)

// OpenMaterialJournal identifies the one logical record by the asset GUID
// so renaming the material keeps its history.
func OpenMaterialJournal(app *core.App, root, name string, id uuid.UUID, disk []byte, recovery Recovery) (*FileJournal, error) {
	if !filepath.IsLocal(name) || filepath.Ext(name) != ".material" || id == (uuid.UUID{}) {
		return nil, fmt.Errorf("invalid material document")
	}
	return openFileJournal(app, root, name, journalPath(root, "material-"+id.String()), materialRecord, id, disk, recovery)
}

// OpenScreenJournal journals a screen by its project-relative
// path, like a scene: a renamed screen starts a new history.
func OpenScreenJournal(app *core.App, root, name string, disk []byte, recovery Recovery) (*FileJournal, error) {
	if !filepath.IsLocal(name) || filepath.Ext(name) != ".screen" {
		return nil, fmt.Errorf("expected a project-relative .screen path")
	}
	name = filepath.Clean(name)
	sum := sha256.Sum256([]byte("screen:" + filepath.ToSlash(name)))
	var id uuid.UUID
	copy(id[:], sum[:])
	return openFileJournal(app, root, name, journalPath(root, name), screenRecord, id, disk, recovery)
}

// OpenCharacterJournal journals a character preset by its
// project-relative path, like a screen.
func OpenCharacterJournal(app *core.App, root, name string, disk []byte, recovery Recovery) (*FileJournal, error) {
	if !filepath.IsLocal(name) || filepath.Ext(name) != ".character" {
		return nil, fmt.Errorf("expected a project-relative .character path")
	}
	name = filepath.Clean(name)
	sum := sha256.Sum256([]byte("character:" + filepath.ToSlash(name)))
	var id uuid.UUID
	copy(id[:], sum[:])
	return openFileJournal(app, root, name, journalPath(root, name), characterRecord, id, disk, recovery)
}

func openFileJournal(app *core.App, root, name, logPath, recordName string, id uuid.UUID, disk []byte, recovery Recovery) (*FileJournal, error) {
	recovery.From = "" // Scene orphan recovery does not apply here.
	data, pending, err := replayBase(logPath, disk, recovery)
	if err != nil {
		return nil, err
	}
	raw := jsontext.Value(bytes.Clone(data))
	if err := raw.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
		return nil, err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:" + filepath.ToSlash(name), Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	d := &Document{w: w, path: filepath.Join(root, name), base: sha256.Sum256(data), baseData: data, pendingMerge: pending}
	d.original = &world.Scene{Entities: []world.SceneEntity{{ID: id, Components: []world.SceneComponent{{Name: recordName, Raw: raw}}}}}
	d.journal.path, d.journal.preimage = logPath, data
	if err := d.readJournal(recovery); err != nil {
		_ = app.DestroyWorld(w)
		return nil, err
	}
	return &FileJournal{doc: d, id: id, record: recordName}, nil
}

func (m *FileJournal) Document() *Document      { return m.doc }
func (m *FileJournal) Base() []byte             { return bytes.Clone(m.doc.baseData) }
func (m *FileJournal) Current() ([]byte, error) { return m.doc.Opaque(m.id, m.record) }
func (m *FileJournal) Edit(label string, data []byte) error {
	return m.doc.SetOpaque(label, m.id, m.record, data)
}

// Save preflights the marker before touching the source. If the process
// stops between publication and the marker, replay uses the last synced
// preimage. The publisher can retry against an already identical file.
func (m *FileJournal) Save(data []byte, publish func() error) error {
	return m.save(data, publish, false)
}

func (m *FileJournal) save(data []byte, publish func() error, publishClean bool) error {
	d := m.doc
	if err := d.RetryJournal(); err != nil {
		return err
	}
	if !d.Dirty() && d.journal.tail() == d.journal.end {
		if publishClean {
			return publish()
		}
		return nil
	}
	w, next, err := d.markerWrite(sha256.Sum256(data), false)
	if err != nil {
		return err
	}
	if err := publish(); err != nil {
		return err
	}
	if err := w.publish(); err != nil {
		return err
	}
	d.accept(next, data, nil)
	return nil
}

// Discard archives the active tail before dropping it. Saved undo history
// and source bytes stay intact, including any concurrent checkout changes.
func (m *FileJournal) Discard() error {
	d := m.doc
	if err := d.RetryJournal(); err != nil {
		return err
	}
	j := &d.journal
	if j.tail() == j.end {
		return nil
	}
	if _, _, err := d.markerWrite(d.base, false); err != nil {
		return err
	}
	end := j.end
	j.end = j.tail()
	defer func() { j.end = end }()
	return d.quarantine("Discarded " + strings.TrimPrefix(m.record, "editor.") + " edits")
}

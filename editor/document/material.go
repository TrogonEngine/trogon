package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"fmt"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

// MaterialJournal uses the same opaque JSON command, recovery cursor,
// history and save markers as level manifests. The one logical record is
// identified by the asset GUID so renaming the material keeps its history.
// The material editor owns validation and publication of the source file.
type MaterialJournal struct {
	doc *Document
	id  uuid.UUID
}

const materialRecord = "editor.material"

func OpenMaterialJournal(app *core.App, root, name string, id uuid.UUID, disk []byte, recovery Recovery) (*MaterialJournal, error) {
	if !filepath.IsLocal(name) || filepath.Ext(name) != ".material" || id == (uuid.UUID{}) {
		return nil, fmt.Errorf("invalid material document")
	}
	logPath := journalPath(root, "material-"+id.String())
	recovery.From = "" // Scene orphan recovery does not apply to GUID-keyed assets.
	data, pending, err := replayBase(logPath, disk, recovery)
	if err != nil {
		return nil, err
	}
	raw := jsontext.Value(bytes.Clone(data))
	if err := raw.Canonicalize(); err != nil {
		return nil, err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:" + filepath.ToSlash(name), Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	d := &Document{w: w, path: filepath.Join(root, name), base: sha256.Sum256(data), baseData: data, pendingMerge: pending}
	d.original = &world.Scene{Entities: []world.SceneEntity{{ID: id, Components: []world.SceneComponent{{Name: materialRecord, Raw: raw}}}}}
	d.journal.path, d.journal.preimage = logPath, data
	if err := d.readJournal(recovery); err != nil {
		_ = app.DestroyWorld(w)
		return nil, err
	}
	return &MaterialJournal{doc: d, id: id}, nil
}

func (m *MaterialJournal) Document() *Document      { return m.doc }
func (m *MaterialJournal) Base() []byte             { return bytes.Clone(m.doc.baseData) }
func (m *MaterialJournal) Current() ([]byte, error) { return m.doc.Opaque(m.id, materialRecord) }
func (m *MaterialJournal) Edit(label string, data []byte) error {
	return m.doc.SetOpaque(label, m.id, materialRecord, data)
}

// Save preflights the marker before touching the source. If the process
// stops between publication and the marker, replay uses the last synced
// preimage. The publisher can retry against an already identical file.
func (m *MaterialJournal) Save(data []byte, publish func() error) error {
	d := m.doc
	if err := d.RetryJournal(); err != nil {
		return err
	}
	if !d.Dirty() && d.journal.tail() == d.journal.end {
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
func (m *MaterialJournal) Discard() error {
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
	return d.quarantine("Discarded material edits")
}

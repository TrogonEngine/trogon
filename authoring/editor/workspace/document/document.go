// Package document owns one edit world per open scene. All field edits,
// including history navigation, pass through the world's atomic command bus.
package document

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

var (
	ErrExternal = errors.New("document changed on disk")
	ErrHistory  = errors.New("no history in this direction")
	ErrRecovery = errors.New("unsaved journal exists")
)

// Document is used on the app thread between frames.
type Document struct {
	preview          bool
	root             string
	files            *prefabFiles
	prefabWrites     map[uuid.UUID]sceneWrite
	pendingMerge     bool
	pendingMoves     map[int64]string
	crossings        map[int64]int // how often each room move was done, undone and redone
	lastEdit, branch int64
	redoEnd          int
	structural       uint64
	rowEvents        map[uuid.UUID]bool
	leaves           map[uuid.UUID]leaf
	touched          map[core.FieldRef]bool // touched field -> retain local override even if a later promotion matches it
	before           map[core.FieldRef]bool // whether the fields of the last batch were overridden before it
	restore          map[core.FieldRef]bool // see restoring
	refreshing       bool
	report           RecoveryNotice
	w                *core.World
	path             string
	scene            uuid.UUID // the scene's GUID from its .meta, nil without one
	original         *world.Scene
	links            map[uuid.UUID]uuid.UUID // where referenced entities of other scenes live
	relinked         bool                    // Relink changed the links since the last save
	baseData         []byte
	prefabs          world.PrefabSource
	base             [32]byte
	history          history
	current, saved   uint64
	changes          []core.FieldChange
	journal          journal
	saving           bool // a SavePlan holds it between PrepareSave and Finish
}

func Open(app *core.App, root, name string, recoverEdits bool) (*Document, error) {
	return OpenWithRecovery(app, root, name, Recovery{Replay: recoverEdits})
}

func OpenWithRecovery(app *core.App, root, name string, recovery Recovery) (*Document, error) {
	return OpenWithPrefabs(app, root, name, recovery, nil)
}

func OpenWithPrefabs(app *core.App, root, name string, recovery Recovery, src world.PrefabSource) (*Document, error) {
	if ext := filepath.Ext(name); !filepath.IsLocal(name) || (ext != ".scene" && ext != ".prefab") {
		return nil, fmt.Errorf("expected project-relative .scene or .prefab path")
	}
	name = filepath.Clean(name)
	path := filepath.Join(root, name)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := merge.CheckMarkers(data); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	types := app.MustResource[*world.Types]()
	scene, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	logPath := journalPath(root, name)
	disk := data
	data, pending, err := replayBase(logPath, data, recovery)
	if err != nil {
		return nil, err
	}
	if pending {
		scene, err = world.ParseScene(data, types, world.SceneMigrations())
		if err != nil {
			return nil, err
		}
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:" + filepath.ToSlash(name), Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	d := &Document{w: w, path: path, scene: sceneGUID(path), base: sha256.Sum256(data), original: scene, baseData: data, prefabs: src}
	w.SetDerivedResource[*Document](d) // see Of
	d.journal.path = logPath
	d.links = maps.Clone(scene.Links)
	d.pendingMerge = pending
	d.journal.preimage = data
	ok := false
	defer func() {
		if !ok {
			_ = d.withdrawPromotions()
			_ = app.DestroyWorld(w)
		}
	}()
	st, _ := world.StoreOf(w)
	if src == nil {
		d.root, err = filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		if replay := recovery.Replay || recovery.Safe; len(scene.Instances) > 0 || replay {
			// A journal may hold the step that placed the first prefab.
			d.files, err = d.readPrefabs()
			if err != nil {
				return nil, err
			}
			if replay && recovery.From == "" {
				if err := d.restorePrefabBases(); err != nil {
					return nil, err
				}
			}
			src = d.files.source
			d.prefabs = src
		}
	}
	flat, err := d.expand(src, types)
	if d.files != nil && d.files.err != nil {
		return nil, d.files.err
	}
	if err != nil {
		return nil, err
	}
	if _, err := world.Instantiate(st, flat, core.ScenePersist); err != nil {
		return nil, err
	}
	w.Commands().OnResult(func(r *core.BatchResult) {
		if r.Err == nil {
			d.changes, d.before = slices.Clone(r.Changes), nil
			for _, c := range r.Changes {
				if c.Field.Component == world.NameComponentID || c.Field.Component == world.ParentComponentID || c.Field.Component == gfx.MeshInstanceComponentID && c.Field.Field == 1 {
					d.rowChanged(c.Field.Entity)
				}
				if !d.refreshing && d.IsInstance(c.Field.Entity) {
					base, _ := d.baseField(c.Field)
					if _, again := d.before[c.Field]; !again {
						if d.before == nil {
							d.before = make(map[core.FieldRef]bool)
						}
						d.before[c.Field] = d.overridden(c.Field, base, c.Before)
					}
					local, known := d.restore[c.Field]
					d.touched[c.Field] = known && local || !known && c.After != base
				}
			}
		}
	})
	if recovery.From != "" {
		if err := d.importOrphan(root, recovery.From); err != nil {
			return nil, err
		}
		recovery.Replay = true
	}
	if err := d.readJournal(recovery); err != nil {
		return nil, err
	}
	if pending {
		if err := d.finishSave(disk); err != nil {
			return nil, err
		}
	}
	if err := d.completeMoves(); err != nil {
		return nil, err
	}
	ok = true
	return d, nil
}

func (d *Document) World() *core.World { return d.w }
func (d *Document) Dirty() bool        { return d.pendingMerge || d.relinked || d.current != d.saved }
func (d *Document) Revision() uint64   { return d.structural + d.w.Commands().Revision() }

// Close writes the journal and ends the edit world. A promotion that was not
// saved leaves the other open documents with it.
func (d *Document) Close() error {
	if err := d.journal.flush(); err != nil {
		return err
	}
	d.journal.mu.Lock()
	if d.journal.stop != nil {
		close(d.journal.stop)
		d.journal.stop = nil
	}
	d.journal.mu.Unlock()
	return errors.Join(d.withdrawPromotions(), d.w.App().DestroyWorld(d.w))
}

func (d *Document) apply(label string, cmd []core.Command) error {
	return d.applyCommands(&core.Batch{Label: label, Author: core.Author{Kind: core.AuthorEditor}, Commands: cmd})
}

func (d *Document) applyCommands(batch *core.Batch) error {
	if d.preview {
		return ErrPreview
	}
	_, err := d.w.Commands().Apply(batch)
	if err == nil {
		st, _ := world.StoreOf(d.w)
		st.Propagate()
	}
	return err
}

// Edit commits the entire batch as one undo step. The journal contains
// the values accepted by the bus, including repeated writes to one field.
func (d *Document) Edit(label string, cmd ...core.Command) error {
	return d.edit(&core.Batch{Label: label, Author: core.Author{Kind: core.AuthorEditor}, Commands: cmd}, nil)
}

func (d *Document) edit(batch *core.Batch, req *receipt) error {
	for _, c := range batch.Commands {
		if d.IsInstance(c.Field.Entity) {
			if v, ok := d.baseField(c.Field); !ok || prefabReference(v) {
				return fmt.Errorf("unsupported prefab edit %s", c.Field)
			}
		}
	}
	if err := d.applyCommands(batch); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendFields(record{Label: batch.Label, Request: req})
}
func (d *Document) Undo() error { return d.navigate(-1) }
func (d *Document) Redo() error { return d.navigate(1) }
func (d *Document) navigate(dir int) error {
	i := d.history.cursor
	if dir < 0 {
		i--
	}
	h, err := d.at(i)
	if err != nil {
		return err
	}
	target, err := d.revisionAt(d.history.cursor + dir)
	if err != nil {
		return err
	}
	r, err := d.journal.read(h)
	if err != nil {
		return err
	}
	if r.Peer != "" {
		return ErrPaired
	}
	if r.Promotion != nil {
		r.Direction = dir
		if err := d.applyPromotion(r.Promotion, dir < 0); err != nil {
			return err
		}
		d.current = target
		return d.appendRecord(r)
	}
	if r.Opaque != nil {
		r.Direction = dir
		if dir < 0 {
			r.Opaque = r.Opaque.reversed()
		}
		if err := d.applyOpaque(r.Opaque); err != nil {
			return err
		}
		d.current = target
		return d.appendRecord(r)
	}
	if len(r.Lights) > 0 {
		r.Direction = dir
		if dir < 0 {
			r.Remove = !r.Remove
		}
		if err := d.applyLights(r); err != nil {
			return err
		}
		d.current = target
		return d.appendRecord(r)
	}
	if r.structural() {
		r.Direction = dir
		// An insert is undone by a removal; a revert that removed an
		// agent's entities (author.go) is undone by inserting them.
		r.Remove = r.Remove != (dir < 0)
		if err := d.applyEntities(r); err != nil {
			return err
		}
		d.current = target
		return d.appendRecord(r)
	}
	cmd, local, err := d.commands(r, dir < 0)
	if err != nil {
		return err
	}
	if dir < 0 {
		for i := range r.Parents {
			r.Parents[i].Add = !r.Parents[i].Add
		}
	}
	if err := d.restoring(local, func() error { return d.applyFields(r.Label, cmd, r.Parents) }); err != nil {
		return err
	}
	d.restoreOmissions(r.Changes)
	d.current = target
	return d.recordFields(r.Label, dir, r.Parents)
}

// SnapshotPreview serializes a temporary ScenePersist clone of d after its
// command bus accepted commands. The caller owns the clone. Retain the
// document's metadata and sparse prefab overrides without changing its
// save marker, undo history, touched fields or journal.
func (d *Document) SnapshotPreview(clone *core.World, commands []core.Command) ([]byte, error) {
	if clone == nil || clone == d.w || !clone.Alive() || clone.App() != d.w.App() || clone.Mode() != core.WorldEdit {
		return nil, fmt.Errorf("expected a temporary edit world belonging to this app")
	}
	preview := Document{
		w: clone, original: d.original, links: d.links,
		leaves: d.leaves, touched: maps.Clone(d.touched),
	}
	for _, c := range commands {
		if preview.IsInstance(c.Field.Entity) {
			base, _ := preview.baseField(c.Field)
			preview.touched[c.Field] = c.Value != base
		}
	}
	return preview.Snapshot()
}

// Snapshot serializes unsaved authored fields without touching disk or the save marker.
func (d *Document) Snapshot() ([]byte, error) {
	data, err := d.captureScene()
	if err != nil {
		return nil, err
	}
	return canonicalScene(data)
}

// captureScene is the part of Snapshot that reads the world. canonicalScene
// only needs its bytes and can run on another goroutine.
func (d *Document) captureScene() ([]byte, error) {
	st, _ := world.StoreOf(d.w)
	sc := world.Capture(st, core.ScenePersist)
	if err := d.collapse(sc, st); err != nil {
		return nil, err
	}
	d.sparse(sc, st.Types())
	sc.Sort()
	// scenefmt runs without plugins. Emit its canonical representation
	// even for components the running editor knows how to inspect.
	return world.MarshalScene(sc, st.Types())
}

func canonicalScene(data []byte) ([]byte, error) {
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	canonical, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	return world.MarshalScene(canonical, types)
}

// Save merges disjoint edits and refuses unresolved conflicts or deletion. A clean
// document is left byte-identical, even if it omitted default values.
func (d *Document) Save() error {
	if len(d.pendingMoves) > 0 {
		return fmt.Errorf("%w: use Save all scenes", ErrPaired)
	}
	return saveDocuments([]*Document{d}, true, nil)
}

// HierarchyEvents transfers the changed row IDs to the single hierarchy
// consumer. Coalesce repeated edits until the view reads the final world.
func (d *Document) HierarchyEvents() map[uuid.UUID]bool {
	ids := d.rowEvents
	d.rowEvents = nil
	return ids
}

func (d *Document) rowChanged(id uuid.UUID) {
	if d.rowEvents == nil {
		d.rowEvents = make(map[uuid.UUID]bool)
	}
	d.rowEvents[id] = true
}

// sceneGUID reads the GUID of a scene from its .meta sidecar, or returns
// the nil UUID if it has none.
func sceneGUID(path string) uuid.UUID {
	data, err := os.ReadFile(path + ".meta")
	if err != nil {
		return uuid.UUID{}
	}
	m, err := bake.ParseMeta(data)
	if err != nil {
		return uuid.UUID{}
	}
	return m.GUID.UUID()
}

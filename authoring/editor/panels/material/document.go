// Package material edits authored materials by GUID within the project's
// asset directory. Only the picker converts linear values to sRGB.
package material

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/internal/materialfile"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

type Document struct {
	journal       *document.FileJournal
	root, path    string
	id            assets.GUID
	original      []byte
	history       []bake.MaterialFile
	cursor, saved int
}

func metadata(root *os.Root, path, importer string) (assets.GUID, error) {
	data, err := root.ReadFile(path + bake.MetaExt)
	if err != nil {
		return assets.GUID{}, err
	}
	meta, err := bake.ParseMeta(data)
	if err != nil {
		return assets.GUID{}, err
	}
	if meta.Importer != "" && meta.Importer != importer {
		return assets.GUID{}, fmt.Errorf("%s is not a %s", path, importer)
	}
	return meta.GUID, nil
}

// Open resolves a material once even if several meshes share its GUID.
func Open(project string, id assets.GUID) (*Document, error) {
	docs, err := OpenSet(project, map[assets.GUID]bool{id: true})
	if err != nil {
		return nil, err
	}
	if docs[id] == nil {
		return nil, fmt.Errorf("material %s not found", id)
	}
	return docs[id], nil
}

// OpenSet scans sidecars once. Unknown GUIDs stay absent so the
// greybox viewport can retain its fallback for unbaked assets.
func OpenSet(project string, want map[assets.GUID]bool) (map[assets.GUID]*Document, error) {
	r, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	docs := make(map[assets.GUID]*Document)
	err = fs.WalkDir(r.FS(), "assets", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || filepath.Ext(name) != ".material" {
			return nil
		}
		id, err := metadata(r, name, "material")
		if err != nil {
			return err
		}
		if !want[id] {
			return nil
		}
		if docs[id] != nil {
			return fmt.Errorf("duplicate material %s", id)
		}
		docs[id], err = readDocument(r, project, name, id)
		return err
	})
	return docs, err
}

func readDocument(r *os.Root, project, path string, id assets.GUID) (*Document, error) {
	data, err := r.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := decode(data)
	if err != nil {
		return nil, err
	}
	return &Document{root: project, path: path, id: id, original: data, history: []bake.MaterialFile{f}}, nil
}

func decode(data []byte) (bake.MaterialFile, error) {
	var f bake.MaterialFile
	if err := json.Unmarshal(data, &f, json.RejectUnknownMembers(true)); err != nil {
		return f, err
	}
	_, err := f.Material()
	return f, err
}

// BeginEditing gives this material a dedicated edit world. OpenSet and
// read-only previews never start a writer or replay unsaved work.
func (d *Document) BeginEditing(app *core.App, recovery document.Recovery, group *core.TaskGroup) error {
	if d.journal != nil || len(d.history) != 1 {
		return errors.New("material already edited")
	}
	journal, err := document.OpenMaterialJournal(app, d.root, d.path, d.id.UUID(), d.original, recovery)
	if err != nil {
		return err
	}
	doc := journal.Document()
	data, err := journal.Current()
	if err != nil {
		return errors.Join(err, doc.Close())
	}
	f, err := decode(data)
	if err != nil {
		return errors.Join(err, doc.Close())
	}
	if err := doc.StartJournalWriter(group); err != nil {
		return errors.Join(err, doc.Close())
	}
	d.original = journal.Base()
	d.history[0] = f
	d.journal = journal
	doc.World().SetResource(d)
	return nil
}

// Session owns the history for an editor-opened material. The material
// editor publishes its own format via Save, never via the scene writer.
func (d *Document) Session() *document.Document { return d.journal.Document() }

func (d *Document) Close(discard bool) error {
	if d.journal == nil {
		return nil
	}
	if discard && d.Dirty() {
		if err := d.journal.Discard(); err != nil {
			return err
		}
	} else if !d.Dirty() {
		// Seal any undo/redo records without rewriting the original.
		if err := d.Save(); err != nil {
			return err
		}
	}
	return d.Session().Close()
}

func (d *Document) Path() string { return d.path }
func (d *Document) Dirty() bool {
	if d.journal != nil {
		return d.Session().Dirty()
	}
	return d.cursor != d.saved
}
func (d *Document) Values() assets.Material {
	m, _ := d.history[d.cursor].Material()
	return *m
}
func (d *Document) Undo() error {
	if d.journal != nil {
		return d.update(d.Session().Undo())
	}
	d.cursor = max(0, d.cursor-1)
	return nil
}
func (d *Document) Redo() error {
	if d.journal != nil {
		return d.update(d.Session().Redo())
	}
	d.cursor = min(len(d.history)-1, d.cursor+1)
	return nil
}

// A failed sync still leaves the command in memory and pending for retry.
// Refresh the panel even when the writer reports such a failure.
func (d *Document) update(changeErr error) error {
	data, err := d.journal.Current()
	if err != nil {
		return errors.Join(changeErr, err)
	}
	f, err := decode(data)
	if err != nil {
		return errors.Join(changeErr, err)
	}
	d.history[0] = f
	return changeErr
}

func (d *Document) edit(label string, f bake.MaterialFile) error {
	if _, err := f.Material(); err != nil {
		return err
	}
	if d.journal != nil {
		data, err := json.Marshal(f, json.Deterministic(true))
		if err != nil {
			return err
		}
		return d.update(d.journal.Edit(label, data))
	}
	if d.saved > d.cursor {
		d.saved = -1
	}
	d.history = append(d.history[:d.cursor+1], f)
	d.cursor++
	return nil
}
func (d *Document) SetBase(v [4]float32) error {
	for _, n := range v {
		if !(n >= 0 && n <= 1) {
			return fmt.Errorf("base colour outside [0,1]")
		}
	}
	if v == d.Values().BaseColor {
		return nil
	}
	f := d.history[d.cursor]
	f.BaseColor = &v
	return d.edit("Base colour", f)
}
func (d *Document) SetEmission(v [3]float32) error {
	for _, n := range v {
		if n < 0 {
			return fmt.Errorf("negative emission")
		}
	}
	if v == d.Values().Emissive {
		return nil
	}
	f := d.history[d.cursor]
	f.Emissive = &v
	return d.edit("Emission", f)
}

// texture returns the GUID of a texture that the baker imports. A list takes
// the files of paint programs by their names, because each one has to be read
// whole to know its picture; with read set that is done too.
func texture(root *os.Root, name string, read bool) (assets.GUID, error) {
	importer := (bake.TextureImporter{}).Name()
	if isKTX2(name) {
		importer = (bake.KTX2Importer{}).Name()
	}
	if !fs.ValidPath(name) || !strings.HasPrefix(name, "assets/") || !isKTX2(name) && !slices.Contains((bake.TextureImporter{}).Extensions(), strings.ToLower(filepath.Ext(name))) {
		return assets.GUID{}, fmt.Errorf("expected a project texture")
	}
	f, err := root.Open(name)
	if err != nil {
		return assets.GUID{}, err
	}
	defer f.Close()
	id, err := metadata(root, name, importer)
	if err != nil {
		return assets.GUID{}, err
	}
	if _, _, err := image.DecodeConfig(f); err == nil {
		return id, nil
	} else if !errors.Is(err, image.ErrFormat) || !painted(name) {
		return assets.GUID{}, err
	}
	if read {
		data, err := root.ReadFile(name)
		if err != nil {
			return assets.GUID{}, err
		}
		if isKTX2(name) {
			_, err = DecodeKTX2(name, data, bake.TextureSettings{})
		} else {
			_, _, _, err = bake.DecodeImage(data, assets.DefaultLimits())
		}
		if err != nil {
			return assets.GUID{}, err
		}
	}
	return id, nil
}

// painted reports whether a texture is in a format that only the baker reads,
// such as Photoshop's, Krita's, Aseprite's or KTX2.
func painted(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg":
		return false
	}
	return true
}

func (d *Document) Textures() ([]string, error) {
	r, err := os.OpenRoot(d.root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []string
	err = fs.WalkDir(r.FS(), "assets", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type().IsRegular() {
			if _, err := texture(r, name, false); err == nil {
				out = append(out, name)
			}
		}
		return nil
	})
	return out, err
}

func (d *Document) SetTexture(slot assets.TextureSlot, path string) error {
	if slot >= assets.NumTextureSlots {
		return fmt.Errorf("unknown texture slot")
	}
	r, err := os.OpenRoot(d.root)
	if err != nil {
		return err
	}
	defer r.Close()
	id, err := texture(r, path, true)
	if err != nil {
		return err
	}
	f := d.history[d.cursor]
	f.Textures = maps.Clone(f.Textures)
	if f.Textures == nil {
		f.Textures = map[string]bake.MaterialTexture{}
	}
	binding := f.Textures[slot.String()]
	if binding.Texture == id {
		return nil
	}
	binding.Texture = id
	f.Textures[slot.String()] = binding
	return d.edit("Texture", f)
}

// Save stages beside the source, then rechecks both the GUID and the
// original bytes before publishing the new version.
func (d *Document) Save() error {
	if !d.Dirty() {
		if d.journal != nil {
			return d.journal.Save(d.original, func() error { return nil })
		}
		return nil
	}
	data, err := json.Marshal(d.history[d.cursor], jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}
	data = append(data, '\n')
	publish := func() error { return d.publish(data) }
	if d.journal != nil {
		err = d.journal.Save(data, publish)
	} else {
		err = publish()
	}
	if err == nil {
		d.original, d.saved = data, d.cursor
	}
	return err
}

func (d *Document) publish(data []byte) error {
	root, err := os.OpenRoot(d.root)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.OpenRoot(filepath.Dir(d.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(d.path)
	return materialfile.Publish(context.Background(), dir, name, data, func() (bool, error) {
		id, err := metadata(dir, name, "material")
		if err != nil {
			return false, err
		}
		if id != d.id {
			return false, fmt.Errorf("%s changed identity: %w", d.path, document.ErrExternal)
		}
		current, err := dir.ReadFile(name)
		if err != nil {
			return false, err
		}
		if bytes.Equal(current, data) {
			return false, nil
		}
		if !bytes.Equal(current, d.original) {
			return false, fmt.Errorf("%s: %w", d.path, document.ErrExternal)
		}
		return true, nil
	})
}

// Graph returns an editable copy. SetGraph validates a complete change
// before adding it to the same history as textures and authored values.
func (d *Document) Graph() bake.MaterialGraph {
	if g := d.history[d.cursor].Graph; g != nil {
		return g.Clone()
	}
	return bake.MaterialGraph{Outputs: map[string]int{}}
}
func (d *Document) SetGraph(g bake.MaterialGraph) error {
	f := d.history[d.cursor]
	graph := g.Clone()
	f.Graph = &graph
	return d.edit("Material graph", f)
}

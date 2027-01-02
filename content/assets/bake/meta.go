package bake

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// MetaSchemaVersion is the schema_version of .meta files this package
// reads and writes.
const MetaSchemaVersion = 1

// MetaExt is the extension of a source file's sidecar: "rock.png" has
// "rock.png.meta".
const MetaExt = ".meta"

// Meta is a .meta sidecar: the source file's stable GUID, the importer
// that bakes it, and that importer's settings (§7: each .meta sidecar
// holds a stable GUID). It is canonical JSON with a schema_version
// (rules W1, W3):
//
//	{
//	  "schema_version": 1,
//	  "guid": "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f",
//	  "importer": "texture",
//	  "settings": {"color_space": "linear"}
//	}
type Meta struct {
	SchemaVersion int            `json:"schema_version"`
	GUID          assets.GUID    `json:"guid"`
	Importer      string         `json:"importer,omitempty"`
	Settings      jsontext.Value `json:"settings,omitzero"`
	Symbol        string         `json:"symbol,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
}

// Marshal returns the canonical bytes of m: fixed key order, two-space
// indent, a final newline.
func (m *Meta) Marshal() ([]byte, error) {
	if len(m.Settings) > 0 {
		v := m.Settings.Clone()
		if err := v.Canonicalize(); err != nil {
			return nil, err
		}
		m.Settings = v
	}
	b, err := json.Marshal(m, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ParseMeta parses a .meta file. Duplicate keys (a badly resolved merge),
// unknown keys and a schema_version newer than this binary are errors.
func ParseMeta(b []byte) (*Meta, error) {
	var m Meta
	if err := json.Unmarshal(b, &m, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: %v", assets.ErrCorrupt, err)
	}
	switch {
	case m.SchemaVersion > MetaSchemaVersion:
		return nil, fmt.Errorf("%w: .meta schema_version %d (this binary reads %d)", assets.ErrVersion, m.SchemaVersion, MetaSchemaVersion)
	case m.SchemaVersion < 1:
		return nil, fmt.Errorf("%w: .meta has no schema_version", assets.ErrCorrupt)
	case m.GUID.IsZero():
		return nil, fmt.Errorf("%w: .meta has no guid", assets.ErrCorrupt)
	}
	return &m, nil
}

// readOrCreateMeta reads p's .meta, creating it with a new GUID if it does
// not exist. Creation is exclusive (rule W13): if another process creates
// it first, its file wins and is read. It reads through fsys, exact-case:
// a .meta that exists only in another case is an error, not created again
// (on a case-insensitive file system the creation would find it).
func readOrCreateMeta(root *os.Root, fsys *vfs.FS, p, importer string) (*Meta, []byte, bool, error) {
	name := p + MetaExt
	b, err := fsys.ReadFile(name)
	if err == nil {
		m, err := ParseMeta(b)
		return m, b, false, err
	}
	if ce := (*vfs.CaseError)(nil); errors.As(err, &ce) {
		return nil, nil, false, ce
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false, err
	}
	defer fsys.Forget(name)
	m := &Meta{SchemaVersion: MetaSchemaVersion, GUID: assets.NewGUID(), Importer: importer}
	b, err = m.Marshal()
	if err != nil {
		return nil, nil, false, err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		b, err := root.ReadFile(name)
		if err != nil {
			return nil, nil, false, err
		}
		m, err := ParseMeta(b)
		return m, b, false, err
	}
	if err != nil {
		return nil, nil, false, err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = root.Remove(name)
		return nil, nil, false, err
	}
	return m, b, true, nil
}

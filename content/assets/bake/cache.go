package bake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// cache is the content-addressed bake cache on disk:
//
//	<dir>/objects/<aa>/<sha256>.g3b   baked containers, named by content hash
//	<dir>/manifests/<key>.json        one per bake key: outputs and dependencies
//
// The bake key hashes the importer's name and version, the source GUID,
// its path under the root (importers name outputs and resolve includes by
// it), its target, limits, canonical settings and bytes (§11: an importer change
// re-bakes).
// A manifest also lists every file the import read with its hash, and those
// it missed; it is used only while they all still match (§15.15: hash the
// full dependency graph).
type cache struct{ dir string }

// ManifestSchemaVersion is the schema_version of bake manifests.
const ManifestSchemaVersion = 1

type manifest struct {
	SchemaVersion int              `json:"schema_version"`
	Source        string           `json:"source"`
	Importer      string           `json:"importer"`
	Version       int              `json:"version"`
	Outputs       []manifestOutput `json:"outputs"`
	Deps          []manifestDep    `json:"deps,omitempty"`
	Warnings      []Warning        `json:"warnings,omitempty"`
}

type manifestOutput struct {
	GUID   assets.GUID `json:"guid"`
	Kind   assets.Kind `json:"kind"`
	Name   string      `json:"name,omitempty"`
	Object string      `json:"object"` // sha256 of the container
}

type manifestDep struct {
	Path   string `json:"path"`   // or guidDep
	SHA256 string `json:"sha256"` // "" when it was missing
}

func bakeKey(target string, limits assets.Limits, imp Importer, g assets.GUID, p string, settings jsontext.Value, src []byte) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "god3.bake.v1\x00%s\x00%d\x00", imp.Name(), imp.Version())
	// The same source can be processed differently (or rejected) under
	// stricter limits. Include every field of the numeric limits table.
	fmt.Fprintf(h, "%q\x00%v\x00", target, limits)
	h.Write(g[:])
	h.Write([]byte(p))
	h.Write([]byte{0})
	if len(settings) > 0 {
		v := settings.Clone()
		if err := v.Canonicalize(); err != nil {
			return "", fmt.Errorf("%w: settings: %v", assets.ErrCorrupt, err)
		}
		h.Write(v)
	}
	h.Write([]byte{0})
	h.Write(src)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (c *cache) objectPath(sum string) string {
	return filepath.Join(c.dir, "objects", sum[:2], sum+".g3b")
}

// validSum reports whether sum is a lower-case hex SHA-256, the only
// object names a manifest may hold.
func validSum(sum string) bool {
	if len(sum) != 2*sha256.Size {
		return false
	}
	for _, c := range []byte(sum) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// readObject reads the object sum and checks its bytes against the name:
// a damaged object is an assets.ErrCorrupt error, never served.
func (c *cache) readObject(sum string) ([]byte, error) {
	data, err := os.ReadFile(c.objectPath(sum))
	if err != nil {
		return nil, err
	}
	if s := sha256.Sum256(data); hex.EncodeToString(s[:]) != sum {
		return nil, fmt.Errorf("%w: cached object %s does not match its hash", assets.ErrCorrupt, sum)
	}
	return data, nil
}

// writeObject stores data under its hash. An object already there is kept
// only if it is intact: a damaged one is replaced.
func (c *cache) writeObject(data []byte) (string, error) {
	s := sha256.Sum256(data)
	sum := hex.EncodeToString(s[:])
	if _, err := c.readObject(sum); err == nil {
		return sum, nil // content-addressed: already there
	}
	return sum, writeFileAtomic(c.objectPath(sum), data)
}

func (c *cache) manifestPath(key string) string {
	return filepath.Join(c.dir, "manifests", key+".json")
}

func (c *cache) readManifest(key string) (*manifest, error) {
	b, err := os.ReadFile(c.manifestPath(key))
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil || m.SchemaVersion != ManifestSchemaVersion {
		return nil, fmt.Errorf("bad manifest %s: %v", key, err)
	}
	return &m, nil
}

func (c *cache) writeManifest(ctx context.Context, key string, m *manifest) error {
	// Only publish a complete set of objects. A concurrent cleanup or a
	// damaged write must leave the previous manifest intact.
	for _, o := range m.Outputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validSum(o.Object) {
			return fmt.Errorf("invalid object hash %q", o.Object)
		}
		if _, err := c.readObject(o.Object); err != nil {
			return err
		}
	}
	b, err := json.Marshal(m, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return writeFileAtomicContext(ctx, c.manifestPath(key), append(b, '\n'))
}

// tmpPrefix starts the names of writeFileAtomic's temporary files.
const tmpPrefix = ".tmp-"

// writeFileAtomic writes data to p through a temporary file in the same
// directory: write, sync, rename (retried, for an antivirus holding the
// target), then sync the directory (rule W6, §15.15). A crash leaves
// either the old file or the new one, never a torn one.
func writeFileAtomic(p string, data []byte) error {
	return writeFileAtomicContext(context.Background(), p, data)
}

func writeFileAtomicContext(ctx context.Context, p string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for attempt := 0; ; attempt++ {
		if err = ctx.Err(); err != nil {
			break
		}
		err = os.Rename(tmp, p)
		if err == nil || attempt == 4 {
			break
		}
		time.Sleep(time.Duration(10<<attempt) * time.Millisecond)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		if d, err := os.Open(dir); err == nil {
			_ = d.Sync()
			_ = d.Close()
		}
	}
	return nil
}

// isNotExist reports a missing file.
func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

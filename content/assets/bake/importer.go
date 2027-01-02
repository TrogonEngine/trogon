package bake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"path"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Importer turns one source file into baked assets. Every bake step is a
// library (§11): cmd/assetbake and the editor call the same importers
// in-process. An importer must be deterministic: the same source,
// settings and dependencies give the same bytes on every machine (bake
// with scalar code only, rule W9), so a CI double-bake can compare bytes. A
// [Baker] imports several sources at the same time.
type Importer interface {
	// Name identifies the importer in .meta files and the bake cache key.
	Name() string
	// Version is part of the bake cache key; bump it whenever the output
	// changes, so an importer change re-bakes (§11).
	Version() int
	// Extensions lists the lower-case file extensions it imports, with the
	// dot (".png"). Longer extensions win (".scene.json" over ".json").
	Extensions() []string
	// Import reads in.Source and emits assets with in.Emit.
	Import(ctx context.Context, in *ImportContext) error
}

// Output is one baked asset an import produced.
type Output struct {
	GUID assets.GUID
	Kind assets.Kind
	Name string // the sub-asset name; "" for the source's own asset
	Data []byte // the bake container
}

// ImportContext is an importer's view of one source file.
type ImportContext struct {
	// Target is the delivery profile requested by Config.Target.
	Target string
	// Path is the source's path under the asset root, with forward slashes.
	Path string
	// GUID is the source's GUID, from its .meta file.
	GUID assets.GUID
	// Source is the file's bytes.
	Source []byte
	// Settings is the .meta file's "settings" object, or empty.
	Settings jsontext.Value
	// Limits is the limits table to check counts and sizes against.
	Limits assets.Limits

	read     func(p string) ([]byte, error)
	source   func(g assets.GUID) (string, bool) // GUID -> source path; set by the Baker
	outputs  []Output
	deps     map[string]string // path -> sha256 hex, "" when it could not be read
	warnings []Warning
}

// NewImportContext returns a context for running an importer outside a
// [Baker]: in tests, fuzzing and tools. read serves the other files the
// importer reads, by asset-root path; nil refuses every read. Limits
// defaults to [assets.DefaultLimits].
func NewImportContext(path string, guid assets.GUID, src []byte, settings jsontext.Value, lim assets.Limits, read func(p string) ([]byte, error)) *ImportContext {
	if lim == (assets.Limits{}) {
		lim = assets.DefaultLimits()
	}
	if read == nil {
		read = func(p string) ([]byte, error) {
			return nil, fmt.Errorf("%w: %s: no files to read", assets.ErrNotFound, p)
		}
	}
	return &ImportContext{Path: path, GUID: guid, Source: src, Settings: settings, Limits: lim, read: read, deps: map[string]string{}}
}

// Outputs returns the assets emitted so far, in emit order.
func (c *ImportContext) Outputs() []Output { return c.outputs }

// Warnings returns the warnings recorded so far.
func (c *ImportContext) Warnings() []string { return warningMessages(c.warnings) }

// Deps returns the asset-root paths read so far, sorted, with those that
// could not be read.
func (c *ImportContext) Deps() []string { return sortedKeys(c.deps) }

// DecodeSettings decodes Settings into v, which holds the defaults. An
// unknown setting is an error, so a typo in a .meta file is not silently
// ignored.
func (c *ImportContext) DecodeSettings(v any) error {
	if len(c.Settings) == 0 {
		return nil
	}
	if err := json.Unmarshal(c.Settings, v, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%w: %s.meta settings: %v", assets.ErrUnsupported, c.Path, err)
	}
	return nil
}

// Resolve returns the asset-root path that ref, as written in c's source,
// names: relative to the source's directory, or to the root if it starts
// with '/'. It refuses paths that leave the root.
func (c *ImportContext) Resolve(ref string) (string, error) {
	return resolvePath(c.Path, ref)
}

func resolvePath(from, ref string) (string, error) {
	var p string
	if strings.HasPrefix(ref, "/") {
		p = path.Clean(strings.TrimPrefix(ref, "/"))
	} else {
		p = path.Join(path.Dir(from), ref)
	}
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsAny(ref, "\\\x00") {
		return "", fmt.Errorf("%w: path %q leaves the asset root", assets.ErrUnsupported, ref)
	}
	return p, nil
}

// ReadFile reads another file under the asset root (an include, an
// external glTF buffer or image) and records it as a dependency: when it
// changes, or appears if it is missing, this source re-bakes. p is an
// asset-root path; see Resolve.
func (c *ImportContext) ReadFile(p string) ([]byte, error) {
	b, err := c.read(p)
	if err != nil {
		c.deps[p] = ""
		return nil, err
	}
	sum := sha256.Sum256(b)
	c.deps[p] = hex.EncodeToString(sum[:])
	return b, nil
}

// ReadSource reads the source file whose GUID is g (a prefab a scene
// instances) and records it and its .meta as dependencies, so a change to
// either re-bakes this source, and so does a new source with an unknown
// GUID. Outside a [Baker] every GUID is unknown.
func (c *ImportContext) ReadSource(g assets.GUID) (string, []byte, error) {
	var p string
	ok := false
	if c.source != nil {
		p, ok = c.source(g)
	}
	if !ok {
		c.deps[guidDep(g)] = ""
		return "", nil, assets.NotFound(g)
	}
	if _, err := c.ReadFile(p + MetaExt); err != nil {
		return "", nil, err
	}
	b, err := c.ReadFile(p)
	if err != nil {
		return "", nil, err
	}
	return p, b, nil
}

// guidDep is the dependency on a GUID that no source has. No asset-root
// path starts with a slash.
func guidDep(g assets.GUID) string { return "/" + g.String() }

// GUIDOf returns the GUID that Emit gives the sub-asset of kind and name;
// "" names the source's own asset.
func (c *ImportContext) GUIDOf(kind assets.Kind, name string) assets.GUID {
	if name == "" {
		return c.GUID
	}
	return assets.DeriveGUID(c.GUID, kind, name)
}

// Emit adds a baked asset. The source's main asset has name ""; sub-assets
// (the meshes of a .glb) have a name unique within the source, and their
// GUID is derived from the source GUID, kind and name, so it is the same
// on every re-import. It returns the asset's GUID.
func (c *ImportContext) Emit(name string, a assets.Asset) assets.GUID {
	g := c.GUIDOf(a.Kind(), name)
	data, err := assets.Encode(g, a)
	if err != nil {
		panic(err) // every assets.Asset of this package encodes
	}
	c.outputs = append(c.outputs, Output{GUID: g, Kind: a.Kind(), Name: name, Data: data})
	return g
}

// Warn records a warning: something the importer converted, dropped or
// could not honour (§15.15: convert where possible or fail loudly).
func (c *ImportContext) Warn(format string, args ...any) {
	c.warnings = append(c.warnings, Warning{Code: ImporterWarning, Element: "source", Reason: fmt.Sprintf(format, args...), Action: "Review the importer settings and correct the source."})
}

// RawImporter bakes files as they are, as [assets.Blob]s, for data whose
// format belongs to another plugin that has no importer of its own. The
// world plugin has one for its scene and prefab files (an
// [assets.Importer], run through [Adapt]), which writes
// [assets.KindScene] containers.
type RawImporter struct {
	Exts []string
}

// Name implements [Importer].
func (RawImporter) Name() string { return "raw" }

// Version implements [Importer].
func (RawImporter) Version() int { return 1 }

// Extensions implements [Importer].
func (r RawImporter) Extensions() []string { return r.Exts }

// Import implements [Importer].
func (RawImporter) Import(_ context.Context, in *ImportContext) error {
	in.Emit("", &assets.Blob{Data: in.Source})
	return nil
}

// DefaultImporters returns the importers of this package: textures, WGSL
// shaders, materials, MaterialX documents, glTF models, Alembic caches, HDR
// skies, WAV clips, Ogg Vorbis streams, OpenVDB volumes and .cube colour
// tables.
func DefaultImporters() []Importer {
	return []Importer{TextureImporter{}, KTX2Importer{}, ShaderImporter{}, MaterialImporter{}, MaterialXImporter{}, GLTFImporter{}, AlembicImporter{}, HDRImporter{}, WAVImporter{}, OggImporter{}, VDBImporter{}, CubeImporter{}}
}

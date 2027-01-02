package assets

import "context"

// Importer bakes source files of a format that belongs to another plugin
// than the asset plugin: the world plugin's scenes and prefabs. Plugins
// never import each other (rule T4), so such an importer is written
// against this interface, and the bake library (plugins/assets/bake) runs
// it like one of its own through bake.Adapt, which the composition root
// calls.
//
// An importer must be deterministic: the same source, settings and
// dependencies give the same bytes on every machine (rule W9).
type Importer interface {
	// Name identifies the importer in .meta files and the bake cache key.
	Name() string
	// Version is part of the bake cache key; it changes whenever the
	// output would, so an importer change re-bakes.
	Version() int
	// Extensions lists the lower-case file extensions it imports, with the
	// dot (".scene").
	Extensions() []string
	// Import reads the source and emits its assets with in.Emit.
	Import(ctx context.Context, in ImportInput) error
}

// ImportInput is an [Importer]'s view of one source file.
type ImportInput interface {
	// Path is the source's path under the asset root, with forward
	// slashes.
	Path() string
	// GUID is the source's GUID, from its .meta file.
	GUID() GUID
	// Source is the file's bytes.
	Source() []byte
	// Settings is the .meta file's "settings" object as JSON, or empty.
	Settings() []byte
	// ReadSource reads the source file whose GUID is g (a prefab that a
	// scene instances) and returns its asset-root path and bytes. The file
	// and its .meta become dependencies: when either changes, this source
	// re-bakes. A GUID no source has fails with [ErrNotFound].
	ReadSource(g GUID) (path string, data []byte, err error)
	// Emit adds a baked asset and returns its GUID. The source's own asset
	// has name ""; sub-assets have a name unique within the source and a
	// GUID derived from the source's ([DeriveGUID]).
	Emit(name string, a Asset) GUID
	// Warn records something the importer converted, dropped or repaired.
	Warn(format string, args ...any)
}

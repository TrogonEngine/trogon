package bake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake/vfs"
)

// Config configures a [Baker].
type Config struct {
	// Root is the asset root directory (the assets:// tree). Every file
	// access is confined to it with os.Root (rule W11).
	Root string
	// CacheDir holds the bake cache; empty means Root/.engine/bake, which
	// the watcher ignores because it is hidden.
	CacheDir string
	// Importers bake the sources; nil means [DefaultImporters].
	Importers []Importer
	// Limits; zero means [assets.DefaultLimits].
	Limits assets.Limits
	// Log receives bake warnings; nil means slog.Default().
	Log *slog.Logger
}

// Problem is something wrong with the asset tree that does not stop the
// rest of it from baking: a duplicate GUID, an orphaned .meta, a bad
// .meta, paths that differ only in case or are not NFC (§15.15).
type Problem struct {
	Path string
	Msg  string
}

func (p Problem) String() string { return p.Path + ": " + p.Msg }

// source is one source file and the outputs of its last bake.
type source struct {
	path string
	guid assets.GUID
	imp  Importer
	meta *Meta

	mu       sync.Mutex // held while baking
	current  bool       // baked since the last change
	outputs  map[assets.GUID]string
	order    []manifestOutput // outputs in emit order
	deps     []string
	warnings []string
	err      error // last bake error
}

// Baker is the in-process bake library (§11): it owns an asset root,
// gives every source a GUID through its .meta sidecar, bakes sources with
// importers into a content-addressed cache, and serves the baked bytes by
// GUID. It implements the asset plugin's Source and ChangeSource, which is
// how a dev build loads the same baked formats as a release build through
// one runtime loader. cmd/assetbake will be a thin command over it.
//
// Methods are safe for concurrent use; a source bakes on one goroutine at
// a time.
type Baker struct {
	cfg   Config
	root  *os.Root
	fs    *vfs.FS // root's files, exact-case and NFC on every OS
	cache cache
	log   *slog.Logger
	byExt map[string]Importer

	mu         sync.Mutex
	sources    map[string]*source         // by path
	byGUID     map[assets.GUID]*source    // source GUIDs
	outIndex   map[assets.GUID]*source    // output GUIDs
	dependents map[string]map[string]bool // dependency path -> source paths
	problems   []Problem
}

// Open opens the asset root, scans it and creates missing .meta files. It
// does not bake: sources bake on first use, or with [Baker.BakeAll].
func Open(cfg Config) (*Baker, error) {
	if cfg.Limits == (assets.Limits{}) {
		cfg.Limits = assets.DefaultLimits()
	}
	if cfg.Importers == nil {
		cfg.Importers = DefaultImporters()
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join(cfg.Root, ".engine", "bake")
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	root, err := os.OpenRoot(cfg.Root)
	if err != nil {
		return nil, err
	}
	b := &Baker{
		cfg:        cfg,
		root:       root,
		fs:         vfs.New(root.FS()),
		cache:      cache{dir: cfg.CacheDir},
		log:        log,
		byExt:      map[string]Importer{},
		sources:    map[string]*source{},
		byGUID:     map[assets.GUID]*source{},
		outIndex:   map[assets.GUID]*source{},
		dependents: map[string]map[string]bool{},
	}
	for _, imp := range cfg.Importers {
		for _, e := range imp.Extensions() {
			b.byExt[strings.ToLower(e)] = imp
		}
	}
	if err := b.Scan(); err != nil {
		_ = root.Close()
		return nil, err
	}
	return b, nil
}

// Close releases the asset root.
func (b *Baker) Close() error { return b.root.Close() }

// WatchRoot returns the asset root directory.
func (b *Baker) WatchRoot() string { return b.cfg.Root }

// importerFor returns the importer of p by its longest matching extension.
func (b *Baker) importerFor(p string) Importer { return importerByExt(b.byExt, p) }

func (b *Baker) importerNamed(name string) Importer {
	for _, imp := range b.cfg.Importers {
		if imp.Name() == name {
			return imp
		}
	}
	return nil
}

// hidden reports paths the baker skips: hidden files and directories
// (".engine", ".git") and editor backups, as the watcher does.
func hidden(p string) bool {
	for el := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(el, ".") {
			return true
		}
	}
	base := path.Base(p)
	return strings.HasSuffix(base, "~") || strings.HasSuffix(base, ".swp") || strings.HasSuffix(base, ".tmp") || base == "4913"
}

// Scan walks the asset root, registers every source an importer handles,
// creates missing .meta files and records problems. It is called by Open;
// call it again after changes the watcher did not see.
func (b *Baker) Scan() error {
	b.fs.Forget(".")
	files, metas, err := walkTree(b.root.FS())
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.problems = nil
	b.mu.Unlock()
	for _, pr := range PathProblems(append(slices.Clone(files), metas...)) {
		b.problem(pr.Path, pr.Msg)
	}
	for _, p := range files {
		if b.importerFor(p) == nil {
			continue
		}
		if _, err := b.addSource(p); err != nil {
			b.problem(p, err.Error())
		}
	}
	for _, m := range metas {
		if !slices.Contains(files, strings.TrimSuffix(m, MetaExt)) {
			b.problem(m, "orphaned .meta: its source file is missing")
		}
	}
	return nil
}

func (b *Baker) problem(p, msg string) {
	b.mu.Lock()
	b.problems = append(b.problems, Problem{Path: p, Msg: msg})
	b.mu.Unlock()
	b.log.Warn("bake: "+msg, "path", p)
}

// Problems returns what the last scan found wrong.
func (b *Baker) Problems() []Problem {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.problems)
}

// addSource registers p, reading or creating its .meta. A source already
// registered has its .meta re-read; a changed GUID re-registers it.
func (b *Baker) addSource(p string) (*source, error) {
	imp := b.importerFor(p)
	m, _, _, err := readOrCreateMeta(b.root, b.fs, p, imp.Name())
	if err != nil {
		return nil, fmt.Errorf("%s.meta: %w", p, err)
	}
	if m.Importer != "" && m.Importer != imp.Name() {
		named := b.importerNamed(m.Importer)
		if named == nil {
			return nil, fmt.Errorf("%s.meta names importer %q, which is not registered", p, m.Importer)
		}
		imp = named
	}
	b.mu.Lock()
	old, ok := b.sources[p]
	b.mu.Unlock()
	if ok && old.guid == m.GUID {
		old.mu.Lock()
		old.meta, old.imp, old.current = m, imp, false
		old.mu.Unlock()
		return old, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ok {
		b.removeLocked(old)
	}
	if other, ok := b.byGUID[m.GUID]; ok && other.path != p {
		return nil, fmt.Errorf("duplicate GUID %s, also in %s.meta (a copied .meta?); give one a new GUID", m.GUID, other.path)
	}
	s := &source{path: p, guid: m.GUID, imp: imp, meta: m, outputs: map[assets.GUID]string{}}
	b.sources[p] = s
	b.byGUID[m.GUID] = s
	return s, nil
}

// removeLocked unregisters s and its outputs.
func (b *Baker) removeLocked(s *source) {
	delete(b.sources, s.path)
	if b.byGUID[s.guid] == s {
		delete(b.byGUID, s.guid)
	}
	for g := range s.outputs {
		if b.outIndex[g] == s {
			delete(b.outIndex, g)
		}
	}
	for _, d := range s.deps {
		delete(b.dependents[d], s.path)
	}
}

// GUIDOf returns the GUID of the source at path p.
func (b *Baker) GUIDOf(p string) (assets.GUID, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s, ok := b.sources[p]; ok {
		return s.guid, true
	}
	return assets.GUID{}, false
}

// sourcePath returns the path of the source whose GUID is g.
func (b *Baker) sourcePath(g assets.GUID) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s, ok := b.byGUID[g]; ok {
		return s.path, true
	}
	return "", false
}

// Result describes one source's bake.
type Result struct {
	Path     string
	GUID     assets.GUID
	Outputs  []Output // Data is nil; read it with Open
	Warnings []string
	Cached   bool // served from the cache without importing
}

// Bake bakes the source at path p if it changed since its last bake, and
// returns its outputs.
func (b *Baker) Bake(ctx context.Context, p string) (*Result, error) {
	b.mu.Lock()
	s, ok := b.sources[p]
	b.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%w: no source %s", assets.ErrNotFound, p)
	}
	return b.ensure(ctx, s)
}

// BakeAll bakes every source and returns the joined errors of those that
// failed. The others are baked either way.
func (b *Baker) BakeAll(ctx context.Context) error {
	var errs []error
	for _, s := range b.allSources() {
		if _, err := b.ensure(ctx, s); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.path, err))
		}
	}
	return errors.Join(errs...)
}

func (b *Baker) allSources() []*source {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*source, 0, len(b.sources))
	for _, s := range b.sources {
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y *source) int { return strings.Compare(x.path, y.path) })
	return out
}

// ensure bakes s unless it is current, under s's lock.
func (b *Baker) ensure(ctx context.Context, s *source) (*Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cached := true
	if !s.current {
		var err error
		cached, err = b.bake(ctx, s)
		if err != nil {
			s.err = err
			return nil, err
		}
		s.current, s.err = true, nil
	}
	r := &Result{Path: s.path, GUID: s.guid, Warnings: s.warnings, Cached: cached}
	for _, o := range s.order {
		r.Outputs = append(r.Outputs, Output{GUID: o.GUID, Kind: o.Kind, Name: o.Name})
	}
	return r, nil
}

// bake imports s, or takes its outputs from the cache, and indexes them.
// s.mu is held.
func (b *Baker) bake(ctx context.Context, s *source) (cached bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	src, err := b.readFile(s.path)
	if err != nil {
		return false, err
	}
	key, err := bakeKey(s.imp, s.guid, s.meta.Settings, src)
	if err != nil {
		return false, err
	}
	m, err := b.cache.readManifest(key)
	if err == nil && b.manifestValid(m) {
		b.index(s, m)
		return true, nil
	}

	in := NewImportContext(s.path, s.guid, src, s.meta.Settings, b.cfg.Limits, b.readFile)
	in.source = b.sourcePath
	if err := s.imp.Import(ctx, in); err != nil {
		// The failed import's reads are still dependencies: fixing an
		// include must re-bake the shader that failed on it.
		b.indexDeps(s, in.deps)
		return false, fmt.Errorf("bake %s: %w", s.path, err)
	}
	m = &manifest{SchemaVersion: ManifestSchemaVersion, Source: s.path, Importer: s.imp.Name(), Version: s.imp.Version(), Warnings: in.warnings}
	seen := map[assets.GUID]bool{}
	for _, o := range in.outputs {
		if seen[o.GUID] {
			return false, fmt.Errorf("bake %s: importer emitted %s twice", s.path, o.GUID)
		}
		seen[o.GUID] = true
		sum, err := b.cache.writeObject(o.Data)
		if err != nil {
			return false, err
		}
		m.Outputs = append(m.Outputs, manifestOutput{GUID: o.GUID, Kind: o.Kind, Name: o.Name, Object: sum})
	}
	for _, p := range sortedKeys(in.deps) {
		m.Deps = append(m.Deps, manifestDep{Path: p, SHA256: in.deps[p]})
	}
	if err := b.cache.writeManifest(key, m); err != nil {
		return false, err
	}
	for _, w := range in.warnings {
		b.log.Warn("bake: "+w, "path", s.path)
	}
	b.index(s, m)
	return false, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// manifestValid reports whether every dependency still has its recorded
// hash and every object is present.
func (b *Baker) manifestValid(m *manifest) bool {
	for _, d := range m.Deps {
		data, err := b.readFile(d.Path)
		if err != nil {
			return false
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != d.SHA256 {
			return false
		}
	}
	for _, o := range m.Outputs {
		if _, err := os.Stat(b.cache.objectPath(o.Object)); err != nil {
			return false
		}
	}
	return true
}

// index records s's outputs and dependencies from m. s.mu is held.
func (b *Baker) index(s *source, m *manifest) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for g := range s.outputs {
		if b.outIndex[g] == s {
			delete(b.outIndex, g)
		}
	}
	s.outputs = map[assets.GUID]string{}
	s.order = nil
	for _, o := range m.Outputs {
		if other, ok := b.outIndex[o.GUID]; ok && other != s {
			b.problems = append(b.problems, Problem{Path: s.path, Msg: fmt.Sprintf("output %s is also baked by %s", o.GUID, other.path)})
			continue
		}
		s.outputs[o.GUID] = o.Object
		s.order = append(s.order, o)
		b.outIndex[o.GUID] = s
	}
	s.warnings = m.Warnings
	deps := map[string]string{}
	for _, d := range m.Deps {
		deps[d.Path] = d.SHA256
	}
	b.indexDepsLocked(s, deps)
}

func (b *Baker) indexDeps(s *source, deps map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.indexDepsLocked(s, deps)
}

func (b *Baker) indexDepsLocked(s *source, deps map[string]string) {
	for _, d := range s.deps {
		delete(b.dependents[d], s.path)
	}
	s.deps = sortedKeys(deps)
	for _, d := range s.deps {
		if b.dependents[d] == nil {
			b.dependents[d] = map[string]bool{}
		}
		b.dependents[d][s.path] = true
	}
}

// readFile reads the file at the asset-root path p, exact-case (vfs.FS).
func (b *Baker) readFile(p string) ([]byte, error) {
	st, err := b.fs.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.Size() > b.cfg.Limits.MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes", assets.ErrLimit, p, st.Size())
	}
	return b.fs.ReadFile(p)
}

// Open returns the baked bytes of the asset g, baking its source first if
// needed. It implements the asset plugin's Source.
func (b *Baker) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	s := b.owner(g)
	if s == nil {
		// A sub-asset of a source not baked yet: bake the rest to find it.
		for _, s := range b.allSources() {
			s.mu.Lock()
			fresh := s.current
			s.mu.Unlock()
			if !fresh {
				_, _ = b.ensure(ctx, s)
			}
		}
		if s = b.owner(g); s == nil {
			return nil, assets.NotFound(g)
		}
	}
	if _, err := b.ensure(ctx, s); err != nil {
		return nil, err
	}
	s.mu.Lock()
	sum, ok := s.outputs[g]
	s.mu.Unlock()
	if !ok {
		return nil, assets.NotFound(g)
	}
	return b.cache.readObject(sum)
}

func (b *Baker) owner(g assets.GUID) *source {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s, ok := b.outIndex[g]; ok {
		return s
	}
	return b.byGUID[g]
}

// Changed re-bakes what the changed paths affect and returns the GUIDs
// whose baked bytes changed, sorted. A changed source re-bakes; a changed
// .meta re-reads its settings and GUID; a changed dependency (an include,
// an external image) re-bakes every source that read it; a new file gets
// a .meta; a removed source's outputs are reported so their reloads fail
// and keep the last good version. It implements the asset plugin's
// ChangeSource.
func (b *Baker) Changed(ctx context.Context, paths []string) ([]assets.GUID, error) {
	type before struct {
		s      *source
		outs   map[assets.GUID]string
		failed bool // its last bake failed
	}
	affected := map[string]before{}
	snapshot := func(s *source) {
		if _, ok := affected[s.path]; ok {
			return
		}
		s.mu.Lock()
		affected[s.path] = before{s, maps(s.outputs), s.err != nil}
		s.current = false
		s.mu.Unlock()
	}
	changed := map[assets.GUID]bool{}
	var errs []error
	for _, p := range paths {
		b.fs.Forget(p) // a rename in case only changes no name the cache misses
	}
	for _, p := range paths {
		if hidden(p) {
			continue
		}
		srcPath := strings.TrimSuffix(p, MetaExt)
		b.mu.Lock()
		var deps []*source
		for sp := range b.dependents[p] {
			if s, ok := b.sources[sp]; ok {
				deps = append(deps, s)
			}
		}
		old, known := b.sources[srcPath]
		b.mu.Unlock()
		for _, s := range deps {
			snapshot(s)
		}
		if b.importerFor(srcPath) == nil {
			continue
		}
		if _, err := b.fs.Stat(srcPath); isNotExist(err) {
			if known {
				// Removed: its outputs can no longer load.
				old.mu.Lock()
				for g := range old.outputs {
					changed[g] = true
				}
				old.mu.Unlock()
				changed[old.guid] = true
				b.mu.Lock()
				b.removeLocked(old)
				b.mu.Unlock()
			}
			continue
		}
		if known {
			snapshot(old)
		}
		s, err := b.addSource(srcPath)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if known && s != old {
			// The .meta now holds another GUID: every old output is gone.
			old.mu.Lock()
			for g := range old.outputs {
				changed[g] = true
			}
			old.mu.Unlock()
		}
		snapshot(s)
	}
	for _, p := range sortedKeys(affected) {
		bf := affected[p]
		_, err := b.ensure(ctx, bf.s)
		bf.s.mu.Lock()
		after := maps(bf.s.outputs)
		bf.s.mu.Unlock()
		if err != nil {
			errs = append(errs, err)
			// Report the outputs anyway: their reloads fail with the bake
			// error and keep the last good version, and the error shows.
			for g := range bf.outs {
				changed[g] = true
			}
			changed[bf.s.guid] = true
			continue
		}
		for g, sum := range after {
			// After a failed bake, report every output even if its bytes
			// are the last good ones: their reloads failed, and the
			// registry clears the error only on a reload.
			if bf.outs[g] != sum || bf.failed {
				changed[g] = true
			}
		}
		for g := range bf.outs {
			if _, ok := after[g]; !ok {
				changed[g] = true
			}
		}
	}
	out := make([]assets.GUID, 0, len(changed))
	for g := range changed {
		out = append(out, g)
	}
	slices.SortFunc(out, assets.GUID.Compare)
	return out, errors.Join(errs...)
}

func maps(m map[assets.GUID]string) map[assets.GUID]string {
	out := make(map[assets.GUID]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Export bakes everything and writes each output as "<guid>.g3b" into dir,
// the layout the plugin's DirSource reads: a release build's assets until
// the .pak arrives (M6).
func (b *Baker) Export(ctx context.Context, dir string) error {
	if err := b.BakeAll(ctx); err != nil {
		return err
	}
	for _, s := range b.allSources() {
		s.mu.Lock()
		outs := maps(s.outputs)
		s.mu.Unlock()
		for g, sum := range outs {
			data, err := b.cache.readObject(sum)
			if err != nil {
				return err
			}
			if err := writeFileAtomic(filepath.Join(dir, g.String()+".g3b"), data); err != nil {
				return err
			}
		}
	}
	return nil
}

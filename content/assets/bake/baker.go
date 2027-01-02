package bake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Config configures a [Baker].
type Config struct {
	// Root is the asset root directory (the assets:// tree). Every file
	// access is confined to it with os.Root (rule W11).
	Root string
	// CacheDir holds the bake cache; empty means Root/.engine/bake, which
	// the watcher ignores because it is hidden.
	CacheDir string
	// Target names the delivery profile seen by importers. Empty selects
	// the default profile. Different targets never share bake manifests.
	Target string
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

	mu       sync.Mutex             // held while baking
	current  bool                   // baked since the last change
	reimport bool                   // a cached object was damaged: skip the manifest once
	outputs  map[assets.GUID]string // immutable once published by index
	order    []manifestOutput       // outputs in emit order
	deps     []string
	warnings []Warning
	err      error // last bake error
	metaErr  error // failed sidecar read, cleared only by successful registration

	listed bool // its outputs are in outIndex or parts; held by Baker.mu
}

// Baker is the in-process bake library (§11): it owns an asset root,
// gives every source a GUID through its .meta sidecar, bakes sources with
// importers into a content-addressed cache, and serves the baked bytes by
// GUID. It implements the asset plugin's Source and ChangeSource, which is
// how a dev build loads the same baked formats as a release build through
// one runtime loader. cmd/assetbake will be a thin command over it.
//
// Methods are safe for concurrent use; a source bakes on one goroutine at
// a time, and different sources at the same time.
type Baker struct {
	cfg   Config
	root  *os.Root
	fs    *vfs.FS // root's files, exact-case and NFC on every OS
	cache cache
	log   *slog.Logger
	byExt map[string]Importer
	// workers is the number of sources that BakeAll bakes at a time.
	workers int

	mu         sync.Mutex
	sources    map[string]*source         // by path
	byGUID     map[assets.GUID]*source    // source GUIDs
	outIndex   map[assets.GUID]*source    // output GUIDs
	parts      map[assets.GUID]*source    // outputs of sources not baked yet, as listed
	dependents map[string]map[string]bool // dependency -> source paths, of the last bakes
	reading    map[string]map[string]bool // the same, of the bakes that run now
	refused    map[assets.GUID][]string   // paths whose GUID another source had
	problems   []Problem

	listing sync.Mutex // held while listing a source, so that each is listed once
}

// maxWorkers bounds the memory of a bake: each worker can hold a whole model
// or decoded image. Four keep a computer busy, since the encoders of large
// textures use several goroutines themselves.
const maxWorkers = 4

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
		workers:    min(runtime.GOMAXPROCS(0), maxWorkers),
		sources:    map[string]*source{},
		byGUID:     map[assets.GUID]*source{},
		outIndex:   map[assets.GUID]*source{},
		parts:      map[assets.GUID]*source{},
		dependents: map[string]map[string]bool{},
		reading:    map[string]map[string]bool{},
		refused:    map[assets.GUID][]string{},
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
		if _, ok := slices.BinarySearch(files, strings.TrimSuffix(m, MetaExt)); !ok {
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
		b.mu.Lock() // for list, which reads them without waiting for a bake
		old.meta, old.imp, old.listed = m, imp, false
		b.mu.Unlock()
		old.current, old.metaErr = false, nil
		old.mu.Unlock()
		return old, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if other, ok := b.byGUID[m.GUID]; ok && other.path != p && b.holds(other) {
		if !slices.Contains(b.refused[m.GUID], p) {
			b.refused[m.GUID] = append(b.refused[m.GUID], p)
		}
		return nil, fmt.Errorf("duplicate GUID %s, also in %s.meta (a copied .meta?); give one a new GUID", m.GUID, other.path)
	}
	if ok {
		b.removeLocked(old)
	}
	s := &source{path: p, guid: m.GUID, imp: imp, meta: m}
	b.sources[p] = s
	b.byGUID[m.GUID] = s
	return s, nil
}

// takeRefused returns the paths that wanted the GUID g, and forgets them.
func (b *Baker) takeRefused(g assets.GUID) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.refused[g]
	delete(b.refused, g)
	return out
}

// holds reports whether s is still on disk with its GUID. A source that was
// moved, or got another .meta, leaves its GUID to the path that has it now.
func (b *Baker) holds(s *source) bool {
	if _, err := b.fs.Stat(s.path); isNotExist(err) {
		return false
	}
	data, err := b.fs.ReadFile(s.path + MetaExt)
	if err != nil {
		return !isNotExist(err)
	}
	m, err := ParseMeta(data)
	return err != nil || m.GUID == s.guid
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
	maps.DeleteFunc(b.parts, func(_ assets.GUID, o *source) bool { return o == s })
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
	s.mu.Lock()
	defer s.mu.Unlock()
	cached, err := b.ensureLocked(ctx, s)
	if err != nil {
		return nil, err
	}
	r := &Result{Path: s.path, GUID: s.guid, Warnings: warningMessages(s.warnings), Cached: cached}
	r.Outputs = slices.Grow(r.Outputs, len(s.order))
	for _, o := range s.order {
		r.Outputs = append(r.Outputs, Output{GUID: o.GUID, Kind: o.Kind, Name: o.Name})
	}
	return r, nil
}

// BakeAll bakes every source, several at a time, and returns the joined
// errors of those that failed, in source order. The others are baked either
// way.
func (b *Baker) BakeAll(ctx context.Context) error {
	return b.bakeSources(ctx, b.allSources())
}

// BakePaths does what [Baker.BakeAll] does for the sources at paths.
func (b *Baker) BakePaths(ctx context.Context, paths []string) error {
	sources := make([]*source, len(paths))
	b.mu.Lock()
	for i, p := range paths {
		sources[i] = b.sources[p]
	}
	b.mu.Unlock()
	if i := slices.Index(sources, nil); i >= 0 {
		return fmt.Errorf("%w: no source %s", assets.ErrNotFound, paths[i])
	}
	return b.bakeSources(ctx, sources)
}

func (b *Baker) bakeSources(ctx context.Context, sources []*source) error {
	errs := make([]error, len(sources))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(b.workers, len(sources)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(sources); i = int(next.Add(1)) - 1 {
				if _, err := b.ensure(ctx, sources[i]); err != nil {
					errs[i] = fmt.Errorf("%s: %w", sources[i].path, err)
				}
			}
		})
	}
	wg.Wait()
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

// ensure returns a read-only snapshot of the baked object hashes. Opening
// one sub-asset needs no copy of its siblings' metadata or warnings.
func (b *Baker) ensure(ctx context.Context, s *source) (map[assets.GUID]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := b.ensureLocked(ctx, s); err != nil {
		return nil, err
	}
	return s.outputs, nil
}

// ensureLocked bakes s unless it is current and reports whether the
// importer was skipped. The caller holds s.mu.
func (b *Baker) ensureLocked(ctx context.Context, s *source) (bool, error) {
	if s.metaErr != nil {
		s.err = s.metaErr
		return false, s.err
	}
	if s.current {
		return true, nil
	}
	cached, err := b.bake(ctx, s)
	s.current, s.err = err == nil, err
	return cached, err
}

// bake imports s, or takes its outputs from the cache, and indexes them.
// s.mu is held.
func (b *Baker) bake(ctx context.Context, s *source) (cached bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	defer b.doneReading(s)
	src, err := b.readFile(s.path)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	key, err := bakeKey(b.cfg.Target, b.cfg.Limits, s.imp, s.guid, s.path, s.meta.Settings, src)
	if err != nil {
		return false, err
	}
	if !s.reimport {
		m, err := b.cache.readManifest(key)
		if err == nil && b.manifestValid(s, m) {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			b.index(s, m)
			return true, nil
		}
	}

	if err := ctx.Err(); err != nil {
		return false, err
	}
	in := NewImportContext(s.path, s.guid, src, s.meta.Settings, b.cfg.Limits, func(p string) ([]byte, error) {
		b.nowReading(s, p)
		return b.readFile(p)
	})
	in.source = func(g assets.GUID) (string, bool) {
		b.nowReading(s, guidDep(g))
		return b.sourcePath(g)
	}
	in.Target = b.cfg.Target
	err = s.imp.Import(ctx, in)
	// Interrupted reads are incomplete. Preserve the last dependency set
	// even if the importer returned success or emitted some outputs.
	if canceled := ctx.Err(); canceled != nil {
		return false, canceled
	}
	if err != nil {
		// The failed import's reads are still dependencies: fixing an
		// include, or adding a missing one, must re-bake the shader that
		// failed on it.
		b.indexDeps(s, in.deps)
		return false, fmt.Errorf("bake %s: %w", s.path, err)
	}
	m := &manifest{SchemaVersion: ManifestSchemaVersion, Source: s.path, Importer: s.imp.Name(), Version: s.imp.Version(), Warnings: in.warnings}
	seen := map[assets.GUID]bool{}
	for _, o := range in.outputs {
		if seen[o.GUID] {
			return false, fmt.Errorf("bake %s: importer emitted %s twice", s.path, o.GUID)
		}
		seen[o.GUID] = true
		if err := ctx.Err(); err != nil {
			return false, err
		}
		sum, err := b.cache.writeObject(o.Data)
		if err != nil {
			return false, err
		}
		m.Outputs = append(m.Outputs, manifestOutput{GUID: o.GUID, Kind: o.Kind, Name: o.Name, Object: sum})
	}
	for _, p := range sortedKeys(in.deps) {
		m.Deps = append(m.Deps, manifestDep{Path: p, SHA256: in.deps[p]})
	}
	if err := b.cache.writeManifest(ctx, key, m); err != nil {
		return false, err
	}
	// The manifest rename commits the bake. Complete indexing even if a
	// cancellation arrives immediately afterwards.
	s.reimport = false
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

// manifestValid reports whether m is a bake of s by its current importer
// whose dependencies all still have their recorded hashes, or are still
// missing, and whose objects are all present. A damaged manifest fails
// these checks and the source is imported again: its outputs must have the
// GUIDs Emit derives and name well-formed objects. Object bytes are checked
// when read.
func (b *Baker) manifestValid(s *source, m *manifest) bool {
	if m.Source != s.path || m.Importer != s.imp.Name() || m.Version != s.imp.Version() {
		return false
	}
	for _, o := range m.Outputs {
		want := s.guid
		if o.Name != "" {
			want = assets.DeriveGUID(s.guid, o.Kind, o.Name)
		}
		if o.GUID != want || !validSum(o.Object) {
			return false
		}
	}
	for _, d := range m.Deps {
		b.nowReading(s, d.Path)
		if id, ok := strings.CutPrefix(d.Path, "/"); ok {
			g, err := assets.ParseGUID(id)
			if _, known := b.sourcePath(g); err != nil || known {
				return false
			}
			continue
		}
		data, err := b.readFile(d.Path)
		if d.SHA256 == "" && isNotExist(err) {
			continue
		}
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
	// A release build must see the same diagnostics on a cache hit.
	for _, w := range m.Warnings {
		b.log.Warn("bake: "+w.Reason, "path", s.path, "code", w.Code)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for g := range s.outputs {
		if b.outIndex[g] == s {
			delete(b.outIndex, g)
		}
	}
	// Changed and object can still be reading the previous snapshot.
	outputs := make(map[assets.GUID]string, len(m.Outputs))
	s.order = make([]manifestOutput, 0, len(m.Outputs))
	for _, o := range m.Outputs {
		if other, ok := b.outIndex[o.GUID]; ok && other != s {
			// The first path keeps it, so the order of the bakes is no matter.
			first, second := other, s
			if s.path < other.path {
				first, second = s, other
			}
			b.problems = append(b.problems, Problem{Path: second.path, Msg: fmt.Sprintf("output %s is also baked by %s", o.GUID, first.path)})
			if first == other {
				continue
			}
		}
		outputs[o.GUID] = o.Object
		s.order = append(s.order, o)
		b.outIndex[o.GUID] = s
	}
	s.outputs, s.listed = outputs, true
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

// nowReading notes that the running bake of s depends on d, before it reads
// d: a change from here on may come too late for the bake, and Changed then
// waits for it and bakes again.
func (b *Baker) nowReading(s *source, d string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reading[d] == nil {
		b.reading[d] = map[string]bool{}
	}
	b.reading[d][s.path] = true
}

// doneReading forgets what nowReading noted for s. Its bake has ended and
// put what counts into dependents.
func (b *Baker) doneReading(s *source) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for d, by := range b.reading {
		delete(by, s.path)
		if len(by) == 0 {
			delete(b.reading, d)
		}
	}
}

// readersOf returns the sources that depend on d, in their last bake or in
// one that runs now.
func (b *Baker) readersOf(d string) []*source {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []*source
	for _, by := range []map[string]bool{b.dependents[d], b.reading[d]} {
		for p := range by {
			if s, ok := b.sources[p]; ok {
				out = append(out, s)
			}
		}
	}
	return out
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
		// A sub-asset of a source not baked yet.
		if s = b.findPart(ctx, g); s != nil {
			if _, err := b.ensure(ctx, s); err != nil {
				return nil, err
			}
			s = b.owner(g)
		}
	}
	if s == nil {
		// No source lists it: bake the rest to find it.
		_ = b.BakeAll(ctx)
		if s = b.owner(g); s == nil {
			return nil, assets.NotFound(g)
		}
	}
	return b.object(ctx, s, g)
}

// findPart returns the source that lists the output g, or nil. It reads the
// documents of glTF and MaterialX sources until one has it, and bakes
// nothing. What it says can be out of date.
func (b *Baker) findPart(ctx context.Context, g assets.GUID) *source {
	for _, s := range b.allSources() {
		if found := b.listedPart(g); found != nil {
			return found
		}
		b.listParts(ctx, s)
	}
	return b.listedPart(g)
}

func (b *Baker) listedPart(g assets.GUID) *source {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.parts[g]
}

// listParts notes the outputs of s, if its importer can name them and they
// are not known yet.
func (b *Baker) listParts(ctx context.Context, s *source) {
	b.listing.Lock()
	defer b.listing.Unlock()
	b.mu.Lock()
	l, ok := s.imp.(lister)
	ok = ok && !s.listed && ctx.Err() == nil
	settings := s.meta.Settings
	if ok {
		s.listed = true // before it is read: a change from here on counts
	}
	b.mu.Unlock()
	if !ok {
		return
	}
	src, err := b.readFile(s.path)
	if err != nil {
		return
	}
	in := NewImportContext(s.path, s.guid, src, settings, b.cfg.Limits, b.readFile)
	in.Target = b.cfg.Target
	out, err := l.list(ctx, in)
	if err != nil {
		return // its bake says what is wrong
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sources[s.path] != s {
		return
	}
	for _, part := range slices.Concat(out.Sure, out.Maybe) {
		b.parts[part] = s
	}
}

// object returns the baked bytes of s's output g, baking s first if needed.
// A cached object that is missing or does not match its hash (a damaged
// cache) is imported again, once, which rewrites it.
func (b *Baker) object(ctx context.Context, s *source, g assets.GUID) ([]byte, error) {
	for retried := false; ; retried = true {
		outputs, err := b.ensure(ctx, s)
		if err != nil {
			return nil, err
		}
		sum, ok := outputs[g]
		if !ok {
			return nil, assets.NotFound(g)
		}
		data, err := b.cache.readObject(sum)
		if err == nil || retried || !(isNotExist(err) || errors.Is(err, assets.ErrCorrupt)) {
			return data, err
		}
		b.log.Warn("bake: cached object damaged, importing again", "path", s.path, "err", err)
		s.mu.Lock()
		s.current, s.reimport = false, true
		s.mu.Unlock()
	}
}

// ownOutputs returns s's outputs, without those that an earlier source also
// baked.
func (b *Baker) ownOutputs(s *source) []manifestOutput {
	s.mu.Lock()
	defer s.mu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.order), func(o manifestOutput) bool { return b.outIndex[o.GUID] != s })
}

// OutputSource returns the asset-root path of a known source or baked
// sub-asset. It never opens a file or starts a bake.
func (b *Baker) OutputSource(g assets.GUID) string {
	if s := b.owner(g); s != nil {
		return s.path
	}
	return ""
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
// an external image) re-bakes every source that read or missed it; a new
// file gets a .meta; a removed source's outputs are reported so their
// reloads fail and keep the last good version, unless a copy of the source
// takes over its GUID. It implements the asset plugin's ChangeSource.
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
		affected[s.path] = before{s, s.outputs, s.err != nil}
		s.current = false
		s.mu.Unlock()
	}
	changed := map[assets.GUID]bool{}
	var errs []error
	for _, p := range paths {
		b.fs.Forget(p) // a rename in case only changes no name the cache misses
	}
	paths = slices.Clone(paths) // grows by the copies of removed sources
	for i := 0; i < len(paths); i++ {
		p := paths[i]
		if hidden(p) {
			continue
		}
		srcPath := strings.TrimSuffix(p, MetaExt)
		for _, s := range b.readersOf(p) {
			snapshot(s)
		}
		b.mu.Lock()
		old, known := b.sources[srcPath]
		b.mu.Unlock()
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
				delete(affected, srcPath)
				b.mu.Unlock()
				paths = append(paths, b.takeRefused(old.guid)...)
			}
			continue
		}
		if known {
			snapshot(old)
		}
		s, err := b.addSource(srcPath)
		if err != nil {
			if known {
				// Include every previous output in the failed batch. An
				// Open must not silently reuse settings from the prior scan.
				old.mu.Lock()
				old.metaErr = err
				old.mu.Unlock()
			} else {
				errs = append(errs, err)
			}
			continue
		}
		if known && s != old {
			// The .meta now holds another GUID: every old output is gone.
			old.mu.Lock()
			for g := range old.outputs {
				changed[g] = true
			}
			old.mu.Unlock()
			// Keep the old hashes for change detection, but bake the registered source.
			prev := affected[srcPath]
			prev.s = s
			affected[srcPath] = prev
			paths = append(paths, b.takeRefused(old.guid)...)
		}
		snapshot(s)
		for _, r := range b.readersOf(guidDep(s.guid)) {
			snapshot(r)
		}
	}
	for _, p := range sortedKeys(affected) {
		bf := affected[p]
		after, err := b.ensure(ctx, bf.s)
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

// Dependants returns the sources, sorted, that a change to the file at
// asset-root path p re-bakes: the source at p or whose .meta p is, and
// every source whose last bake read or missed p (an include, an external
// image, a source it references or that source's .meta). It is the dependency
// graph [Baker.Changed] follows; sources not baked yet have no edges.
func (b *Baker) Dependants(p string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	set := map[string]bool{}
	if _, ok := b.sources[strings.TrimSuffix(p, MetaExt)]; ok {
		set[strings.TrimSuffix(p, MetaExt)] = true
	}
	for sp := range b.dependents[p] {
		if _, ok := b.sources[sp]; ok {
			set[sp] = true
		}
	}
	return sortedKeys(set)
}

// Export bakes everything and writes each output as "<guid>.g3b" into dir,
// the layout the plugin's DirSource reads. For a .pak, use [Baker.Objects]
// and pak.Write. The directory export depends only on the sources, their
// .meta files and the importers, not on where the root, cache or dir are,
// nor on what the cache held: a damaged object is imported again. Export
// leaves dir holding exactly this pack: it removes "<guid>.g3b" files of
// assets no longer baked and the temporary files of an interrupted
// export, and leaves every other file alone.
func (b *Baker) Export(ctx context.Context, dir string) error {
	if err := b.BakeAll(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, s := range b.allSources() {
		for _, o := range b.ownOutputs(s) {
			data, err := b.object(ctx, s, o.GUID)
			if err != nil {
				return fmt.Errorf("%s: %w", s.path, err)
			}
			name := o.GUID.String() + ".g3b"
			keep[name] = true
			if err := writeFileAtomic(filepath.Join(dir, name), data); err != nil {
				return err
			}
		}
	}
	return prunePack(dir, keep)
}

// Object is one baked object: the asset's GUID and its .g3b bytes.
type Object struct {
	GUID assets.GUID
	Data []byte
}

// Objects bakes everything and returns every baked object, sorted by GUID: the
// release build's assets, ready for pak.Write. Like [Baker.Export], they
// depend only on the sources, their .meta files and the importers: two
// clean bakes of one tree, in any two directories, give the same outputs
// and so byte-identical paks (§15.15, M6.11). Package bake does not write
// the pak itself, so that it stays independent of package pak.
func (b *Baker) Objects(ctx context.Context) ([]Object, error) {
	if err := b.BakeAll(ctx); err != nil {
		return nil, err
	}
	var out []Object
	for _, s := range b.allSources() {
		for _, o := range b.ownOutputs(s) {
			data, err := b.object(ctx, s, o.GUID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", s.path, err)
			}
			out = append(out, Object{GUID: o.GUID, Data: data})
		}
	}
	slices.SortFunc(out, func(x, y Object) int { return bytes.Compare(x.GUID[:], y.GUID[:]) })
	return out, nil
}

// prunePack removes the files in dir that an earlier or interrupted export
// left and that are not in keep: "<guid>.g3b" files and writeFileAtomic's
// temporary files. Other files are not the exporter's and stay.
func prunePack(dir string, keep map[string]bool) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range ents {
		n := e.Name()
		if keep[n] || !e.Type().IsRegular() {
			continue
		}
		_, perr := assets.ParseGUID(strings.TrimSuffix(n, ".g3b"))
		if strings.HasPrefix(n, tmpPrefix) || (strings.HasSuffix(n, ".g3b") && perr == nil) {
			if err := os.Remove(filepath.Join(dir, n)); err != nil && !isNotExist(err) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

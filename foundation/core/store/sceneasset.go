package store

import (
	"context"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync/atomic"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Baked scenes (blueprint §7, §11): scene and prefab files are JSON for
// authoring only. The scene importer bakes each one to an
// [assets.KindScene] container, prefabs expanded and editor fields
// stripped, and a world loads that container through the asset registry,
// in a dev build (through the bake cache) and a release build alike.
//
// Container layout, format version [SceneFormatVersion]:
//
//	chunk "WRLD"  the expanded scene in the binary world encoding
//	              (world.AppendWorld with core.BakedPersist)
//	chunk "DIAG"  optional: the expansion's diagnostics (orphaned
//	              overrides, re-homed children) as a JSON array of
//	              {"kind", "instance", "entity", "detail"}, for
//	              world.diagnostics; absent when there are none

// SceneFormatVersion is the format version of the [assets.KindScene]
// containers this plugin writes and reads.
const SceneFormatVersion = 1

// sceneImporterVersion is the scene importer's own version: bump it when
// the importer's output changes. The bake cache key also covers the
// component types (see [SceneImporter.Version]).
const sceneImporterVersion = 2

// ChunkWorld returns the tag of a baked scene's world chunk, "WRLD".
func ChunkWorld() assets.Tag { return assets.Tag{'W', 'R', 'L', 'D'} }

// ChunkDiagnostics returns the tag of a baked scene's diagnostics chunk,
// "DIAG".
func ChunkDiagnostics() assets.Tag { return assets.Tag{'D', 'I', 'A', 'G'} }

// diagJSON is one diagnostic in the "DIAG" chunk.
type diagJSON struct {
	Kind     string    `json:"kind"`
	Instance uuid.UUID `json:"instance"`
	Entity   uuid.UUID `json:"entity"`
	Detail   string    `json:"detail,omitempty"`
}

// SceneDiagnostics returns the prefab diagnostics a baked scene recorded:
// orphaned overrides and re-homed children (blueprint §15.7). A scene
// baked without any, or before the chunk existed, has none.
func SceneDiagnostics(a *assets.Scene) ([]world.Diagnostic, error) {
	if a.Container == nil {
		return nil, fmt.Errorf("%w: not a baked scene", assets.ErrKind)
	}
	b, ok := a.Container.Chunk(ChunkDiagnostics())
	if !ok {
		return nil, nil
	}
	var in []diagJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, fmt.Errorf("%w: baked scene diagnostics: %v", assets.ErrCorrupt, err)
	}
	out := make([]world.Diagnostic, len(in))
	for i, d := range in {
		out[i] = world.Diagnostic{Kind: d.Kind, Instance: d.Instance, Entity: d.Entity, Detail: d.Detail}
	}
	return out, nil
}

// SceneImporter bakes scene (.scene) and prefab (.prefab) files to
// [assets.KindScene] containers. Import parses the file, migrates it to
// the current schema version, expands its prefab instances (prefabs are
// read by GUID with ReadSource, so they become dependencies and an edit to
// one re-bakes every scene that uses it), spawns the result in a scratch
// store and writes it with [world.AppendWorld] and core.BakedPersist.
// Prefab cycles, nesting deeper than [world.MaxPrefabDepth], a missing or
// broken prefab and duplicate entity IDs fail the import; orphaned
// overrides and re-homed children are warnings.
//
// It is an [assets.Importer]: plugins/assets/bake runs it through
// bake.Adapt. Get the App's importer from [Plugin.SceneImporter], which
// knows the App's component types once the plugin's Init has run; for
// tools and tests, [NewSceneImporter] takes the types at once. Import is
// safe for concurrent use.
type SceneImporter struct {
	types atomic.Pointer[world.Types]
}

// NewSceneImporter returns a scene importer for the given component types,
// which must not change while it imports.
func NewSceneImporter(types *world.Types) *SceneImporter {
	i := &SceneImporter{}
	i.types.Store(types)
	return i
}

// Name implements [assets.Importer].
func (*SceneImporter) Name() string { return "world.scene" }

// Extensions implements [assets.Importer].
func (*SceneImporter) Extensions() []string { return []string{".scene", ".prefab"} }

// Version implements [assets.Importer]. It folds the stable name, ID and
// schema version of every component type into the importer's own
// version: the baked bytes carry component IDs and versions, so a schema
// change must re-bake.
func (i *SceneImporter) Version() int {
	types := i.types.Load()
	if types == nil {
		return sceneImporterVersion
	}
	h := fnv.New32a()
	var b [8]byte
	for j := range types.Len() {
		ct := types.At(j)
		binary.LittleEndian.PutUint32(b[:4], uint32(ct.ID()))
		binary.LittleEndian.PutUint32(b[4:], uint32(ct.Schema().Version))
		h.Write(b[:])
		h.Write([]byte(ct.Name()))
		h.Write([]byte{0})
	}
	return sceneImporterVersion<<24 | int(h.Sum32()&0xffffff)
}

// Import implements [assets.Importer].
func (i *SceneImporter) Import(_ context.Context, in assets.ImportInput) error {
	types := i.types.Load()
	if types == nil {
		return fmt.Errorf("world: %s: the scene importer has no component types yet (the world plugin sets them in Init)", in.Path())
	}
	if s := in.Settings(); len(s) != 0 {
		var none struct{}
		if err := json.Unmarshal(s, &none, json.RejectUnknownMembers(true)); err != nil {
			return fmt.Errorf("%w: %s.meta settings: the scene importer has none: %v", assets.ErrUnsupported, in.Path(), err)
		}
	}
	data, diags, skipped, err := BakeScene(in.Source(), types, world.SceneMigrations(), func(g uuid.UUID) (*world.Scene, error) {
		p, src, err := in.ReadSource(assets.GUID(g))
		if err != nil {
			return nil, err
		}
		sc, err := world.ParseScene(src, types, world.SceneMigrations())
		if err != nil {
			return nil, fmt.Errorf("prefab %s: %w", p, err)
		}
		return sc, nil
	})
	if err != nil {
		return fmt.Errorf("%s: %w", in.Path(), err)
	}
	for _, d := range diags {
		in.Warn("%s: instance %s, entity %s: %s", d.Kind, d.Instance, d.Entity, d.Detail)
	}
	if skipped > 0 {
		in.Warn("%d components of types this build does not know were left out", skipped)
	}
	c := &assets.Container{Kind: assets.KindScene, FormatVersion: SceneFormatVersion}
	c.Add(ChunkWorld(), data)
	if len(diags) > 0 {
		out := make([]diagJSON, len(diags))
		for i, d := range diags {
			out[i] = diagJSON{Kind: d.Kind, Instance: d.Instance, Entity: d.Entity, Detail: d.Detail}
		}
		b, err := json.Marshal(out)
		if err != nil {
			return fmt.Errorf("%s: diagnostics: %w", in.Path(), err)
		}
		c.Add(ChunkDiagnostics(), b)
	}
	in.Emit("", &assets.Scene{Container: c})
	return nil
}

// BakeScene turns the JSON of a scene or prefab file into the binary world
// encoding a baked scene holds: parse, migrate, expand prefabs (prefab
// returns the parsed prefab with a GUID; it is called once per GUID), spawn
// in a scratch store with core.ScenePersist, and append the world with
// core.BakedPersist, which leaves editor fields out. It returns the
// expansion's diagnostics and the number of components of unknown types
// left out.
func BakeScene(src []byte, types *world.Types, migs *world.Migrations, prefab func(guid uuid.UUID) (*world.Scene, error)) (data []byte, diags []world.Diagnostic, skipped int, err error) {
	sc, err := world.ParseScene(src, types, migs)
	if err != nil {
		return nil, nil, 0, err
	}
	parsed := map[uuid.UUID]*world.Scene{}
	var errs []error
	lookup := func(g uuid.UUID) (*world.Scene, bool) {
		if p, ok := parsed[g]; ok {
			return p, p != nil
		}
		p, err := prefab(g)
		if err != nil {
			errs = append(errs, err)
			p = nil
		}
		parsed[g] = p
		return p, p != nil
	}
	flat, diags, err := world.Expand(sc, lookup, types)
	if err != nil {
		return nil, nil, 0, errors.Join(append([]error{err}, errs...)...)
	}
	s := NewStore(types)
	skipped, err = world.Instantiate(s, flat, core.ScenePersist)
	if err != nil {
		return nil, nil, 0, err
	}
	return world.AppendWorld(nil, s, core.BakedPersist), diags, skipped, nil
}

// SceneData returns the binary world encoding a baked scene holds, after
// checking the container's kind and format version.
func SceneData(a *assets.Scene) ([]byte, error) {
	c := a.Container
	if c == nil || c.Kind != assets.KindScene {
		return nil, fmt.Errorf("%w: not a baked scene", assets.ErrKind)
	}
	if c.FormatVersion != SceneFormatVersion {
		return nil, fmt.Errorf("%w: baked scene format version %d (this binary reads %d); re-bake", assets.ErrVersion, c.FormatVersion, SceneFormatVersion)
	}
	return c.MustChunk(ChunkWorld())
}

// LoadScene loads a baked scene into s, which must be empty: the
// entities keep the stable IDs the scene gave them, and the hierarchy is
// propagated. On error s may hold part of the scene.
func LoadScene(s world.Store, a *assets.Scene) error {
	data, err := SceneData(a)
	if err != nil {
		return err
	}
	return world.LoadWorld(s, data, core.BakedPersist)
}

// SceneState describes a world's binding to a baked scene (see
// [BindScene]).
type SceneState struct {
	GUID   assets.GUID
	Handle assets.Handle
	// Revision is the asset revision the world was last built from; 0
	// until the first build.
	Revision uint32
	// Builds counts the times the world was built from the scene.
	Builds uint64
	// Err is the last failure: a load or reload of the asset that failed
	// (a bad scene file: the world keeps the last good scene), or a
	// rebuild that did. Nil once a build succeeds.
	Err error
}

// sceneBinding is one world's binding to a scene asset. It is held by the
// registry's entry for the world and used only on the goroutine that
// drives the App.
type sceneBinding struct {
	reg   assets.Registry
	scope assets.ScopeID
	state SceneState
	dirty bool // the asset loaded or reloaded since the last build
}

// BindScene makes w show the baked scene (or prefab) g: the world plugin
// requests the asset and, at the frame's safe point after it loads,
// replaces w's entities with the scene's. Every time the asset reloads
// (hot reload: its file, or a prefab it uses, was saved) the world is
// rebuilt the same way, so it follows the file. A reload that fails (a
// bad file) keeps the world as it is and reports the error in
// [SceneStatus].
//
// The asset event arrives inside the asset plugin's PreUpdate system,
// which only marks the world; the rebuild itself runs at the next frame's
// safe point (app.Post), where no system runs and no tick is under way, so
// a play world changes between ticks.
//
// A rebuild replaces every entity: runtime state is lost, entity handles
// go stale (they are generation-checked) and the world starts a new epoch
// ([core.World.Restarted]), but stable IDs come from the scene, so
// references by stable ID survive. Editor-only fields are not in a baked
// scene, so a world built from one has none.
//
// It needs the asset registry ([assets.CapAssets]). Binding a bound world
// again replaces the binding. Call it on the goroutine that drives the
// App.
func BindScene(w *core.World, g assets.GUID) error {
	r, l, err := liveOf(w)
	if err != nil {
		return err
	}
	reg, ok := w.App().Resource[assets.Registry]()
	if !ok {
		return core.Codef(core.CodeInvalid, "world: BindScene needs the asset registry (%s)", assets.CapAssets)
	}
	if err := r.unbind(l); err != nil {
		return err
	}
	scope, err := reg.NewScope("world:" + w.Name())
	if err != nil {
		return err
	}
	h, err := reg.Request(scope, g, assets.KindScene)
	if err != nil {
		return errors.Join(err, reg.ReleaseScope(scope))
	}
	l.scene = &sceneBinding{reg: reg, scope: scope, state: SceneState{GUID: g, Handle: h}, dirty: true}
	// The asset may be loaded already (another world shows it), in which
	// case no event comes: look at once.
	r.schedule()
	return nil
}

// UnbindScene ends w's binding to a scene asset, if it has one, and
// releases the asset. The entities stay.
func UnbindScene(w *core.World) error {
	r, l, err := liveOf(w)
	if err != nil {
		return err
	}
	return r.unbind(l)
}

// SceneStatus returns w's binding to a scene asset, if it has one.
func SceneStatus(w *core.World) (SceneState, bool) {
	_, l, err := liveOf(w)
	if err != nil || l.scene == nil {
		return SceneState{}, false
	}
	return l.scene.state, true
}

func liveOf(w *core.World) (*registry, *live, error) {
	r, ok := w.App().Resource[*registry]()
	if !ok {
		return nil, nil, core.Codef(core.CodeInvalid, "world: the world plugin is not running")
	}
	for i := range r.worlds {
		if r.worlds[i].w == w {
			return r, &r.worlds[i], nil
		}
	}
	return nil, nil, core.Codef(core.CodeNotFound, "world: world %q is not live", w.Name())
}

func (r *registry) unbind(l *live) error {
	b := l.scene
	if b == nil {
		return nil
	}
	l.scene = nil
	return b.reg.ReleaseScope(b.scope)
}

// onAssetEvent runs on the frame's goroutine, inside the asset plugin's
// PreUpdate system: it only marks the worlds to rebuild and schedules the
// rebuild for the next safe point, where no system runs.
func (r *registry) onAssetEvent(e assets.Event) {
	if e.Kind != assets.KindScene {
		return
	}
	for i := range r.worlds {
		b := r.worlds[i].scene
		if b == nil || b.state.Handle != e.Handle {
			continue
		}
		switch e.Type {
		case assets.EventLoaded, assets.EventReloaded:
			b.dirty = true
			r.schedule()
		case assets.EventFailed, assets.EventReloadFailed:
			b.state.Err = e.Err
			r.log().Warn("world: scene failed to load; the world keeps what it has", "world", r.worlds[i].w.Name(), "scene", b.state.GUID, "err", e.Err)
		}
	}
}

// schedule queues rebuildScenes for the next safe point, once.
func (r *registry) schedule() {
	if r.posted {
		return
	}
	if err := r.app.Post(r.rebuildScenes); err != nil {
		// The queue is full or closed; the next event tries again.
		r.log().Warn("world: cannot schedule a scene rebuild", "err", err)
		return
	}
	r.posted = true
}

// rebuildScenes runs at the frame's safe point and rebuilds every bound
// world whose scene asset changed.
func (r *registry) rebuildScenes() {
	r.posted = false
	for i := range r.worlds {
		l := &r.worlds[i]
		b := l.scene
		if b == nil || !b.dirty {
			continue
		}
		st := b.reg.Status(b.state.Handle)
		if st.State != assets.StateReady {
			// Still loading (an event will come), or failed (its event
			// recorded the error).
			if st.State == assets.StateFailed {
				b.dirty, b.state.Err = false, st.Err
			}
			continue
		}
		b.dirty = false
		if st.Revision == b.state.Revision {
			continue
		}
		a, _ := b.reg.Get(b.state.Handle)
		sc, ok := a.(*assets.Scene)
		if !ok {
			b.state.Err = fmt.Errorf("%w: asset %s is a %s, not a scene", assets.ErrKind, b.state.GUID, a.Kind())
			continue
		}
		if err := r.rebuild(l, sc); err != nil {
			b.state.Err = err
			r.log().Warn("world: scene rebuild failed; the world keeps what it has", "world", l.w.Name(), "scene", b.state.GUID, "err", err)
			continue
		}
		b.state.Revision, b.state.Err = st.Revision, nil
		b.state.Builds++
	}
}

// rebuild replaces l's entities with the scene's. The scene is loaded into
// a scratch store first, so a scene that does not load leaves the world as
// it was; then the world's own store is emptied and loaded from the same
// bytes, which cannot fail after that. The store keeps its identity (the
// world's resources, command target and state hash source stay) and its
// change counter grows, so readers that cache by it see the rebuild.
func (r *registry) rebuild(l *live, sc *assets.Scene) error {
	data, err := SceneData(sc)
	if err != nil {
		return err
	}
	diags, err := SceneDiagnostics(sc)
	if err != nil {
		return err
	}
	if err := world.LoadWorld(NewStore(l.s.Types()), data, core.BakedPersist); err != nil {
		return err
	}
	// The replacement has been validated. Buffered operations belong to
	// the old entities, even when a stable ID is reused in the new scene.
	if b, ok := world.BufferOf(l.w); ok {
		b.Reset()
	}
	for n := l.s.Len(); n > 0; n = l.s.Len() {
		if err := l.s.Destroy(l.s.At(n - 1)); err != nil {
			panic(err) // At returns live entities
		}
	}
	if err := world.LoadWorld(l.s, data, core.BakedPersist); err != nil {
		// The same bytes loaded into an empty store of the same types a
		// moment ago: a failure here is a bug, and the world is torn.
		panic(fmt.Errorf("world: reloading a validated scene into %q: %w", l.w.Name(), err))
	}
	// Derived from the bake: a checkpoint has nothing to restore.
	l.w.SetDerivedResource(&world.PrefabDiagnostics{Scene: l.scene.state.GUID.UUID(), List: diags})
	l.w.Restarted()
	return nil
}

func (r *registry) log() *slog.Logger { return slog.Default() }

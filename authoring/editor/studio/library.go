package studio

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/link"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// library serves what the viewport draws: Studio's own shapes, and the files
// of the project's assets folder. Files of Blender and other programs there
// are converted first, and all of them again when they change on disk.
type library struct {
	initialBake       sync.Once // include unreferenced files in the first diagnostics snapshot
	*assets.MemSource           // Studio's shapes
	baker             *bake.Baker
	tools             *link.Link
	log               *slog.Logger
	reg               *assets.Registry // serves this library; set by start, if the app has it

	// A converter writes into the watched directory. Publish its bake and
	// status before letting the watcher process the resulting file events.
	importMu sync.Mutex
	// listMu orders the reports and guards the listing they come from. A
	// report updates only the changed paths of the last full listing.
	listMu sync.Mutex
	listed []browser.Item // in walk order; nil until a listing succeeds
	ids    map[contract.GUID]bool

	// Studio's goroutine owns these.
	group       *core.TaskGroup
	sourceNames map[uuid.UUID]string
	items       []browser.Item // immutable latest browser snapshot
	models      []string       // paths in the assets folder, sorted
	prefabs     []browser.Item // of the same folder, which items leaves out
	page        int            // first row of the list

	report func(note string, items []browser.Item, err error) // from any goroutine
}

// openLibrary opens the assets folder of a project, if it has one. Every file
// in it gets a .meta file that holds its ID, as in a bake.
func openLibrary(project string, tools []link.Tool, log *slog.Logger) (*library, error) {
	l := &library{MemSource: assets.NewMemSource(), log: log, report: func(string, []browser.Item, error) {}}
	for _, b := range shapes.Assets() {
		if err := l.Put(b); err != nil {
			return nil, err
		}
	}
	root := filepath.Join(project, "assets")
	if info, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return l, nil
	} else if err != nil {
		return nil, err
	}
	var err error
	if l.baker, err = bake.Open(bake.Config{Root: root, Log: log}); err != nil {
		return nil, fmt.Errorf("assets: %w", err)
	}
	if l.tools, err = link.New(link.Config{From: root, Tools: tools, Log: log}); err != nil {
		return nil, errors.Join(fmt.Errorf("assets: %w", err), l.baker.Close())
	}
	return l, nil
}

// close releases the folder, once the app that reads it has shut down.
func (l *library) close() error {
	if l.baker == nil {
		return nil
	}
	return errors.Join(l.tools.Close(), l.baker.Close())
}

// Open implements assets.Source.
func (l *library) Open(ctx context.Context, g contract.GUID) ([]byte, error) {
	b, err := l.MemSource.Open(ctx, g)
	if err != nil && l.baker != nil {
		return l.baker.Open(ctx, g)
	}
	return b, err
}

// WatchRoot implements assets.ChangeSource.
func (l *library) WatchRoot() string { return l.baker.WatchRoot() }

// Changed implements assets.ChangeSource.
func (l *library) Changed(ctx context.Context, paths []string) ([]contract.GUID, error) {
	var ids []contract.GUID
	var done []link.Result
	var linkErr, err error
	l.importing(func() {
		done, linkErr = l.tools.Changed(ctx, paths)
		for _, r := range done {
			if r.Err == nil {
				paths = append(paths, r.Output) // so it shows without another round
			}
		}
		ids, err = l.baker.Changed(ctx, paths)
	})
	note := converted(done)
	if note == "" && len(ids) > 0 {
		note = "Updated " + path.Base(paths[0])
	}
	l.tell(ctx, note, errors.Join(linkErr, failed(done), err), paths)
	return ids, err
}

// rebake bakes files that changed here, and has the scene load them again.
// The watcher's own round will find them baked and report nothing. Hold
// importMu.
func (l *library) rebake(ctx context.Context, paths []string) error {
	ids, err := l.baker.Changed(ctx, paths)
	if l.reg != nil {
		l.reg.Invalidate(ids)
	}
	return err
}

// importing runs f while no other import runs. A panic in an importer frees
// the lock too, so that the next change of the file is read.
func (l *library) importing(f func()) {
	l.importMu.Lock()
	defer l.importMu.Unlock()
	f()
}

// start converts what changed while Studio was closed, in the background,
// and lists the models.
func (l *library) start(a *core.App) (err error) {
	// The project browser also indexes part libraries outside assets/.
	if l.group, err = a.NewTaskGroup("studio.library", nil); err != nil {
		return err
	}
	if l.baker == nil {
		return nil
	}
	if reg, ok := a.Resource[contract.Registry](); ok {
		l.reg, _ = reg.(*assets.Registry)
	}
	return l.group.Go("sync", func(ctx context.Context) error {
		l.importMu.Lock()
		defer l.importMu.Unlock()
		l.tell(ctx, "", nil, nil) // what is there already
		done, err := l.tools.Sync(ctx)
		if len(done) > 0 || err != nil {
			var outputs []string
			for _, r := range done {
				outputs = append(outputs, r.Output)
			}
			baked := l.rebake(ctx, outputs)
			l.tell(ctx, converted(done), errors.Join(err, failed(done), baked), outputs)
		}
		return nil
	})
}

func converted(done []link.Result) string {
	done = slices.DeleteFunc(slices.Clone(done), func(r link.Result) bool { return r.Err != nil })
	switch len(done) {
	case 0:
		return ""
	case 1:
		return "Converted " + path.Base(done[0].Source)
	}
	return fmt.Sprintf("Converted %d files", len(done))
}

// failed is the first failure: the status line shows one.
func failed(done []link.Result) error {
	for _, r := range done {
		if r.Err != nil {
			return fmt.Errorf("%s: %w", r.Source, r.Err)
		}
	}
	return nil
}

// tell lists the models again and reports. A shutdown is not news. With
// a listing to start from, only the changed paths are read again; nil
// paths, a directory among them or a problem lists the whole folder.
func (l *library) tell(ctx context.Context, note string, err error, changed []string) {
	l.listMu.Lock()
	defer l.listMu.Unlock()
	var items []browser.Item
	root, openErr := os.OpenRoot(l.baker.WatchRoot())
	if openErr == nil {
		items, openErr = l.list(ctx, root, changed)
		_ = root.Close()
	}
	if ctx.Err() == nil {
		l.report(note, items, errors.Join(err, openErr))
	}
}

// list returns the folder's items as browser.ListContext does. Hold listMu.
func (l *library) list(ctx context.Context, root *os.Root, changed []string) ([]browser.Item, error) {
	if l.listed != nil && changed != nil && l.update(root, changed) {
		return slices.Clone(l.listed), nil
	}
	items, err := browser.ListContext(ctx, root)
	l.listed, l.ids = nil, nil
	if err == nil {
		l.listed = append(make([]browser.Item, 0, len(items)), items...)
		l.ids = make(map[contract.GUID]bool, len(items))
		for _, it := range items {
			l.ids[it.ID] = true
		}
	}
	return items, err
}

// update reads the changed paths into the listing. It reports false, with
// the listing in any state, when only a whole listing can tell: for a
// directory, an error or a GUID that another path holds.
func (l *library) update(root *os.Root, changed []string) bool {
	for _, p := range changed {
		name := strings.TrimSuffix(p, bake.MetaExt)
		i, found := slices.BinarySearchFunc(l.listed, name, func(it browser.Item, name string) int { return browser.WalkOrder(it.Path, name) })
		info, err := root.Lstat(name)
		switch {
		case err == nil && info.IsDir(), err != nil && !errors.Is(err, fs.ErrNotExist):
			return false
		case err != nil && !found && i < len(l.listed) && strings.HasPrefix(l.listed[i].Path, name+"/"):
			return false // a directory went away: its files follow its name
		}
		it, ok, err := browser.Find(root, name)
		if err != nil {
			return false
		}
		if found {
			delete(l.ids, l.listed[i].ID)
			l.listed = slices.Delete(l.listed, i, i+1)
		}
		if !ok {
			continue
		}
		if l.ids[it.ID] {
			return false
		}
		l.ids[it.ID] = true
		l.listed = slices.Insert(l.listed, i, it)
	}
	return true
}

// model bakes and reads the model at path p.
func (l *library) model(ctx context.Context, p string) (*contract.Model, error) {
	r, err := l.baker.Bake(ctx, p)
	if err != nil {
		return nil, err
	}
	for _, o := range r.Outputs {
		if o.Kind != contract.KindModel {
			continue
		}
		b, err := l.baker.Open(ctx, o.GUID)
		if err != nil {
			return nil, err
		}
		_, a, err := contract.Decode(b, contract.DefaultLimits())
		if err != nil {
			return nil, err
		}
		return a.(*contract.Model), nil
	}
	return nil, fmt.Errorf("%s holds no scene", p)
}

// openAssets starts the library and has its reports reach the status line.
func (e *studio) openAssets(a *core.App) error {
	if e.library == nil {
		return nil
	}
	e.library.report = func(note string, items []browser.Item, err error) {
		// Index off the app thread. The Fields pane only looks up its two visible references.
		names := make(map[uuid.UUID]string)
		var models []string
		var cards, prefabs []browser.Item
		for _, it := range items {
			if kindOf(it.Path) == prefabKind {
				prefabs = append(prefabs, it)
				continue
			}
			id := it.ID
			switch it.Importer {
			case (bake.GLTFImporter{}).Name():
				models = append(models, it.Path)
				id = contract.DeriveGUID(id, contract.KindMesh, "mesh/0")
			case (bake.MaterialImporter{}).Name():
			default:
				continue
			}
			cards = append(cards, it)
			names[id.UUID()] = path.Base(it.Path)
		}
		if err := a.Post(func() {
			e.library.items, e.library.sourceNames = cards, names
			e.library.models, e.library.prefabs = models, prefabs
			e.assetsChanged()
			e.out.stale.Store(true) // the baker may have another answer
			e.library.page = min(e.library.page, max(0, len(models)-1)/modelRows*modelRows)
			e.out.reports++
			switch {
			case err != nil:
				e.assetsFailed(err)
			case note != "" && e.play == nil:
				e.status = note
			}
			e.redraw()
		}); err != nil {
			e.library.log.Warn("studio: an asset report was lost", "err", err)
		}
	}
	return e.library.start(a)
}

const modelRows = 6 // of the list in the hierarchy's dock

// modelName is what people call the model at path p: "crate" for
// props/crate.glb and for props/crate.blend.glb.
func modelName(p string) string {
	name := strings.TrimSuffix(path.Base(p), path.Ext(p))
	for _, t := range link.Tools() {
		if ext := path.Ext(name); slices.Contains(t.Extensions(), strings.ToLower(ext)) {
			return strings.TrimSuffix(name, ext)
		}
	}
	return name
}

// placeModel reads the model at path p in the background, then puts it into
// the scene in the middle of the view.
func (e *studio) placeModel(p string) {
	scene, at := e.scene, e.view.above(e.view.focus, 0)
	e.status = "Loading " + p
	post := e.view.w.App().Post
	if err := e.library.group.Go("place", func(ctx context.Context) error {
		m, err := e.library.model(ctx, p)
		return post(func() {
			if err == nil {
				err = e.addModel(scene, modelName(p), m, at)
			}
			if err != nil {
				e.fail(err)
			}
			e.redraw()
		})
	}); err != nil {
		e.fail(err)
	}
}

func (e *studio) addModel(scene *project.Scene, name string, m *contract.Model, at mgl32.Vec3) error {
	switch {
	case e.play != nil:
		return errors.New("stop Play before editing the document")
	case e.scene != scene:
		return errors.New("the scene changed before the model was ready")
	}
	// Check before opening the undo record. The private viewport sun lives
	// in a separate world and does not count against the scene's limit.
	hasSun := false
	for _, n := range m.Nodes {
		if n.Light == nil || n.Light.Kind != contract.ModelLightDirectional {
			continue
		}
		if hasSun {
			return fmt.Errorf("%s contains multiple directional lights, but a scene allows one sun", name)
		}
		hasSun = true
	}
	if hasSun {
		st := e.store()
		for i := range st.Len() {
			if st.Has(st.At(i), gfx.SunComponentID) {
				return fmt.Errorf("cannot add %s because the scene already has a sun", name)
			}
		}
	}
	entities := modelEntities(name, m, at)
	if len(entities) == 0 {
		return fmt.Errorf("%s holds no meshes or lights", name)
	}
	if err := scene.Document.Replace("Add "+name, nil, entities); err != nil {
		return err
	}
	e.group = nil
	e.refresh(entities[0].ID)
	e.remember()
	e.status = "Added " + name
	return nil
}

// modelEntities gives a model as entities that share its meshes, so that a new
// version of the file shows in the scene. The first is the whole model: the
// only node, or an entity that holds all others.
func modelEntities(name string, m *contract.Model, at mgl32.Vec3) []world.SceneEntity {
	used := make([]bool, len(m.Nodes))
	n := 0
	for i, node := range slices.Backward(m.Nodes) { // parents come first
		if used[i] = used[i] || !node.Mesh.IsZero() || node.Light != nil; used[i] {
			n++
			if node.Parent >= 0 {
				used[node.Parent] = true
			}
		}
	}
	if n == 0 {
		return nil
	}
	entity := func(name string, pos, scale [3]float32, rot [4]float32) world.SceneEntity {
		out := world.SceneEntity{ID: uuid.NewV7(), Components: []world.SceneComponent{{Name: "world.transform", Fields: []world.SceneField{
			{ID: 1, Value: core.Vec3Value(pos)}, {ID: 2, Value: core.QuatValue(rot)}, {ID: 3, Value: core.Vec3Value(scale)},
		}}}}
		if t, err := core.NewText(name); err == nil && name != "" {
			out.Components = append(out.Components, world.SceneComponent{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(t)}}})
		}
		return out
	}
	var out []world.SceneEntity
	if n > 1 {
		out = append(out, entity(name, at, [3]float32{1, 1, 1}, [4]float32{0, 0, 0, 1}))
	}
	ids := make([]uuid.UUID, len(m.Nodes))
	for i, node := range m.Nodes {
		if !used[i] {
			continue
		}
		pos, label := node.Translation, node.Name
		if node.Light != nil && label == "" {
			label = node.Light.Name
		}
		if n == 1 {
			pos, label = at, name
		}
		ent := entity(label, pos, node.Scale, node.Rotation)
		ids[i] = ent.ID
		if n > 1 {
			parent := out[0].ID
			if node.Parent >= 0 {
				parent = ids[node.Parent]
			}
			ent.Components = append(ent.Components, world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(parent)}}})
		}
		if !node.Mesh.IsZero() {
			ent.Components = append(ent.Components, world.SceneComponent{Name: "gfx.mesh_instance", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(uuid.UUID(node.Mesh))}}})
		}
		if node.Light != nil {
			ent.Components = append(ent.Components, modelLight(*node.Light))
		}
		out = append(out, ent)
	}
	return out
}

func modelLight(l contract.ModelLight) world.SceneComponent {
	if l.Kind == contract.ModelLightDirectional {
		// The scene sun stores intensity in RGB. Imported lights add no
		// ambient term of their own.
		return world.SceneComponent{Name: "gfx.sun", Fields: []world.SceneField{
			{ID: 1, Value: core.Vec3Value(vec(l.Color).Mul(l.Intensity))},
			{ID: 2, Value: core.Float32Value(0)},
		}}
	}
	kind := gfx.LightPoint
	if l.Kind == contract.ModelLightSpot {
		kind = gfx.LightSpot
	}
	c := world.SceneComponent{Name: "gfx.light", Fields: []world.SceneField{
		{ID: 1, Value: core.UintValue(uint64(kind))},
		{ID: 2, Value: core.Vec3Value(l.Color)},
		{ID: 3, Value: core.Float32Value(l.Intensity)},
		{ID: 4, Value: core.Float32Value(l.Range)},
	}}
	if kind == gfx.LightSpot {
		c.Fields = append(c.Fields, world.SceneField{ID: 5, Value: core.Float32Value(l.Inner)}, world.SceneField{ID: 6, Value: core.Float32Value(l.Outer)})
	}
	return c
}

// meshes follows the project's meshes that the viewport shows: their size,
// for picking, and whether they are loaded.
type meshes struct {
	reg    contract.Registry
	scope  contract.ScopeID
	loaded map[uuid.UUID]*meshState
}

type meshState struct {
	h        contract.Handle
	revision uint32
	used     bool
	ok       bool
	center   mgl32.Vec3
	half     mgl32.Vec3
}

func (m *meshes) init(a *core.App) (err error) {
	reg, ok := a.Resource[contract.Registry]()
	if !ok {
		return nil
	}
	m.reg, m.loaded = reg, map[uuid.UUID]*meshState{}
	m.scope, err = reg.NewScope("studio")
	return err
}

// get asks for a mesh and reports its state, which changes as it loads.
func (m *meshes) get(g uuid.UUID) *meshState {
	if m.reg == nil || g == (uuid.UUID{}) {
		return &meshState{}
	}
	s := m.loaded[g]
	if s == nil {
		s = &meshState{}
		if h, err := m.reg.Request(m.scope, contract.GUID(g), contract.KindMesh); err == nil {
			s.h = h
		}
		m.loaded[g] = s
		m.read(s)
	}
	s.used = true
	return s
}

func (m *meshes) read(s *meshState) bool {
	st := m.reg.Status(s.h)
	if st.State != contract.StateReady || st.Revision == s.revision {
		return false
	}
	s.revision = st.Revision
	mesh, ok := m.reg.Mesh(s.h)
	if s.ok = ok; ok {
		lo, hi := mgl32.Vec3(mesh.Bounds.Min), mgl32.Vec3(mesh.Bounds.Max)
		s.center, s.half = lo.Add(hi).Mul(.5), hi.Sub(lo).Mul(.5)
	}
	return true
}

// poll reports whether a mesh arrived or changed since the last call.
func (m *meshes) poll() bool {
	changed := false
	for _, s := range m.loaded {
		changed = m.read(s) || changed
	}
	return changed
}

// sweep lets go of the meshes that nothing asked for since the last sweep.
func (m *meshes) sweep() {
	for g, s := range m.loaded {
		if !s.used {
			_ = m.reg.Release(m.scope, s.h)
			delete(m.loaded, g)
		}
		s.used = false
	}
}

// authoredMesh is what an entity draws in a game, if anything.
func authoredMesh(st world.Store, e world.Entity) gfx.MeshInstance {
	if m, ok := st.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance); ok {
		return *m
	}
	return gfx.MeshInstance{}
}

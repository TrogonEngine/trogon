package studio

import (
	"context"
	"image"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/content/assets/link"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

var testSize = image.Pt(1280, 800)

// copier stands for a program: its files are .glb files already.
type copier struct{}

func (copier) Name() string         { return "copier" }
func (copier) Extensions() []string { return []string{".blend"} }
func (copier) Output() string       { return ".glb" }
func (copier) Close() error         { return nil }
func (copier) Convert(_ context.Context, in, out string) (link.Report, error) {
	b, err := os.ReadFile(in)
	if err != nil {
		return link.Report{}, err
	}
	if string(b) == "bad" {
		return link.Report{}, os.ErrInvalid
	}
	return link.Report{}, os.WriteFile(out, b, 0o644)
}

// opening runs Studio's own Init as a plugin's, without its window.
type opening struct {
	core.BasePlugin
	s *studio
}

func (opening) ID() string { return "opening" }
func (opening) Requires() []core.Capability {
	return []core.Capability{world.Capability, contract.CapAssets}
}
func (o opening) Init(a *core.App) error { return o.s.Init(a) }

// libraryStudio opens a project that has an assets folder, with the plugins
// Studio uses for it.
func libraryStudio(t *testing.T, files map[string][]byte) (*studio, *core.App) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &studio{root: t.TempDir(), path: "marker.scene", log: log}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		must(err)
		must(os.WriteFile(filepath.Join(s.root, s.path+suffix), data, 0o600))
	}
	must(os.Mkdir(filepath.Join(s.root, "assets"), 0o700))
	for name, data := range files {
		must(os.WriteFile(filepath.Join(s.root, "assets", name), data, 0o600))
	}
	var err error
	s.library, err = openLibrary(s.root, []link.Tool{copier{}}, log)
	must(err)
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{}, assets.NewPlugin(assets.Config{Source: s.library, Watch: true, Log: log}), opening{s: s})
	must(a.Start())
	t.Cleanup(func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
		if err := s.library.close(); err != nil {
			t.Error(err)
		}
	})
	s.paint(testSize)
	return s, a
}

// until steps the app, as frames do, until ok.
func until(t *testing.T, s *studio, a *core.App, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %s; status %q", what, s.status)
		}
		if err := (core.ManualDriver{}).Step(a); err != nil {
			t.Fatal(err)
		}
		if s.view.meshes.poll() {
			s.redraw()
		}
		if s.painted.X == 0 {
			s.paint(testSize)
		}
	}
}

// mesh is what the viewport draws for node i.
func (s *studio) mesh(i int) gfx.MeshInstance {
	st, _ := world.StoreOf(s.view.w)
	return *st.Get(s.view.cubes[i], gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
}

func TestModelsFromTheAssetsFolder(t *testing.T) {
	s, a := libraryStudio(t, map[string][]byte{"crate.blend": glbtest.Cube()})
	until(t, s, a, "converted model", func() bool { return slices.Equal(s.library.models, []string{"crate.blend.glb"}) })
	if s.status != "Converted crate.blend" {
		t.Errorf("status %q", s.status)
	}

	s.view.focus = vec{4, 0, 2}
	before := len(s.nodes)
	row := slices.IndexFunc(s.buttons, func(b button) bool { return b.do != nil && b.field == "model/crate.blend.glb" })
	if row < 0 {
		t.Fatal("the model is not in the hierarchy's dock")
	}
	s.hit(center(s.buttons[row].bounds), testSize, false)
	until(t, s, a, "placed model", func() bool { return len(s.nodes) == before+3 })
	if n := s.current(); n.name != "crate" || n.pose.Position != (vec{4, 0, 2}) || !n.holds {
		t.Fatalf("placed %+v", n)
	}
	at := slices.IndexFunc(s.nodes, func(n node) bool { return n.name == "Cube" })
	marker := slices.IndexFunc(s.nodes, func(n node) bool { return n.name == "Marker" })
	n := s.nodes[at]
	if n.pose.Position != (vec{4, 1, 2}) || n.mesh.Mesh == (uuid.UUID{}) {
		t.Fatalf("placed %+v", n)
	}
	// The viewport shows the mesh itself once it is loaded.
	until(t, s, a, "mesh in the view", func() bool { return s.mesh(at).Mesh == n.mesh.Mesh })
	if s.mesh(marker).Mesh != (uuid.UUID{}) || s.nodes[marker].badge() == "" {
		t.Error("the marker needs an icon, not a box")
	}
	s.view.focus, s.view.distance = n.pose.Position, 12
	s.redraw()
	s.pick(marker, false)
	s.hit(center(viewportRect(testSize)), testSize, false)
	if s.current().id != n.id {
		t.Error("a click on the mesh does not select it")
	}

	// A new version of the source shows with no further action.
	loaded := s.view.meshes.loaded[n.mesh.Mesh]
	revision := loaded.revision
	if err := os.WriteFile(filepath.Join(s.root, "assets", "crate.blend"), glbtest.Grid(8), 0o600); err != nil {
		t.Fatal(err)
	}
	until(t, s, a, "new version", func() bool { return loaded.revision > revision })
	if want := float32(2 * glbtest.CubeHalf); loaded.half[0] < want*.99 {
		t.Errorf("the mesh is %v from its middle, want %v", loaded.half[0], want)
	}

	s.execute(platform.KeyZ, true)
	if len(s.nodes) != before {
		t.Errorf("undo left %d nodes of %d", len(s.nodes), before)
	}

	if err := os.WriteFile(filepath.Join(s.root, "assets", "crate.blend"), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	until(t, s, a, "error", func() bool { return s.status == s.failed && strings.Contains(s.status, "crate.blend") })
}

func TestModelEntities(t *testing.T) {
	mesh := contract.NewGUID()
	unit := [3]float32{1, 1, 1}
	m := &contract.Model{Nodes: []contract.ModelNode{
		{Name: "body", Parent: -1, Scale: unit, Rotation: [4]float32{0, 0, 0, 1}},
		{Name: "camera", Parent: -1, Scale: unit, Rotation: [4]float32{0, 0, 0, 1}},
		{Name: "wheel", Parent: 0, Scale: unit, Rotation: [4]float32{0, 0, 0, 1}, Translation: [3]float32{1, 0, 0}, Mesh: mesh},
	}}
	s, _ := libraryStudio(t, nil)
	if err := s.addModel(s.scene, "car", m, vec{0, 5, 0}); err != nil {
		t.Fatal(err)
	}
	names := map[string]node{}
	for _, n := range s.nodes { // in the order of their random IDs
		names[n.name] = n
	}
	if len(names) != 4 || s.current().name != "car" || names["wheel"].pose.Position != (vec{1, 5, 0}) || names["wheel"].mesh.Mesh != uuid.UUID(mesh) {
		t.Fatalf("placed %+v", names)
	}
	if !names["car"].holds || !names["body"].holds || names["wheel"].holds {
		t.Error("the entities that only hold others are not marked")
	}
	if err := s.addModel(s.scene, "lights", &contract.Model{Nodes: m.Nodes[:2]}, vec{}); err == nil || !strings.Contains(err.Error(), "no meshes") {
		t.Errorf("got %v for a model without meshes", err)
	}
	if err := s.addModel(nil, "car", m, vec{}); err == nil {
		t.Error("placed into another scene")
	}
	s.execute(keyPlay, false)
	if err := s.addModel(s.scene, "car", m, vec{}); err == nil {
		t.Error("placed during Play")
	}
}

func TestModelList(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	s.library.models = []string{"a.glb", "b.glb", "c.glb", "d.glb", "e.glb", "f.glb", "g.glb", "h.blend.glb"}
	listed := func() (out []string) {
		s.paint(testSize)
		for _, b := range s.buttons {
			if name, ok := strings.CutPrefix(b.field, "model/"); ok {
				out = append(out, name)
			}
		}
		return out
	}
	next := func() {
		i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "models/next" })
		s.hit(center(s.buttons[i].bounds), testSize, false)
	}
	if got := listed(); !slices.Equal(got, s.library.models[:modelRows]) {
		t.Errorf("first page %q", got)
	}
	next()
	if got := listed(); !slices.Equal(got, s.library.models[modelRows:]) {
		t.Errorf("second page %q", got)
	}
	next()
	if got := listed(); len(got) != modelRows {
		t.Errorf("after the last page %q", got)
	}
	for p, want := range map[string]string{"props/crate.glb": "crate", "a/crate.blend.glb": "crate", "v1.2.gltf": "v1.2"} {
		if got := modelName(p); got != want {
			t.Errorf("%s is called %q, want %q", p, got, want)
		}
	}
}

// slowCopier is a program that waits for the test before it converts.
type slowCopier struct {
	copier
	gate chan struct{}
}

func (c slowCopier) Convert(ctx context.Context, in, out string) (link.Report, error) {
	<-c.gate
	return c.copier.Convert(ctx, in, out)
}

type starting struct {
	core.BasePlugin
	l *library
}

func (starting) ID() string                  { return "starting" }
func (starting) Requires() []core.Capability { return []core.Capability{contract.CapAssets} }
func (s starting) Init(a *core.App) error    { return s.l.start(a) }

// A file that Studio bakes itself, and not on the watcher's word, reaches
// the scene too.
func TestLibraryReloadsWhatItBakes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	project := t.TempDir()
	root := filepath.Join(project, "assets")
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("crate.blend", glbtest.Cube())
	before, err := link.New(link.Config{From: root, Tools: []link.Tool{copier{}}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	write("crate.blend", glbtest.Grid(2)) // saved while Studio was closed

	tool := slowCopier{gate: make(chan struct{})}
	l, err := openLibrary(project, []link.Tool{tool}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	p := assets.NewPlugin(assets.Config{Source: l, Log: log})
	a := core.NewApp(p, starting{l: l})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	reg := p.Registry()
	scope, err := reg.NewScope("scene")
	if err != nil {
		t.Fatal(err)
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %s", what)
			}
			if err := (core.ManualDriver{}).Step(a); err != nil {
				t.Fatal(err)
			}
		}
	}
	request := func(g contract.GUID) contract.Handle {
		t.Helper()
		h, err := reg.Request(scope, g, contract.KindModel)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	g, _ := l.baker.GUIDOf("crate.blend.glb")
	crate := request(g)
	wait("old crate", func() bool { return reg.Status(crate).State == contract.StateReady })
	close(tool.gate)
	wait("new crate", func() bool { return reg.Status(crate).Revision > 1 })

	// A model that the scene names, and that is imported only now.
	id := contract.NewGUID()
	lamp := request(id)
	wait("failed lamp", func() bool { return reg.Status(lamp).State == contract.StateFailed })
	write("lamp.glb", glbtest.Cube())
	write("lamp.glb.meta", []byte(`{"schema_version": 1, "guid": "`+id.String()+`", "importer": "gltf"}`))
	if _, err := l.load(t.Context(), "lamp.glb"); err != nil {
		t.Fatal(err)
	}
	wait("lamp", func() bool { return reg.Status(lamp).State == contract.StateReady })
}

func TestProjectWithoutAssets(t *testing.T) {
	l, err := openLibrary(t.TempDir(), nil, slog.New(slog.DiscardHandler))
	if err != nil || l.baker != nil {
		t.Fatal(l, err)
	}
	if _, err := l.Open(t.Context(), shapes.MeshGUID(shapes.Cube)); err != nil {
		t.Error(err)
	}
	if _, err := l.Open(t.Context(), contract.NewGUID()); err == nil {
		t.Error("opened an unknown asset")
	}
	if err := l.close(); err != nil {
		t.Error(err)
	}
}

// panicking is a program whose conversion crashes the first time.
type panicking struct {
	copier
	done *bool
}

func (p panicking) Convert(ctx context.Context, in, out string) (link.Report, error) {
	if !*p.done {
		*p.done = true
		panic("damaged file")
	}
	return p.copier.Convert(ctx, in, out)
}

// A crash of an importer must not keep the folder locked: the repaired file
// is read.
func TestLibraryAfterPanic(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := openLibrary(root, []link.Tool{panicking{done: new(bool)}}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	if err := os.WriteFile(filepath.Join(root, "assets", "box.blend"), glbtest.Cube(), 0o600); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the first conversion should panic")
			}
		}()
		_, _ = l.Changed(t.Context(), []string{"box.blend"})
	}()
	if !l.importMu.TryLock() {
		t.Fatal("the library stays locked")
	}
	l.importMu.Unlock()
	if ids, err := l.Changed(t.Context(), []string{"box.blend"}); err != nil || len(ids) == 0 {
		t.Errorf("after the repair: %v, %v", ids, err)
	}
}

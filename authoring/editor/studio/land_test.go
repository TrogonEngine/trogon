package studio

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// pressField clicks the button with a field name, stepping by dir if it has one.
func pressField(t *testing.T, s *studio, field string, dir int) {
	t.Helper()
	s.paint(testSize)
	for _, b := range s.buttons {
		if b.field == field && b.step == dir {
			s.hit(center(b.bounds), testSize, false)
			return
		}
	}
	t.Fatalf("no button %s %d", field, dir)
}

func terrainStudio(t *testing.T) (*studio, *core.App) {
	t.Helper()
	must := func(err error) { t.Helper(); logicCheck(t, err) }
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	plugin, _ := landPlugin(nil, log)
	a := core.NewApp(store.NewPlugin(), previewTypes{}, plugin)
	must(a.Start())
	t.Cleanup(func() { must(a.Shutdown()) })
	s := &studio{root: t.TempDir(), path: "marker.scene", log: log}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		must(err)
		must(os.WriteFile(filepath.Join(s.root, s.path+suffix), data, 0o600))
	}
	must(s.Init(a))
	return s, a
}

// A terrain is added, changed in the inspector and undone, each in one step,
// and the viewport shows what the scene says.
func TestTerrain(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, a := terrainStudio(t)
	view, _ := world.StoreOf(s.view.w)
	hasGrid := func() bool {
		return view.Get(s.view.grid[0], gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh != uuid.UUID{}
	}
	if _, ok := s.view.terrain(); ok || !hasGrid() {
		t.Fatal("a scene without terrain shows ground, or no grid")
	}

	addObject(t, s, "Terrain")
	id := s.current().id
	m, ok := s.view.terrain()
	if !ok || s.current().land == nil || m.Err() != nil || hasGrid() {
		t.Fatal("no ground", s.current(), s.status)
	}
	if h, _ := m.Height(s.view.focus[0], s.view.focus[2]); s.view.focus[1] != max(h, 0) || s.view.distance < landSight {
		t.Errorf("looks at %v from %v m, the ground is at %v", s.view.focus, s.view.distance, h)
	}
	s.execute(platform.KeyZ, true)
	if _, ok := view.Lookup(id); ok || !hasGrid() {
		t.Error("the viewport kept the ground after undo")
	}
	s.execute(platform.KeyY, true)
	// The store orders entities by UUID. The restored terrain can appear
	// on either side of the marker, regardless of creation order.
	index := slices.IndexFunc(s.nodes, func(n node) bool { return n.id == id })
	if index < 0 || s.nodes[index].land == nil {
		t.Fatal("redo did not restore the terrain", id)
	}
	s.pick(index, false)
	pressField(t, s, "add/open", 0)
	s.paint(testSize)
	for _, b := range s.buttons {
		if b.name == "Terrain" && !b.disabled {
			t.Error("a second terrain is on offer")
		}
	}
	s.execute(platform.KeyEscape, false)
	profile := func() (out [64]float32) {
		for i := range out {
			out[i], _ = m.Height(float32(i*7-200), float32(i*5-100))
		}
		return out
	}

	// The seed: other ground, and one undo brings the first back.
	first := profile()
	pressField(t, s, "worlds.terrain/seed", 1)
	if s.current().land.Seed != terrain.DefaultTerrain().Seed+1 || profile() == first {
		t.Fatal("the seed changed nothing", s.status)
	}
	s.execute(platform.KeyZ, true)
	if s.current().id != id || *s.current().land != terrain.DefaultTerrain() || profile() != first {
		t.Fatal("undo", s.current().land, s.status)
	}

	pressField(t, s, "land/open", 0)
	if l := s.current().land; l.Roads || l.PropSpacing != 0 || l.Landmarks != 1 {
		t.Fatalf("open layout %+v: %s", l, s.status)
	}
	s.execute(platform.KeyZ, true)
	if *s.current().land != terrain.DefaultTerrain() {
		t.Fatal("layout was not one undo step")
	}
	// Distances move by a patch, patches double.
	pressField(t, s, "worlds.terrain/view_distance", 1)
	pressField(t, s, "worlds.terrain/patch_size", -1)
	land, _ := view.Lookup(id)
	if c := view.Get(land, terrain.TerrainComponentID).(*terrain.Terrain); c.ViewDistance != 288 || c.PatchSize != 16 {
		t.Fatalf("the viewport has %+v", *c)
	}

	// What cannot be is said in the inspector, and undone like the rest.
	pressField(t, s, "worlds.terrain/patch_size", -1)
	pressField(t, s, "worlds.terrain/patch_size", -1)
	if err := m.Err(); err == nil || landProblem(err) != "view distance 288 m is not within 0 to 128 m, 32 patches" {
		t.Fatal(err)
	}
	s.paint(testSize)
	s.execute(platform.KeyZ, true)
	s.execute(platform.KeyZ, true)
	if m.Err() != nil || s.current().land.PatchSize != 16 {
		t.Fatal("undo", m.Err(), s.current().land)
	}

	// It is nowhere in particular: it cannot be moved or picked.
	s.execute(platform.KeyRight, false)
	if !strings.Contains(s.status, "terrain") || s.current().local != (vec{}) {
		t.Error("moved the terrain", s.status)
	}
	for i := range s.nodes {
		if s.nodes[i].land != nil && s.view.pick(s.nodes[i:i+1], viewportRect(testSize), center(viewportRect(testSize))) >= 0 {
			t.Error("picked the terrain")
		}
	}

	// A marker stands on the ground, and the camera over it.
	s.execute(platform.KeyN, true)
	p := s.current().local
	if h, _ := m.Height(p[0], p[2]); p[1] < h+.5 {
		t.Errorf("a marker at %v is in the ground at %v", p, h)
	}
	s.view.focus = vec{0, -50, 0}
	for range 20 {
		s.execute(platform.KeyE, false)
		eye := s.view.eye()
		if h, _ := m.Height(eye[0], eye[2]); eye[1] < h+1 {
			t.Fatalf("the camera at %v is in the ground at %v", eye, h)
		}
	}

	// The scene keeps it.
	s.execute(platform.KeyS, true)
	must(s.scene.Document.Close())
	scene, err := project.Open(a, s.root, s.path, document.Recovery{})
	must(err)
	defer func() { must(scene.Document.Close()) }()
	s.scene = scene
	s.refresh(id)
	if l := s.current().land; s.current().id != id || l == nil || l.PatchSize != 16 || l.ViewDistance != 288 {
		t.Fatal("reopened", s.current().land)
	}
}

// A game that brings its own terrain plugin gets its look in the viewport.
func TestTerrainOfTheGame(t *testing.T) {
	own := terrain.NewPlugin(terrain.DefaultConfig())
	if p, ours := landPlugin([]core.Plugin{own}, nil); p != own || ours {
		t.Error("a second terrain plugin")
	}
}

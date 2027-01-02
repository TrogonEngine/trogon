package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"image"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/layout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// walkLayout plays the layout route of the view in front to its end on a
// copy, stops, and returns the result. The authored scene, its journal
// and the session file must not change.
func walkLayout(t *testing.T, a author) layout.Result {
	t.Helper()
	s := a.s
	before, err := s.scene.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	journal := journalFiles(t, s.root)
	session, _ := os.ReadFile(project.SessionPath(s.root, s.path))
	a.key(keyPlay, false, 1)
	if s.play == nil || s.walk == nil {
		t.Fatal("Play did not start the layout route", s.status)
	}
	for range 20000 {
		if s.walk.Done() {
			break
		}
		s.advance(1)
	}
	if !s.walk.Done() || s.play == nil {
		t.Fatal("route", s.status)
	}
	a.key(keyPlay, false, 1)
	after, err := s.scene.Document.Snapshot()
	sessionAfter, _ := os.ReadFile(project.SessionPath(s.root, s.path))
	if err != nil || !bytes.Equal(before, after) || !maps.Equal(journal, journalFiles(t, s.root)) || !bytes.Equal(session, sessionAfter) || s.play != nil {
		t.Fatal("Play changed the authored layout", err)
	}
	if !strings.Contains(s.status, "Route "+s.front().String()) {
		t.Fatal("route result not shown", s.status)
	}
	return s.walk.Result()
}

func journalFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(filepath.Join(root, ".engine/journal"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(p)
			out[p] = string(data)
		}
		return nil
	})
	return out
}

// sceneEntities returns each entity of the scene as saved, by ID.
func sceneEntities(t *testing.T, s *studio) map[uuid.UUID]string {
	t.Helper()
	var sc struct {
		Entities []struct {
			ID         uuid.UUID
			Components json.RawMessage
		}
	}
	if err := json.Unmarshal(snapshotOf(t, s), &sc); err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]string{}
	for _, e := range sc.Entities {
		out[e.ID] = string(e.Components)
	}
	return out
}

// walkBoth plays the route in the 3D and the 2D view and checks that both
// visit the solver's checkpoints, in order, and reach the objective.
func walkBoth(t *testing.T, a author) []string {
	t.Helper()
	s := a.s
	if s.flat {
		a.key(keyFlat, false, 1)
	}
	route, err := s.layout.l.Route()
	if err != nil {
		t.Fatal(err)
	}
	want := s.layout.l.Checkpoints(route)
	space := walkLayout(t, a)
	a.key(keyFlat, false, 1)
	flat := walkLayout(t, a)
	for _, r := range []layout.Result{space, flat} {
		if !r.Reached || !slices.Equal(r.Checkpoints, want) {
			t.Fatalf("%s: %v\nwant %v", r, r.Checkpoints, want)
		}
	}
	a.s.paint(a.size)
	if r := s.layout.results; r[0] == nil || r[1] == nil {
		t.Fatal("panel results", r)
	}
	return want
}

// TestLayoutIn2DAnd3D generates a layout in Studio from an empty scene.
// Each view shows its own projection, and Play walks the same scripted
// route through either one: both visit the same rooms, keys and objective
// in the same order, and neither changes the authored scene. A room moved
// by hand and locked keeps its entities byte for byte when Ctrl+R and the
// panel's parameters regenerate the rest, each as one undo step. Ctrl
// commands are refused in Play, and a fresh app reopens the saved layout
// with the room still locked.
func TestLayoutIn2DAnd3D(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app := func() *core.App {
		a := core.NewApp(store.NewPlugin(), previewTypes{})
		must(a.Start())
		t.Cleanup(func() { _ = a.Shutdown() })
		return a
	}
	root := t.TempDir()
	must(os.WriteFile(filepath.Join(root, "level.scene"), []byte(`{"schema_version": 1, "entities": []}`+"\n"), 0600))
	must(os.WriteFile(filepath.Join(root, "level.scene.meta"), []byte(`{"schema_version": 1, "guid": "5d6e2f40-6a0b-4c1e-9f3a-2b7c8d9e0f13", "importer": "world.scene"}`+"\n"), 0600))
	s := &studio{root: root, path: "level.scene"}
	must(s.Init(app()))
	a := author{t: t, s: s, size: logical(1600, 1000, 1)}
	empty := snapshotOf(t, s)

	// Ctrl+R adds a layout as one undo step.
	a.key(keyRegenerate, true, 1)
	if s.layout == nil || s.layout.l == nil {
		t.Fatal("no layout", s.status)
	}
	all := s.layout.l.Pieces(s.layout.host)
	count := func(p layout.Projection) int {
		n := 0
		for _, pc := range all {
			if pc.Projection == p {
				n++
			}
		}
		return n
	}
	if len(s.nodes) != count(layout.Space) || s.nodes[0].piece == nil || s.nodes[0].piece.Projection != layout.Space {
		t.Fatal("the 3D view must show the 3D projection", len(s.nodes), count(layout.Space))
	}
	a.key(keyFlat, false, 1)
	if len(s.nodes) != count(layout.Flat) || s.nodes[0].piece.Projection != layout.Flat {
		t.Fatal("the 2D view must show the 2D projection", len(s.nodes))
	}
	a.key(keyFlat, false, 1)
	generated := snapshotOf(t, s)
	a.key(platform.KeyZ, true, 1)
	if !bytes.Equal(snapshotOf(t, s), empty) || s.layout != nil {
		t.Fatal("one undo must remove the whole layout")
	}
	a.key(platform.KeyY, true, 1)
	if !bytes.Equal(snapshotOf(t, s), generated) {
		t.Fatal("redo")
	}

	first := walkBoth(t, a)
	if !strings.Contains(first[len(first)-1], "objective") {
		t.Fatal(first)
	}

	// Play isolation: Ctrl commands are refused and Stop discards moves.
	a.key(keyPlay, false, 1)
	s.advance(30)
	for _, k := range []platform.Key{keyRegenerate, keyLockRoom} {
		a.key(k, true, 1)
		if !strings.Contains(s.status, "stop Play") {
			t.Fatal("Ctrl during Play", s.status)
		}
	}
	a.key(platform.KeyRight, false, 4)
	a.key(keyPlay, false, 1)
	if !bytes.Equal(snapshotOf(t, s), generated) {
		t.Fatal("Play changed the scene")
	}

	// Move the 2D key 0 a step and the 3D one too, then lock its room.
	l := s.layout.l
	room := l.Keys[0]
	var mine []uuid.UUID
	for _, p := range all {
		if p.Room == room {
			mine = append(mine, p.ID)
		}
		if p.Role != layout.Key || p.N != 0 {
			continue
		}
		if s.flat != (p.Projection == layout.Flat) {
			a.key(keyFlat, false, 1)
		}
		s.refresh(p.ID)
		if s.current().id != p.ID {
			t.Fatal("select", p.Name)
		}
		a.key(platform.KeyRight, false, 1)
	}
	a.key(keyLockRoom, true, 1)
	if !s.layout.l.IsLocked(room) || !strings.Contains(s.status, "Locked room") {
		t.Fatal("lock", s.status)
	}
	locked := sceneEntities(t, s)
	keep := func(when string) {
		t.Helper()
		now := sceneEntities(t, s)
		for _, id := range mine {
			if now[id] != locked[id] {
				t.Fatalf("%s changed a locked entity:\n%s\n%s", when, locked[id], now[id])
			}
		}
	}

	// Ctrl+R: the next seed that solves, one undo step.
	typer := numberTyper{t, s, a.size}
	typer.set("layout/Seed", "40+2")
	if s.layout.l.Seed != 42 || !s.layout.l.IsLocked(room) {
		t.Fatal("typed seed", s.layout.l.Seed, s.status)
	}
	typer.refuse("layout/Width", "17", "from 1 to 16")
	a.key(platform.KeyZ, true, 1)
	seed := s.layout.l.Seed
	before := snapshotOf(t, s)
	a.key(keyRegenerate, true, 1)
	if s.layout.l.Seed <= seed || !s.layout.l.IsLocked(room) {
		t.Fatal("regenerate", s.status)
	}
	keep("Ctrl+R")
	after := snapshotOf(t, s)
	if bytes.Equal(after, before) {
		t.Fatal("nothing regenerated")
	}
	a.key(platform.KeyZ, true, 1)
	if !bytes.Equal(snapshotOf(t, s), before) {
		t.Fatal("one undo must restore the layout before Ctrl+R")
	}
	a.key(platform.KeyY, true, 1)
	if !bytes.Equal(snapshotOf(t, s), after) {
		t.Fatal("redo Ctrl+R")
	}
	if got := walkBoth(t, a); !slices.Contains(got, "key 0") {
		t.Fatal(got)
	}

	// The panel's + on Loops regenerates with the new parameter or, when
	// the solver finds no way, shows its diagnostic and changes nothing.
	click := func(name string, dir int) {
		t.Helper()
		s.paint(a.size)
		for _, b := range s.buttons {
			if b.field == "layout/"+name && b.step == dir {
				s.hit(b.bounds.Min.Add(image.Pt(3, 3)), a.size, false)
				s.paint(a.size)
				return
			}
		}
		t.Fatal("no button", name)
	}
	// A locked room keeps its size: the panel refuses a new room size.
	held := snapshotOf(t, s)
	click("Room size", 1)
	if !strings.Contains(s.layout.problem, "room size") || !strings.Contains(s.status, "not regenerated") || !bytes.Equal(snapshotOf(t, s), held) {
		t.Fatal("room size with a locked room", s.status)
	}
	changed := false
	for range 6 {
		before := snapshotOf(t, s)
		loops := s.layout.l.Config.Loops
		click("Loops", 1)
		if s.layout.l.Config.Loops == loops+1 {
			changed = true
			t.Log(s.status)
			keep("Loops +")
			walkBoth(t, a)
			break
		}
		if s.layout.problem == "" || !strings.Contains(s.status, "not regenerated") || !bytes.Equal(snapshotOf(t, s), before) {
			t.Fatal("a refused regeneration must show why and change nothing", s.status)
		}
		t.Log(s.status)
		click("Seed", 1) // try the parameter again from the next seed
		if s.layout.problem == "" {
			keep("Seed +")
		}
	}
	if !changed {
		t.Fatal("Loops never regenerated", s.status)
	}

	// Save and reopen: the room is still locked and the routes agree.
	a.key(platform.KeyS, true, 1)
	saved, err := os.ReadFile(filepath.Join(root, "level.scene"))
	must(err)
	if sha256.Sum256(saved) != sha256.Sum256(snapshotOf(t, s)) {
		t.Fatal("save", s.status)
	}
	r := &studio{root: root, path: "level.scene"}
	must(r.Init(app()))
	b := author{t: t, s: r, size: a.size}
	if r.layout == nil || !r.layout.l.IsLocked(room) {
		t.Fatal("reload lost the layout")
	}
	walkBoth(t, b)
}

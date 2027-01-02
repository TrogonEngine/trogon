package studio

import (
	"bytes"
	"crypto/sha256"
	"image"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// author drives Studio's 2D view the way a person does: keys, clicks on
// sprites and the inspector's -/+ buttons, at one window size.
type author struct {
	t    *testing.T
	s    *studio
	size image.Point
}

// at returns the overlay point of a point on the XY plane.
func (a author) at(x, y float32) image.Point {
	c := a.s.camera2D(a.s.viewRect(a.size))
	return image.Pt(int(math.Round(float64(c.OffsetX+x*c.Scale))), int(math.Round(float64(c.OffsetY-y*c.Scale))))
}

// key presses key, with Ctrl if ctrl, and repaints like a frame does.
func (a author) key(key platform.Key, ctrl bool, times int) {
	for range times {
		a.s.execute(key, ctrl)
	}
	a.s.paint(a.size)
}

// drag picks the sprite at from and drops it at to, on the XY plane.
func (a author) drag(from, to [2]float32) {
	a.t.Helper()
	a.s.paint(a.size)
	a.s.hit(a.at(from[0], from[1]), a.size, false)
	if a.s.drag == nil {
		a.t.Fatal("no sprite at", from, a.s.status)
	}
	a.s.dragTo(a.at(to[0], to[1]), a.size)
	a.s.release()
	a.s.paint(a.size)
}

// pick selects the sprite at a point without moving it.
func (a author) pick(x, y float32) {
	a.drag([2]float32{x, y}, [2]float32{x, y})
}

// nudge drags a number of the 2D inspector by one step of the grid down (dir
// -1) or up (dir 1), or clicks a switch or the
// - and + of a step, paging with PgDn until it shows.
func (a author) nudge(field string, dir, times int) {
	a.t.Helper()
	for range times {
		a.s.fieldTop = 0
		a.s.paint(a.size)
		for page := 0; ; page++ {
			i := slices.IndexFunc(a.s.buttons, func(b button) bool {
				return b.field == field && (b.step == dir || b.role == "combobox" || b.role == "switch" && b.selected == (dir < 0))
			})
			if i < 0 {
				i = slices.IndexFunc(a.s.buttons, func(b button) bool { return b.field == field+"/value" })
			}
			if i >= 0 && a.s.buttons[i].role == "combobox" {
				a.s.hit(center(a.s.buttons[i].bounds), a.size, false)
				a.s.runMenu(dir + slices.IndexFunc(a.s.menu.items, func(it popupItem) bool { return it.icon == "check" }))
				break
			}
			if i >= 0 {
				at := center(a.s.buttons[i].bounds)
				a.s.hit(at, a.size, false)
				a.s.dragTo(at.Add(image.Pt(8*dir, 0)), a.size)
				a.s.release()
				break
			}
			if page == 8 {
				a.t.Fatal("no field", field, "on", a.s.current().name)
			}
			a.key(platform.KeyPageDown, false, 1)
		}
	}
	a.s.paint(a.size)
}

// play runs the route in a copy to its end, stops, and returns the
// result. The authored scene must not change.
func (a author) play() map2d.Result {
	a.t.Helper()
	doc := a.s.scene.Document
	before, err := doc.Snapshot()
	if err != nil {
		a.t.Fatal(err)
	}
	revision := doc.Revision()
	a.key(keyPlay, false, 1)
	if a.s.play == nil || a.s.route == nil {
		a.t.Fatal("Play did not start the route", a.s.status)
	}
	for range map2d.DefaultRoute.Len() + 1 {
		a.s.advance(1)
	}
	if !a.s.route.Done() || a.s.play == nil {
		a.t.Fatal("route", a.s.status)
	}
	a.key(keyPlay, false, 1)
	after, err := doc.Snapshot()
	if err != nil || !bytes.Equal(before, after) || doc.Revision() != revision || a.s.play != nil {
		a.t.Fatal("Play changed the authored map", err)
	}
	if !strings.Contains(a.s.status, "Route ") {
		a.t.Fatal("route result not shown", a.s.status)
	}
	return a.s.route.Result()
}

// TestAuthor2DMap authors a small platform map in Studio's 2D view with
// the inspector, starting from an empty scene: a player, two floor tiles
// (one edited in the inspector, one dragged), a wall moved with the arrow
// keys and a goal. The wall is first too high for the route's jumps;
// lowering its collision boundary lets the route reach the goal. Undo
// returns the earlier route result exactly and redo the later one; Play
// never changes the authored scene, even when the copy is edited. After
// a save, a fresh app reopens the map and Play gives the same result.
func TestAuthor2DMap(t *testing.T) {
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
	must(os.WriteFile(filepath.Join(root, "level.scene.meta"), []byte(`{"schema_version": 1, "guid": "5d6e2f40-6a0b-4c1e-9f3a-2b7c8d9e0f11", "importer": "world.scene"}`+"\n"), 0600))
	s := &studio{root: root, path: "level.scene"}
	must(s.Init(app()))
	a := author{t: t, s: s, size: logical(1280, 800, 1)}
	a.key(keyFlat, false, 1)
	if !s.flat || len(s.nodes) != 0 {
		t.Fatal("2D view", s.status)
	}

	// The player stands at the origin; a second one is refused.
	a.key(platform.KeyP, true, 1)
	a.key(platform.KeyP, true, 1)
	if len(s.nodes) != 1 || s.current().role != map2d.Player || !strings.Contains(s.status, "already has a player") {
		t.Fatal("player", s.nodes, s.status)
	}
	a.key(platform.KeyMinus, false, 4) // show ten metres each side

	// Floor A: edit the tile in the inspector to x -1..4, top at 0.
	a.key(platform.KeyN, true, 1)
	if s.current().role != map2d.Solid || s.current().local != (vec{1, 0, 0}) {
		t.Fatal("tile", s.current().local, s.status)
	}
	a.nudge("world.transform/position.x", 1, 2)
	a.nudge("world.transform/position.y", -1, 2)
	a.nudge("physics.collider/half_extents.x", 1, 8)
	if b := s.current().box; b != (map2d.Box{ID: s.current().id, MinX: -1, MinY: -1, MaxX: 4, MaxY: 0}) {
		t.Fatal("floor A", b)
	}

	// Floor B: drag the new tile's sprite to 8, -0.5 and widen it.
	a.key(platform.KeyN, true, 1)
	a.drag([2]float32{1, .25}, [2]float32{8, -.25})
	a.nudge("physics.collider/half_extents.x", 1, 10)
	if b := s.current().box; b.MinX != 5 || b.MaxX != 11 || b.MaxY != 0 {
		t.Fatal("floor B", b, s.status)
	}

	// The wall: arrows move it to 7, 0.75; its top is at 1.75.
	a.key(platform.KeyN, true, 1)
	wall := s.current().id
	a.key(platform.KeyRight, false, 24)
	a.key(platform.KeyUp, false, 3)
	a.nudge("physics.collider/half_extents.y", 1, 2)
	if b := s.current().box; b.MinX != 6.5 || b.MaxY != 1.75 || s.current().id != wall {
		t.Fatal("wall", b)
	}

	// The goal: a trigger dragged to 10, 1, two metres tall.
	a.key(platform.KeyG, true, 1)
	a.drag([2]float32{1, 0}, [2]float32{10, 1})
	a.nudge("physics.collider/half_extents.y", 1, 2)
	if n := s.current(); n.role != map2d.Goal || n.box.MinX != 9.5 || n.box.MaxY != 2 {
		t.Fatal("goal", n.box, n.role)
	}
	if len(s.nodes) != 5 {
		t.Fatal("map", len(s.nodes))
	}

	blocked := a.play()
	if blocked.Reached || blocked.Fell || math.Abs(float64(blocked.X-6.195)) > 1e-4 {
		t.Fatal("the wall must stop the route", blocked)
	}

	// Lower the wall's collision boundary: the route clears it.
	a.pick(7, 1)
	if s.current().id != wall {
		t.Fatal("pick wall", s.current().name)
	}
	a.nudge("physics.collider/half_extents.y", -1, 1)
	reached := a.play()
	if !reached.Reached || reached.GoalTick == 0 || reached == blocked {
		t.Fatal("the route must reach the goal", reached)
	}
	if again := a.play(); again != reached {
		t.Fatal("Play is not deterministic", again, reached)
	}

	// Undo the boundary change, then redo it.
	a.key(platform.KeyZ, true, 1)
	if got := a.play(); got != blocked {
		t.Fatal("undo must restore the blocked route", got, blocked)
	}
	a.key(platform.KeyY, true, 1)
	if got := a.play(); got != reached {
		t.Fatal("redo must restore the route", got, reached)
	}

	// Edits during Play change the copy only: the authored digest, its
	// journal and the recovery session stay as they were.
	files := func(dir string) map[string]string {
		out := map[string]string{}
		must(filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			out[p] = string(data)
			return err
		}))
		return out
	}
	snapshot, err := s.scene.Document.Snapshot()
	must(err)
	authored, journal := sha256.Sum256(snapshot), files(".engine/journal")
	session, err := os.ReadFile(project.SessionPath(root, s.path))
	must(err)
	a.key(keyPlay, false, 1)
	a.s.advance(10)
	a.pick(7, 1)
	a.nudge("physics.collider/half_extents.y", 1, 4)
	a.key(platform.KeyLeft, false, 2)
	if b := s.current().box; s.current().id != wall || b.MaxY != 2.5 || b.MinX != 6 {
		t.Fatal("the copy did not change", b)
	}
	a.key(platform.KeyZ, true, 1)
	if !strings.Contains(s.status, "stop Play") {
		t.Fatal("undo during Play", s.status)
	}
	a.s.advance(400)
	running := s.route.Result()
	a.key(keyPlay, false, 1)
	now, err := s.scene.Document.Snapshot()
	must(err)
	if sha256.Sum256(now) != authored || !maps.Equal(files(".engine/journal"), journal) || running == reached {
		t.Fatal("Play reached the authored map or its journal", running)
	}
	if data, err := os.ReadFile(project.SessionPath(root, s.path)); err != nil || !bytes.Equal(data, session) {
		t.Fatal("Play recorded its state", err)
	}
	if b := s.current().box; b.MaxY != 1.5 || b.MinX != 6.5 {
		t.Fatal("Stop did not discard the copy", b)
	}

	// Save, then reopen in a fresh app: Play gives the same result.
	a.key(platform.KeyS, true, 1)
	saved, err := os.ReadFile(filepath.Join(root, "level.scene"))
	must(err)
	if s.scene.Document.Dirty() || !bytes.Equal(saved, now) {
		t.Fatal("save", s.status)
	}
	r := &studio{root: root, path: "level.scene"}
	must(r.Init(app()))
	b := author{t: t, s: r, size: a.size}
	b.key(keyFlat, false, 1)
	if len(r.nodes) != 5 {
		t.Fatal("reload", len(r.nodes))
	}
	if got := b.play(); got != reached {
		t.Fatal("the reloaded map must give the same route", got, reached)
	}
	// The saved journal must restore the pre-save wall edit too.
	b.key(platform.KeyZ, true, 1)
	if got := b.play(); got != blocked {
		t.Fatal("reopened undo", got, r.status)
	}
	b.key(platform.KeyY, true, 1)
	if got := b.play(); got != reached || r.scene.Document.Dirty() {
		t.Fatal("reopened redo", got, r.status)
	}
	b.pick(7, 1)
	b.nudge("physics.collider/half_extents.y", 1, 1)
	if got := b.play(); got != blocked {
		t.Fatal("the raised wall must block the route again", got, blocked)
	}
	b.key(platform.KeyZ, true, 1)
	if got := b.play(); got != reached {
		t.Fatal("undo after reload", got, reached)
	}
}

// TestPlatformExample plays the example map with the default route.
func TestPlatformExample(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Shutdown() }()
	root := t.TempDir()
	s := &studio{root: root, path: "platform.scene"}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, s.path+suffix), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	p := author{t: t, s: s, size: logical(1280, 800, 1)}
	p.key(keyFlat, false, 1)
	if got := p.play(); !got.Reached {
		t.Fatal("the example map's route must reach the goal", got)
	}
	// Outside the 2D view, Play has no route.
	p.key(keyFlat, false, 1)
	p.key(keyPlay, false, 1)
	if s.play == nil || s.route != nil {
		t.Fatal("3D Play", s.status)
	}
}

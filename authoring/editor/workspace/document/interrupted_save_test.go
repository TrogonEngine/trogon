package document

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

var (
	roomR, roomM, roomQ = worldtest.ID(1), worldtest.ID(2), worldtest.ID(5)
	roomS               = worldtest.ID(6)
	lever, leverPrefab  = worldtest.ID(8), worldtest.ID(9)
	leverPart           = worldtest.ID(10)
)

// rooms writes two scenes with .meta sidecars: a holds r and m, b holds q,
// s and an instance of a one-part prefab.
func rooms(t *testing.T) (root string, guids map[string]uuid.UUID) {
	t.Helper()
	root = t.TempDir()
	guids = map[string]uuid.UUID{"a": worldtest.ID(101), "b": worldtest.ID(102)}
	entity := func(id uuid.UUID, x int) string {
		return fmt.Sprintf(`{"id":"%s","components":{"world.transform":{"position":[%d,0,0]}}}`, id, x)
	}
	files := map[string]string{
		"a": `{"schema_version":1,"entities":[` + entity(roomR, 1) + `,` + entity(roomM, 2) + `]}`,
		"b": `{"schema_version":1,"entities":[` + entity(roomQ, 5) + `,` + entity(roomS, 6) + `],"instances":[{"id":"` + lever.String() + `","prefab":"` + leverPrefab.String() + `"}]}`,
	}
	for name, body := range files {
		data, err := canonicalScene([]byte(body))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(root, name+".scene"), data, 0600))
		must(t, os.WriteFile(filepath.Join(root, name+".scene.meta"), fmt.Appendf(nil, `{"schema_version": 1, "guid": "%s", "importer": "scene"}`, guids[name]), 0600))
	}
	return root, guids
}

func leverSource(app *core.App) world.PrefabSource {
	return func(g uuid.UUID) (*world.Scene, bool) {
		part := `{"schema_version":1,"entities":[{"id":"` + leverPart.String() + `","components":{"world.transform":{"position":[0,1,0]}}}]}`
		sc, err := world.ParseScene([]byte(part), app.MustResource[*world.Types](), nil)
		return sc, g == leverPrefab && err == nil
	}
}

// openRooms opens room name (a or b) from root, b with its prefab.
func openRooms(t *testing.T, app *core.App, root, name string, recoverEdits bool) *Document {
	t.Helper()
	d, err := OpenWithPrefabs(app, root, name+".scene", Recovery{Replay: recoverEdits}, leverSource(app))
	must(t, err)
	return d
}

func startApp(t *testing.T) *core.App {
	t.Helper()
	a := core.NewApp(store.NewPlugin())
	must(t, a.Start())
	t.Cleanup(func() { _ = a.Shutdown() })
	return a
}

func place(id uuid.UUID, x float32) core.Command {
	return core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 0, 0}))
}

type crash struct{}

// TestInterruptedSaveAll edits room a, moves an entity from a to b and
// overrides a prefab field in b, then ends Save All after each number of
// published files. A fresh app replays both journals: the rooms come back
// with the same bytes and one undo history across both, and finishing the
// save, with the move applied or undone, neither applies an edit twice nor
// drops the history.
func TestInterruptedSaveAll(t *testing.T) {
	// Save All publishes a.scene, b.scene, then each save marker.
	for published := range 4 {
		for _, saveAt := range []int{3, 1} {
			t.Run(fmt.Sprint(published, saveAt), func(t *testing.T) { interruptSaveAll(t, published, saveAt) })
		}
	}
}

// stopSave ends the process, in effect, after Save All published so many files.
func stopSave(t *testing.T, published int, docs ...*Document) {
	t.Helper()
	files := 0
	beforePublish = func(string) {
		if files == published {
			panic(crash{})
		}
		files++
	}
	t.Cleanup(func() { beforePublish = nil })
	func() {
		defer func() {
			if r := recover(); r != (crash{}) {
				t.Fatal("save was not interrupted", r)
			}
		}()
		_ = SaveAll(docs)
	}()
	beforePublish = nil
}

func interruptSaveAll(t *testing.T, published, saveAt int) {
	root, guids := rooms(t)
	a := startApp(t)
	da, db := openRooms(t, a, root, "a", false), openRooms(t, a, root, "b", false)
	st, _ := world.StoreOf(da.World())
	index := world.NewRefIndex()
	for name, guid := range guids {
		data, err := os.ReadFile(filepath.Join(root, name+".scene"))
		must(t, err)
		must(t, index.IndexFile(guid, data, st.Types(), world.SceneMigrations(), leverSource(a)))
	}
	states := [][2][]byte{{snapshot(t, da), snapshot(t, db)}}
	step := func() { states = append(states, [2][]byte{snapshot(t, da), snapshot(t, db)}) }
	must(t, da.Edit("Move r", place(roomR, 10)))
	step()
	must(t, da.MoveTo(db, []uuid.UUID{roomM}, index, false))
	step()
	must(t, db.Edit("Override lever", place(world.SubID(lever, leverPart), 4)))
	step()
	if !bytes.Contains(states[3][1], []byte(`"overrides"`)) {
		t.Fatalf("no prefab override:\n%s", states[3][1])
	}

	stopSave(t, published, da, db)

	// Drop the app and both documents without closing them.
	b := startApp(t)
	da, db = openRooms(t, b, root, "a", true), openRooms(t, b, root, "b", true)
	docs := []*Document{da, db}
	check := func(i int, what string) {
		t.Helper()
		if got := [2][]byte{snapshot(t, da), snapshot(t, db)}; !bytes.Equal(got[0], states[i][0]) || !bytes.Equal(got[1], states[i][1]) {
			t.Fatalf("%s: rooms differ from step %d:\n%s\n%s", what, i, got[0], got[1])
		}
	}
	check(3, "recovered")
	if published == 1 {
		if err := DiscardChanges(docs...); !errors.Is(err, ErrPaired) {
			t.Fatalf("discard after only one half of the move was saved: %v", err)
		}
		check(3, "discard refused")
	}
	for i := 2; i >= 0; i-- {
		must(t, Navigate(docs, false))
		check(i, "undo")
	}
	for i := 1; i <= saveAt; i++ {
		must(t, Navigate(docs, true))
		check(i, "redo")
	}
	must(t, SaveAll(docs))
	for i, d := range docs {
		disk, err := os.ReadFile(d.path)
		must(t, err)
		if d.Dirty() || !bytes.Equal(disk, states[saveAt][i]) {
			t.Fatalf("save %s: dirty %v\n%s", d.path, d.Dirty(), disk)
		}
	}
	must(t, Navigate(docs, false))
	check(saveAt-1, "undo after save")
}

// TestRecoveredConflictChoice edits both rooms, including a prefab
// override, and drops the app unsaved. Meanwhile b's scene changes on disk:
// the same two fields get other values and an unrelated one moves. After
// replay, recovery lists both conflicts with their candidates, and Save All
// writes neither room until each conflict has an explicit choice.
func TestRecoveredConflictChoice(t *testing.T) {
	for _, choice := range []string{"mine", "disk", "field"} {
		t.Run(choice, func(t *testing.T) {
			root, _ := rooms(t)
			a := startApp(t)
			da, db := openRooms(t, a, root, "a", false), openRooms(t, a, root, "b", false)
			must(t, da.Edit("Move r", place(roomR, 10)))
			must(t, db.Edit("Move q", place(roomQ, 50)))
			must(t, db.Edit("Override lever", place(world.SubID(lever, leverPart), 4)))
			mineA, mineB := snapshot(t, da), snapshot(t, db)
			baseA, err := os.ReadFile(da.path)
			must(t, err)
			disk := mineB
			for _, r := range [][2]string{{"[50, 0, 0]", "[7, 0, 0]"}, {"[4, 0, 0]", "[9, 0, 0]"}, {"[6, 0, 0]", "[60, 0, 0]"}} {
				next := bytes.Replace(disk, []byte(r[0]), []byte(r[1]), 1)
				if bytes.Equal(next, disk) {
					t.Fatalf("no %s in\n%s", r[0], disk)
				}
				disk = next
			}
			must(t, os.WriteFile(db.path, disk, 0600))

			b := startApp(t)
			da, db = openRooms(t, b, root, "a", true), openRooms(t, b, root, "b", true)
			docs := []*Document{da, db}
			if c, err := da.RecoveryConflict(); c != nil || err != nil || da.PendingMerge() {
				t.Fatal("room a has no disk change", c, err)
			}
			if !bytes.Equal(snapshot(t, db), mineB) || !db.PendingMerge() {
				t.Fatal("replay lost the edits in b")
			}
			c, err := db.RecoveryConflict()
			must(t, err)
			if c == nil || len(c.Fields) != 2 {
				t.Fatal("expected two conflicts", c)
			}
			for i, want := range [][2]string{{"50", "7"}, {"4", "9"}} {
				f := c.Fields[i]
				if !bytes.Contains(f.Ours, []byte(want[0])) || !bytes.Contains(f.Theirs, []byte(want[1])) {
					t.Fatalf("conflict %s: ours %s, theirs %s", f.Path, f.Ours, f.Theirs)
				}
			}
			// Undo still crosses both rooms in commit order.
			must(t, Navigate(docs, false))
			must(t, Navigate(docs, true))
			if !bytes.Equal(snapshot(t, db), mineB) || !bytes.Equal(snapshot(t, da), mineA) {
				t.Fatal("undo and redo changed the rooms")
			}

			unchanged := func(what string) {
				t.Helper()
				for path, want := range map[string][]byte{da.path: baseA, db.path: disk} {
					got, err := os.ReadFile(path)
					must(t, err)
					if !bytes.Equal(got, want) {
						t.Fatalf("%s wrote %s", what, path)
					}
				}
			}
			saveErr := SaveAll(docs)
			if _, ok := errors.AsType[*Conflict](saveErr); !ok {
				t.Fatal("saved without a choice", saveErr)
			}
			unchanged("Save All")
			want := map[string]string{"mine": "[50, 0, 0]|[4, 0, 0]", "disk": "[7, 0, 0]|[9, 0, 0]", "field": "[50, 0, 0]|[9, 0, 0]"}[choice]
			switch choice {
			case "mine":
				c.Choose(merge.Ours)
			case "disk":
				c.Choose(merge.Theirs)
			case "field":
				c.Resolution.Choices[c.Fields[0].Path] = merge.Ours
				err := SaveResolved(docs, map[*Document]Resolution{db: c.Resolution})
				if rest, ok := errors.AsType[*Conflict](err); !ok || len(rest.Fields) != 1 || rest.Fields[0].Path != c.Fields[1].Path {
					t.Fatal("saved with a field left open", err)
				}
				unchanged("a partial choice")
				c.Resolution.Choices[c.Fields[1].Path] = merge.Theirs
			}
			must(t, SaveResolved(docs, map[*Document]Resolution{db: c.Resolution}))
			gotA, err := os.ReadFile(da.path)
			must(t, err)
			gotB, err := os.ReadFile(db.path)
			must(t, err)
			if !bytes.Equal(gotA, mineA) || da.Dirty() || db.Dirty() || db.PendingMerge() {
				t.Fatal("room a or the save state", da.Dirty(), db.Dirty())
			}
			for _, v := range append(strings.Split(want, "|"), "[60, 0, 0]") {
				if !bytes.Contains(gotB, []byte(v)) {
					t.Fatalf("%s: missing %s in\n%s", choice, v, gotB)
				}
			}
		})
	}
}

// The two halves of a room move reach the disk apart. When the process ends
// between them, the half that is there restores the other.
func TestHalfWrittenMove(t *testing.T) {
	for _, lost := range []string{"a", "b"} {
		for crossings := 1; crossings <= 3; crossings++ {
			for _, first := range []string{"a", "b"} {
				t.Run(fmt.Sprint("lost=", lost, " crossings=", crossings, " first=", first), func(t *testing.T) {
					halfWrittenMove(t, lost, crossings, first)
				})
			}
		}
	}
}

func halfWrittenMove(t *testing.T, lost string, crossings int, first string) {
	root, _ := rooms(t)
	a := startApp(t)
	da, db := openRooms(t, a, root, "a", false), openRooms(t, a, root, "b", false)
	docs := []*Document{da, db}
	before := [2][]byte{snapshot(t, da), snapshot(t, db)}
	log := map[string]string{"a": da.journal.path, "b": db.journal.path}[lost]
	var size int64
	var moved [2][]byte
	for i := range crossings {
		if info, err := os.Stat(log); err == nil {
			size = info.Size()
		}
		if i == 0 {
			must(t, da.MoveTo(db, []uuid.UUID{roomM}, world.NewRefIndex(), false))
			moved = [2][]byte{snapshot(t, da), snapshot(t, db)}
		} else {
			must(t, Navigate(docs, i == 2))
		}
	}
	must(t, os.Truncate(log, size))

	b := startApp(t)
	open := map[string]*Document{}
	for _, name := range []string{first, map[string]string{"a": "b", "b": "a"}[first]} {
		open[name] = openRooms(t, b, root, name, true)
	}
	docs = []*Document{open["a"], open["b"]}
	check := func(what string, want [2][]byte) {
		t.Helper()
		if a, b := snapshot(t, docs[0]), snapshot(t, docs[1]); !bytes.Equal(a, want[0]) || !bytes.Equal(b, want[1]) {
			t.Fatalf("%s:\n%s\n%s", what, a, b)
		}
	}
	there := crossings != 2
	if there {
		check("recovered", moved)
	} else {
		check("recovered", before)
	}
	must(t, Navigate(docs, !there))
	must(t, Navigate(docs, there))
	must(t, docs[0].Edit("later", place(roomR, 77)))
	must(t, SaveAll(docs))
	must(t, Navigate(docs, false))
	if there {
		must(t, Navigate(docs, false))
		check("undone", before)
	}
	must(t, SaveAll(docs))
}

package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// placedObject returns an object of the open scene that has a place.
func placedObject(t *testing.T, e *studio) uuid.UUID {
	t.Helper()
	st, _ := world.StoreOf(e.scene.Document.World())
	for i := range st.Len() {
		if st.Has(st.At(i), world.TransformComponentID) {
			return st.ID(st.At(i))
		}
	}
	t.Fatal("no object with a place")
	return uuid.UUID{}
}

// A scene with a prefab goes on being saved after the prefab file moved.
func TestMovePrefabOfOpenScene(t *testing.T) {
	s := newAssetStudio(t)
	s.must(os.Mkdir(filepath.Join(s.root, "assets", "props"), 0o755))
	s.execute(platform.KeyN, true)
	_, err := s.scene.Document.MakePrefab("assets/cube.prefab", []uuid.UUID{placedObject(t, s.studio)})
	s.must(err)
	s.must(s.saveAll(false))
	s.toggleAssets()
	s.wait()
	s.moveInto([]string{"assets/cube.prefab"}, "assets/props")
	s.wait()
	if !s.exists("assets/props/cube.prefab") {
		t.Fatal(s.assetPanel.note)
	}
	s.execute(platform.KeyN, true)
	if !s.unsaved() {
		t.Fatal("nothing added")
	}
	s.must(s.saveAll(false))
}

// A rollback that takes a prefab out, brings it back or only changes it also
// shows in the open scene, which can be edited and saved after that.
func TestFileHistoryPrefab(t *testing.T) {
	e, a := historyStudio(t)
	e.closeSheet()
	name := "assets/cube.prefab"
	newest := func(path string) uint64 {
		for _, r := range e.versions.rows {
			if r.Path == path {
				return r.Seq
			}
		}
		return 0
	}
	latest := func() (seq uint64) {
		for _, r := range e.versions.rows {
			seq = max(seq, r.Seq)
		}
		return seq
	}
	before, scene := latest(), newest("marker.scene")
	id := placedObject(t, e)
	if _, err := e.scene.Document.MakePrefab(name, []uuid.UUID{id}); err != nil {
		t.Fatal(err)
	}
	e.refresh(uuid.UUID{})
	if err := e.saveAll(false); err != nil {
		t.Fatal(err)
	}
	until(t, e, a, "prefab", func() bool {
		return newest(name) > 0 && newest(name+".meta") > 0 && newest("marker.scene") > scene
	})
	made := latest()

	back := func(seq uint64, dir string, undo bool) {
		t.Helper()
		e.status = ""
		e.rollBack(seq, dir, undo)
		until(t, e, a, "rollback", func() bool {
			if e.versions.err != nil {
				t.Fatal("history stopped", e.versions.err)
			}
			if !e.versions.busy && e.sheet != nil && e.sheet.problem != "" {
				t.Fatalf("rollback to %d %q: %s", seq, dir, e.sheet.problem)
			}
			return !e.versions.busy && e.status != ""
		})
		if !strings.HasPrefix(e.status, "Rolled back") && e.status != "The rollback is undone" {
			t.Fatal(e.status)
		}
		until(t, e, a, "list", func() bool { return latest() >= e.versions.undone })
	}
	add := func() {
		t.Helper()
		e.closeSheet()
		e.execute(platform.KeyN, true)
		if !e.unsaved() {
			t.Fatal("nothing added")
		}
		if err := e.saveAll(false); err != nil {
			t.Fatal(err)
		}
	}
	shown := func() int { return len(e.scene.Document.InstanceMembers(instanceOf(e))) }
	back(before, "", false)
	if shown() != 0 {
		t.Fatal("the instance stays")
	}
	saved := newest("marker.scene")
	add()
	until(t, e, a, "save", func() bool { return newest("marker.scene") > saved })
	back(made, "", false)
	if shown() == 0 {
		t.Fatal("the instance does not come back")
	}

	// Only the prefab goes back. The scene is the same in both versions.
	old, edit := readProject(t, e, name), newest(name)
	writeProject(t, e, name, old+"\n")
	until(t, e, a, "prefab edit", func() bool { return newest(name) > edit })
	back(newest(name)-1, name, false)
	back(e.versions.undo, e.versions.undoIn, true)
	if readProject(t, e, name) != old+"\n" {
		t.Fatal("the prefab stays")
	}
	add()
}

// instanceOf returns the first prefab instance of the open scene, if any.
func instanceOf(e *studio) uuid.UUID {
	d := e.scene.Document
	st, _ := world.StoreOf(d.World())
	for i := range st.Len() {
		if in, _, ok := d.InstanceOf(st.ID(st.At(i))); ok {
			return in
		}
	}
	return uuid.UUID{}
}

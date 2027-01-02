package document

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func reload(t *testing.T, d *Document) error {
	t.Helper()
	return d.InspectExternal(sha256.Sum256(readPart(t, d.path)))
}

func moveDoor(x float32) core.Command {
	return core.SetField(worldtest.ID(doorObj), world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 0, 0}))
}

// Scenes name a prefab by its GUID, so its file can go to another folder.
func TestMovedPrefab(t *testing.T) {
	a, root := makeRoom(t)
	d := openRoom(t, a, root, true)
	_, err := d.MakePrefab("lamp.prefab", []uuid.UUID{worldtest.ID(lampObj)})
	must(t, err)
	must(t, d.Save())
	must(t, os.Mkdir(filepath.Join(root, "props"), 0o700))
	for _, name := range []string{"lamp.prefab", "lamp.prefab.meta"} {
		must(t, os.Rename(filepath.Join(root, name), filepath.Join(root, "props", name)))
	}
	must(t, d.CheckPrefabs())
	must(t, d.Edit("move", moveDoor(9)))
	must(t, d.Save())
	_, err = d.Delete([]uuid.UUID{worldtest.ID(switchObj)})
	must(t, err)
	must(t, d.Save())

	name := filepath.Join(root, "props", "lamp.prefab")
	must(t, os.WriteFile(name, append(readPart(t, name), ' '), 0o600))
	must(t, d.Undo())
	if err := d.Save(); !errors.Is(err, ErrExternal) {
		t.Fatal("saved over a changed prefab:", err)
	}
}

// A reload also follows the prefabs that came and went with the scene.
func TestReloadPrefabs(t *testing.T) {
	for _, replay := range []bool{false, true} {
		a, root := makeRoom(t)
		d := openRoom(t, a, root, replay)
		files := []string{"room.scene", "lamp.prefab", "lamp.prefab.meta"}
		old := readPart(t, d.path)
		_, err := d.MakePrefab("lamp.prefab", []uuid.UUID{worldtest.ID(lampObj)})
		must(t, err)
		must(t, d.Save())
		var with [][]byte
		for _, name := range files {
			with = append(with, readPart(t, filepath.Join(root, name)))
		}

		must(t, os.WriteFile(d.path, old, 0o600))
		for _, name := range files[1:] {
			must(t, os.Remove(filepath.Join(root, name)))
		}
		must(t, reload(t, d))
		must(t, d.Edit("move", moveDoor(9)))
		must(t, d.Save())
		_, err = d.Delete([]uuid.UUID{worldtest.ID(switchObj)})
		must(t, err)
		must(t, d.Save())
		must(t, d.Close())

		// This time the scene was opened without any prefab.
		must(t, os.WriteFile(d.path, old, 0o600))
		must(t, os.RemoveAll(filepath.Join(root, ".engine")))
		d = openRoom(t, a, root, replay)
		for i, name := range files {
			must(t, os.WriteFile(filepath.Join(root, name), with[i], 0o600))
		}
		must(t, reload(t, d))
		if len(d.original.Instances) != 1 {
			t.Fatal("no instance after the reload")
		}
		must(t, d.Edit("move", moveDoor(9)))
		must(t, d.Save())
		must(t, d.Close())
	}
}

// The scene shows what a prefab holds now, whether or not its own file
// changed too.
func TestReloadPrefabContents(t *testing.T) {
	for _, both := range []bool{false, true} {
		a, root, refs := prefabRoom(t)
		d := openRoom(t, a, root, true)
		name := filepath.Join(root, "lamp.prefab")
		lamp := readPart(t, name)
		must(t, os.WriteFile(name, bytes.Replace(lamp, []byte("[1,0,0]"), []byte("[0,1,0]"), 1), 0o600))
		if both {
			must(t, os.WriteFile(d.path, append(readPart(t, d.path), ' '), 0o600))
		}
		must(t, reload(t, d))
		green := core.Vec3Value([3]float32{0, 1, 0})
		assertLamp(t, d, refs[0], green, green, false)
		must(t, d.CheckPrefabs())
		must(t, d.Edit("blue", core.SetField(refs[0].Entity, refs[0].Component, refs[0].Field, blueLamp)))
		must(t, d.Save())

		// Unsaved edits stay, and the change is reported.
		must(t, d.Edit("back", core.SetField(refs[0].Entity, refs[0].Component, refs[0].Field, green)))
		must(t, os.WriteFile(name, lamp, 0o600))
		if err := reload(t, d); !errors.Is(err, ErrExternal) || !d.Dirty() {
			t.Fatal("reloaded over an edit:", err)
		}
	}
}

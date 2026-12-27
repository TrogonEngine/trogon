package document

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
)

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

package studio

import (
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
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

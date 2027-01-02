package document

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ReadSaved reads a scene of the project in root as it was last saved, with
// its prefabs expanded. It writes nothing and pays no attention to a journal,
// so it also works in a folder that can only be read and while an editor
// holds unsaved edits.
func ReadSaved(types *world.Types, root, name string) (*world.Scene, error) {
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		return nil, err
	}
	if err := merge.CheckMarkers(data); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	scene, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil || len(scene.Instances) == 0 {
		return scene, err
	}
	files, err := readPrefabFiles(root, types, nil)
	if err != nil {
		return nil, err
	}
	flat, _, err := world.Expand(scene, files.source, types)
	if files.err != nil {
		return nil, files.err
	}
	return flat, err
}

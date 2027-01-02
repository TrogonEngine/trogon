package project

import (
	"os"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// PlayWorld is the name of the world that Play makes for a scene.
func PlayWorld(scene assets.GUID) string { return "play:" + scene.String() }

// SceneGUID reads the ID of a scene of the project in root from its .meta file.
func SceneGUID(root, name string) (assets.GUID, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return assets.GUID{}, err
	}
	defer dir.Close()
	meta, err := sceneMeta(dir, name)
	if err != nil {
		return assets.GUID{}, err
	}
	return meta.GUID, nil
}

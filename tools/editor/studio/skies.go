package studio

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake/ibl"
	env "github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

func panoramas(project string) ([]string, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var names []string
	err = fs.WalkDir(root.FS(), "assets", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			if name == "assets" && os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if e.Type().IsRegular() && strings.HasSuffix(strings.ToLower(name), ".hdr") {
			names = append(names, name)
		}
		return nil
	})
	return names, err
}

func bakeSky(project, name string, size uint32) (*env.Map, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 128 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("HDR panorama exceeds 128 MiB")
	}
	return ibl.Bake(data, size)
}

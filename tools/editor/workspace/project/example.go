package project

import (
	"io/fs"
	"os"
	"path"
)

// CreateExample copies the project in files to dir, which must be new or
// empty, and opens it at scene.
func CreateExample(dir, name, scene string, files fs.FS) error {
	if err := newFolder(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = fs.WalkDir(files, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, file)
		if err != nil {
			return err
		}
		if err := root.MkdirAll(path.Dir(file), 0o755); err != nil {
			return err
		}
		return createFile(root, file, data)
	})
	if err != nil {
		return err
	}
	f, err := ReadSettings(dir)
	if err != nil {
		return err
	}
	s := f.Values
	s.Name, s.Startup.Scenes = name, []string{scene}
	return f.Save(s)
}

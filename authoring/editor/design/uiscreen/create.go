package uiscreen

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
)

// Create writes a new screen that starts as the designer starts one. It
// never replaces a file.
func Create(root, name string, o screen.Options) error {
	if path.Ext(name) != screen.Ext || !filepath.IsLocal(name) {
		return errors.New("expected a project-relative .screen path")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	text := designer.NewEditor(path.Base(name), "", o).Text()
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists already", name)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		err = errors.Join(err, dir.Remove(name))
	}
	return err
}

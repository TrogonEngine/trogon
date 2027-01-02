package studio

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// askPart names a reusable part, which gets a file of its own beside the
// screen, and puts it where the selected widgets are.
func (e *studio) askPart() {
	folder := e.screenFolder()
	e.showSheet(&sheet{name: "part", title: "Make a reusable part", note: "Other screens in " + folderName(folder) + " can use it. A change in it shows in all of them", ask: "Name, such as HealthBar", done: "Make",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(name string) error {
			d := &e.design
			if err := d.desk.CheckPart(name); err != nil {
				return err
			}
			file := folder + "/" + name + screen.Ext
			if folder == "." {
				file = name + screen.Ext
			}
			if taken, err := e.nameTaken(file); err != nil {
				return err
			} else if taken != "" {
				return fmt.Errorf("%s exists already", taken)
			}
			err := d.desk.MakePart(name, func(text string) error { return writeNew(e.root, file, text) }, func() error { return removeFile(e.root, file) })
			if err != nil {
				return err
			}
			e.closeSheet()
			d.touched()
			e.refreshScreens()
			e.rereadAssets()
			e.status = "Made a part    /    " + file
			e.redraw()
			return nil
		}})
}

// writeNew writes a file of the project that must not exist yet.
func writeNew(root, name, text string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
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

func removeFile(root, name string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	return errors.Join(dir.Remove(name), dir.Close())
}

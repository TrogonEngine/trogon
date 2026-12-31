package project

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"

	"github.com/trogonengine/trogon/motion"
)

// MotionAsset remembers exactly which version the artist opened. Publishing
// under another name makes a new file, never replacing somebody else's work.
type MotionAsset struct {
	name string
	data []byte
}

func (a MotionAsset) Name() string { return a.name }

var compositionName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func motionPath(name string) (string, error) {
	if !compositionName.MatchString(name) {
		return "", errors.New("use a motion name of up to 64 letters, digits, dashes or underscores")
	}
	return path.Join("motion", name+".motion"), nil
}

func OpenMotion(dir, name string) (MotionAsset, motion.Document, error) {
	var a MotionAsset
	var d motion.Document
	file, err := motionPath(name)
	if err != nil {
		return a, d, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return a, d, err
	}
	defer root.Close()
	info, err := root.Lstat(file)
	if err != nil {
		return a, d, err
	}
	if !info.Mode().IsRegular() || info.Size() > motion.MaxFileBytes {
		return a, d, errors.New("expected a regular composition under 16 MiB")
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return a, d, err
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return a, d, err
	}
	return MotionAsset{name: name, data: data}, d, nil
}

func (a *MotionAsset) Publish(dir, name string, d motion.Document) error {
	file, err := motionPath(name)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := d.Compile(root.FS()); err != nil {
		return err
	}
	if slices.ContainsFunc(d.Layers, func(l motion.Layer) bool { return l.Kind == "image" }) {
		files, err := gameFiles(root.FS())
		if err != nil {
			return err
		}
		for _, l := range d.Layers {
			if l.Kind == "image" && !slices.Contains(files, l.File) {
				return fmt.Errorf("move %s into a folder included in the game", l.File)
			}
		}
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > motion.MaxFileBytes {
		return errors.New("composition exceeds 16 MiB")
	}
	if err := root.Mkdir("motion", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if info, err := root.Lstat("motion"); err != nil || !info.IsDir() {
		return errors.New("motion must be a project directory")
	}
	if name != a.name {
		if err := createFile(root, file, data); err != nil {
			return fmt.Errorf("open the composition first or choose a new name: %w", err)
		}
	} else {
		tmp := path.Join("motion", ".publish-"+rand.Text())
		if err := createFile(root, tmp, data); err != nil {
			return err
		}
		info, err := root.Lstat(file)
		if err == nil && (!info.Mode().IsRegular() || info.Size() != int64(len(a.data))) {
			err = errors.New("composition changed on disk")
		}
		if err == nil {
			var current []byte
			current, err = root.ReadFile(file)
			if err == nil && !bytes.Equal(a.data, current) {
				err = errors.New("composition changed on disk")
			}
		}
		if err == nil {
			err = root.Rename(tmp, file)
		}
		if err != nil {
			return errors.Join(err, root.Remove(tmp))
		}
	}
	*a = MotionAsset{name: name, data: data}
	return nil
}

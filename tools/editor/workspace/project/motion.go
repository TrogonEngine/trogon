package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"

	"github.com/trogonengine/trogon/presentation/motion"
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
	data, err := readSource(root, file, motion.MaxFileBytes, &d)
	if err != nil {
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
	if err := publishSource(root, file, name, data, a.name, a.data); err != nil {
		return err
	}
	*a = MotionAsset{name: name, data: data}
	return nil
}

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

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// AnimationFile keeps the starting bytes for a checked save.
type AnimationFile struct {
	name string
	data []byte
}

func (a AnimationFile) Name() string { return a.name }

// Check verifies that the clip being attached is the one last previewed.
func (a AnimationFile) Check(dir string) error {
	current, _, err := OpenAnimation(dir, a.name)
	if err != nil {
		return err
	}
	if !bytes.Equal(a.data, current.data) {
		return errors.New("animation changed on disk. Open it again before attaching")
	}
	return nil
}

func animationPath(name string) (string, error) {
	if !compositionName.MatchString(name) {
		return "", errors.New("use a clip name of up to 64 letters, digits, dashes or underscores")
	}
	return path.Join("animations", name+".clip"), nil
}

func OpenAnimation(dir, name string) (AnimationFile, entity.Clip, error) {
	var a AnimationFile
	var c entity.Clip
	file, err := animationPath(name)
	if err != nil {
		return a, c, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return a, c, err
	}
	defer root.Close()
	data, err := readSource(root, file, entity.MaxBytes, &c)
	if err != nil {
		return a, c, err
	}
	return AnimationFile{name, data}, c, nil
}

func readSceneAnimations(root string, st world.Store) (entity.Library, error) {
	return entity.Prepare(st, func(name string) (entity.Clip, error) {
		_, clip, err := OpenAnimation(root, name)
		return clip, err
	})
}

func (a *AnimationFile) Save(dir, name string, c entity.Clip, types *world.Types) error {
	file, err := animationPath(name)
	if err != nil {
		return err
	}
	if _, err := c.Bind(types); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > entity.MaxBytes {
		return errors.New("clip exceeds 8 MiB")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := publishSource(root, file, name, data, a.name, a.data); err != nil {
		return err
	}
	*a = AnimationFile{name, data}
	return nil
}

func readSource(root *os.Root, file string, limit int64, out any) ([]byte, error) {
	info, err := root.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("expected a regular file up to %d MiB", limit>>20)
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, err
	}
	return data, nil
}

func publishSource(root *os.Root, file, name string, data []byte, previousName string, previousData []byte) error {
	folder := path.Dir(file)
	if err := root.Mkdir(folder, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if info, err := root.Lstat(folder); err != nil || !info.IsDir() {
		return fmt.Errorf("%s must be a project directory", folder)
	}
	if name != previousName {
		if err := createFile(root, file, data); err != nil {
			return fmt.Errorf("open the file first or choose a new name: %w", err)
		}
	} else {
		tmp := path.Join(folder, ".publish-"+rand.Text())
		if err := createFile(root, tmp, data); err != nil {
			return err
		}
		info, err := root.Lstat(file)
		if err == nil && (!info.Mode().IsRegular() || info.Size() != int64(len(previousData))) {
			err = errors.New("file changed on disk")
		}
		if err == nil {
			var current []byte
			current, err = root.ReadFile(file)
			if err == nil && !bytes.Equal(previousData, current) {
				err = errors.New("file changed on disk")
			}
		}
		if err == nil {
			err = root.Rename(tmp, file)
		}
		if err != nil {
			return errors.Join(err, root.Remove(tmp))
		}
	}
	return nil
}

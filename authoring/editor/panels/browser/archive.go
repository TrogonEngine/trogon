package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// References matches canonical GUIDs, including those of the parts of a
// glTF or MaterialX file. A serialized reference in an opaque component
// counts too.
type References map[uuid.UUID]bool

func (ids References) Contains(data []byte) bool {
	// Avoid scanning the document once per subasset.
	for len(data) >= 36 {
		i := bytes.IndexByte(data, '-')
		if i < 0 {
			return false
		}
		if i >= 8 && i+28 <= len(data) && data[i+5] == '-' && data[i+10] == '-' && data[i+15] == '-' {
			if id, err := uuid.Parse(string(data[i-8 : i+28])); err == nil && ids[id] {
				return true
			}
		}
		data = data[i+1:]
	}
	return false
}

// Archive keeps both original files recoverable outside the browser index.
// The caller serializes file operations. Check live documents after disk
// scanning so a dirty in-memory reference also prevents removal.
func Archive(ctx context.Context, root *os.Root, item Item, live func(References) error) (string, error) {
	if !valid(item.Path) {
		return "", fs.ErrInvalid
	}
	m, err := meta(root, item.Path)
	if err != nil {
		return "", err
	}
	if m.GUID != item.ID {
		return "", fmt.Errorf("asset identity changed")
	}
	ids := References{item.ID.UUID(): true}
	if hasParts(item.Path) {
		data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
		if err != nil {
			return "", err
		}
		outputs, err := parts(ctx, root, item.Path, m, data)
		if err != nil {
			return "", err
		}
		for _, out := range outputs {
			ids[out.GUID.UUID()] = true
		}
	}
	n := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		n++
		if n > 100000 {
			return fmt.Errorf("too many files")
		}
		if d.IsDir() || name == item.Path || name == item.Path+bake.MetaExt {
			return nil
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".scene", ".prefab", ".material", ".json", ".meta", ".gltf", ".level":
			data, err := read(root, name, assets.DefaultLimits().MaxFileBytes)
			if err != nil {
				return err
			}
			if ids.Contains(data) {
				return fmt.Errorf("referenced by %s", name)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if live != nil {
		if err = live(ids); err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Revalidate the source and metadata immediately before the first link.
	info, err := root.Lstat(item.Path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fs.ErrInvalid
	}
	current, err := meta(root, item.Path)
	if err != nil {
		return "", err
	}
	if current.GUID != item.ID {
		return "", fmt.Errorf("asset identity changed")
	}
	dir := ".trash-" + uuid.NewV4().String()
	if err = root.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	dst := dir + "/" + path.Base(item.Path)
	if err = root.Link(item.Path, dst); err != nil {
		return "", errors.Join(err, root.Remove(dir))
	}
	if err = root.Link(item.Path+bake.MetaExt, dst+bake.MetaExt); err != nil {
		return "", errors.Join(err, root.Remove(dst), root.Remove(dir))
	}
	if err = root.Remove(item.Path); err != nil {
		return "", errors.Join(err, root.Remove(dst), root.Remove(dst+bake.MetaExt), root.Remove(dir))
	}
	if err = root.Remove(item.Path + bake.MetaExt); err != nil {
		// Never remove the archive if the source could not be restored.
		return "", fmt.Errorf("backup retained at %s: %w", dst, errors.Join(err, root.Link(dst, item.Path)))
	}
	return dst, nil
}

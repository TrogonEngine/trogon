package browser

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// History belongs to one browser session. Keep the last content digest
// while the source is missing but its sidecar still has the original ID.
type History map[Item][32]byte

func digest(root *os.Root, name string) ([32]byte, error) {
	var sum [32]byte
	info, err := root.Lstat(name)
	if err != nil {
		return sum, err
	}
	limit := assets.DefaultLimits().MaxFileBytes
	if !info.Mode().IsRegular() || info.Size() > limit {
		return sum, fs.ErrInvalid
	}
	f, err := root.Open(name)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, limit+1))
	if err != nil {
		return sum, err
	}
	if n != info.Size() {
		return sum, fmt.Errorf("source changed while reading %s", name)
	}
	h.Sum(sum[:0])
	return sum, nil
}

func (old History) Refresh(ctx context.Context, root *os.Root, items []Item) (History, error) {
	next := History{}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sum, err := digest(root, item.Path)
		if err != nil {
			return nil, err
		}
		next[item] = sum
	}
	for item, sum := range old {
		if _, ok := next[item]; ok {
			continue
		}
		if m, err := meta(root, item.Path); err == nil && m.GUID == item.ID {
			next[item] = sum
		}
	}
	return next, nil
}

// Recover transfers exactly one orphaned sidecar. It never guesses
// between identical files or changes the source bytes.
func (h History) Recover(ctx context.Context, root *os.Root) (Item, error) {
	var missing Item
	for item := range h {
		if _, err := root.Lstat(item.Path); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if m, err := meta(root, item.Path); err != nil || m.GUID != item.ID {
			continue
		}
		if missing.Path != "" {
			return Item{}, fmt.Errorf("multiple orphaned sidecars, match them manually")
		}
		missing = item
	}
	if missing.Path == "" {
		return Item{}, fmt.Errorf("no known orphaned sidecar")
	}
	var target string
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() && name != "." && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if !d.Type().IsRegular() || !valid(name) || !strings.EqualFold(path.Ext(name), path.Ext(missing.Path)) {
			return nil
		}
		if _, err := root.Lstat(name + bake.MetaExt); err == nil {
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		sum, err := digest(root, name)
		if err != nil {
			return err
		}
		if sum == h[missing] {
			if target != "" {
				return fmt.Errorf("ambiguous match for %s, keep only one candidate", missing.Path)
			}
			target = name
		}
		return nil
	})
	if err != nil {
		return Item{}, err
	}
	if target == "" {
		return Item{}, fmt.Errorf("no identical source for %s", missing.Path)
	}
	if problems := bake.PathProblems([]string{target}); len(problems) > 0 {
		return Item{}, fmt.Errorf("%s", problems[0].String())
	}
	if _, err = root.Lstat(missing.Path); !errors.Is(err, fs.ErrNotExist) {
		return Item{}, fmt.Errorf("source reappeared")
	}
	m, err := meta(root, missing.Path)
	if err != nil || m.GUID != missing.ID {
		return Item{}, fmt.Errorf("sidecar changed")
	}
	if sum, err := digest(root, target); err != nil || sum != h[missing] {
		return Item{}, fmt.Errorf("destination changed")
	}
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	from, to := missing.Path+bake.MetaExt, target+bake.MetaExt
	if err := root.Link(from, to); err != nil {
		return Item{}, err
	}
	if err := root.Remove(from); err != nil {
		return Item{}, errors.Join(err, root.Remove(to))
	}
	missing.Path = target
	return missing, nil
}

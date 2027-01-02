package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
	"golang.org/x/mod/modfile"
)

// SelectSDK preserves unrelated modules and replacements. An empty checkout
// selects the version required in go.mod. Embedded copies are never replaced.
func SelectSDK(root, checkout string, embed bool) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return err
	}
	mod, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		return err
	}
	var version string
	for _, r := range mod.Require {
		if r.Mod.Path == engineModule {
			version = r.Mod.Version
		}
	}
	if checkout == "" && version == "" {
		return errors.New("pin an engine requirement in go.mod first")
	}
	for _, r := range mod.Replace {
		if r.Old.Path == engineModule {
			return errors.New("the engine is already overridden by a go.mod replacement")
		}
	}
	path := filepath.Join(root, "go.work")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		b = []byte("go " + goVersion + "\nuse .\n")
	} else if err != nil {
		return err
	}
	w, err := modfile.ParseWork(path, b, nil)
	if err != nil {
		return err
	}
	isEngine := func(dir string) bool {
		b, e := os.ReadFile(filepath.Join(dir, "go.mod"))
		return e == nil && modfile.ModulePath(b) == engineModule
	}
	for _, u := range w.Use {
		dir := filepath.FromSlash(u.Path)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		if isEngine(dir) {
			if dir == root {
				return errors.New("choose a game project")
			}
			if err = w.DropUse(u.Path); err != nil {
				return err
			}
		}
	}
	for _, r := range w.Replace {
		if r.Old.Path == engineModule {
			if err = w.DropReplace(engineModule, r.Old.Version); err != nil {
				return err
			}
		}
	}
	if checkout != "" {
		dir, err := filepath.Abs(checkout)
		if err != nil {
			return err
		}
		if !isEngine(dir) || dir == root {
			return errors.New("select a Trogon checkout with go.mod")
		}
		if embed {
			if err = embedSDK(root, dir); err != nil {
				return err
			}
			dir = "./engine-sdk"
		}
		dir = filepath.ToSlash(dir)
		if err = w.AddUse(dir, ""); err != nil {
			return err
		}
		if version != "" {
			if err = w.AddReplace(engineModule, version, dir, ""); err != nil {
				return err
			}
		}
	}
	w.Cleanup()
	w.SortBlocks()
	return core.WriteFileAtomic(path, modfile.Format(w.Syntax))
}

func embedSDK(root, dir string) error {
	if inside(dir, root) || inside(root, dir) {
		return errors.New("choose a checkout outside the project")
	}
	dst := filepath.Join(root, "engine-sdk")
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		return errors.New("engine-sdk already exists or cannot be inspected")
	}
	staging, err := os.MkdirTemp(root, ".sdk-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	from, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenRoot(staging)
	if err != nil {
		return err
	}
	err = fs.WalkDir(from.FS(), ".", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || p == "go.work" || p == "go.work.sum" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("linked SDK file %s", p)
		}
		return copyInto(to, from, p)
	})
	if err = errors.Join(err, to.Close()); err != nil {
		return err
	}
	return os.Rename(staging, dst)
}

package gamepreview

import (
	"context"
	"go/build"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

// One immutable plan per build. Outside the main tree subscribe only to the
// directories containing actual local inputs, never a recursive module watch.
type dependencies struct {
	dirs, packages, files map[string]bool
	embeds, rootEmbeds    gotool.EmbedIndex
}

func newDependencies(root, main string) *dependencies {
	d := &dependencies{dirs: map[string]bool{}, packages: map[string]bool{}, files: map[string]bool{}, embeds: gotool.EmbedIndex{}}
	work := gotool.WorkFile(main)
	if filepath.IsAbs(work) {
		d.metadata(root, work, work+".sum")
	}
	return d
}

func within(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}

func (d *dependencies) metadata(root string, names ...string) {
	for _, file := range names {
		if filepath.IsAbs(file) && !within(root, file) {
			d.files[file] = true
			d.dirs[filepath.Dir(file)] = true
		}
	}
}

func (d *dependencies) add(ctx context.Context, root string, pkg *gotool.Package) {
	if mod := pkg.Module.GoMod; filepath.IsAbs(mod) {
		d.metadata(root, mod, filepath.Join(filepath.Dir(mod), "go.sum"))
	}
	if within(root, pkg.Dir) {
		return
	}
	d.packages[pkg.Dir] = true
	d.dirs[pkg.Dir] = true
	for _, names := range [][]string{pkg.GoFiles, pkg.InvalidGoFiles, pkg.CgoFiles, pkg.SFiles} {
		for _, file := range names {
			d.files[filepath.Join(pkg.Dir, file)] = true
		}
	}
	if len(pkg.EmbedPatterns) == 0 {
		return
	}
	files := pkg.Embeds()
	d.embeds[pkg.Dir] = files
	// Existing directories that match only a prefix of a glob also matter:
	// a newly created file may be the first match in that directory.
	filepath.WalkDir(pkg.Dir, func(name string, entry os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil || !entry.IsDir() || name == pkg.Dir {
			return nil
		}
		rel, err := filepath.Rel(pkg.Dir, name)
		if err != nil || within(root, name) || !files.MightContain(filepath.ToSlash(rel)) {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(name, "go.mod")); err == nil {
			return filepath.SkipDir
		}
		d.dirs[name] = true
		return nil
	})
}

func (d *dependencies) matches(name string) bool {
	if d == nil {
		return false
	}
	if d.dirs[name] || d.files[name] || d.embeds.Matches(name) {
		return true
	}
	dir, base := filepath.Split(name)
	dir = filepath.Clean(dir)
	if d.packages[dir] && !strings.HasSuffix(base, "_test.go") {
		switch filepath.Ext(base) {
		case ".go", ".s", ".c", ".cpp", ".h", ".syso":
			// Previously selected files are checked above, even when a
			// deletion or a new build constraint makes them ineligible.
			if ok, err := build.Default.MatchFile(dir, base); ok || err != nil && !os.IsNotExist(err) {
				return true
			}
		}
	}
	if d.embeds.MightContain(name) {
		info, err := os.Lstat(name)
		return err == nil && info.IsDir()
	}
	return false
}

// sameWatches includes hidden embed filters in the main source tree as
// well as the external package, module and asset watches.
func (d *dependencies) sameWatches(next *dependencies) bool {
	return d != nil && next != nil && maps.Equal(d.dirs, next.dirs) &&
		maps.Equal(d.packages, next.packages) && maps.Equal(d.files, next.files) &&
		d.embeds.Equal(next.embeds) && d.rootEmbeds.Equal(next.rootEmbeds)
}

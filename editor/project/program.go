package project

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const placementDir = "tools/placements"

// maxPrograms bounds how many folders Programs looks at.
const maxPrograms = 5000

// validProgram checks the name of a Go main package: a folder of the project,
// with "." for the project itself.
func validProgram(dir string) error {
	if dir == placementDir || strings.HasPrefix(dir, placementDir+"/") {
		return errors.New("placement tools cannot be game programs")
	}
	if !fs.ValidPath(dir) || !filepath.IsLocal(filepath.FromSlash(dir)) || strings.ContainsAny(dir, `\:,`) || strings.ContainsFunc(dir, unicode.IsControl) {
		return fmt.Errorf("the game program must be a folder of the project, got %q", dir)
	}
	return nil
}

// checkProgram also looks at the disk. Root refuses links that lead out of
// the project.
func checkProgram(root *os.Root, dir string) error {
	if err := validProgram(dir); err != nil {
		return err
	}
	info, err := root.Stat(filepath.FromSlash(dir))
	if err != nil {
		return fmt.Errorf("game program: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the game program %q is not a folder", dir)
	}
	return nil
}

// ProgramDir returns the folder of the Go main package dir of the project in
// root. It refuses one outside the project, also through a link. It neither
// builds nor runs anything.
func ProgramDir(root, dir string) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer r.Close()
	if err := checkProgram(r, dir); err != nil {
		return "", err
	}
	if !isProgram(r.FS(), dir) {
		return "", fmt.Errorf("there is no Go main package in %s", programName(dir))
	}
	return filepath.Join(root, filepath.FromSlash(dir)), nil
}

func programName(dir string) string {
	if dir == "." {
		return "the project folder"
	}
	return dir
}

// isProgram reports whether a file in dir says package main. Only the first
// lines of the files are read; the Go tool is not asked, since it can run
// what a project tells it to.
func isProgram(files fs.FS, dir string) bool {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return false
	}
	for _, f := range entries {
		name := f.Name()
		if !f.Type().IsRegular() || path.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		data, err := fs.ReadFile(files, path.Join(dir, name))
		if err != nil {
			continue
		}
		src, err := parser.ParseFile(token.NewFileSet(), name, data, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil || src.Name.Name != "main" || ignored(string(data)) {
			continue
		}
		return true
	}
	return false
}

// ignored finds the build line that keeps a helper script out of a package.
func ignored(src string) bool {
	head, _, _ := strings.Cut(src, "\npackage ")
	return strings.Contains("\n"+head, "\n//go:build ignore")
}

// Programs lists the folders of the project that hold a Go main package, the
// project's own folder first.
func Programs(root string) ([]string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	files, seen := r.FS(), 0
	var found []string
	err = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			if name == "." {
				return err
			}
			return fs.SkipDir // a folder that cannot be read has no program for us
		case !d.IsDir():
			return nil
		case name == placementDir:
			return fs.SkipDir
		case name != "." && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") || slices.Contains([]string{"testdata", "node_modules", "vendor"}, d.Name())):
			return fs.SkipDir
		}
		if seen++; seen > maxPrograms {
			return fs.SkipAll
		}
		if validProgram(name) == nil && isProgram(files, name) {
			found = append(found, name)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return found, err
}

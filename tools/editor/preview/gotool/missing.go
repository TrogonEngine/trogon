package gotool

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

// WorkFile returns the workspace file selected for a build directory.
func WorkFile(main string) string {
	work := os.Getenv("GOWORK")
	if work == "" || work == "auto" {
		for dir := main; ; dir = filepath.Dir(dir) {
			name := filepath.Join(dir, "go.work")
			if _, err := os.Stat(name); err == nil {
				work = name
				break
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	if filepath.IsAbs(work) {
		return work
	}
	return ""
}

// LocalInputs contains candidate package directories and module files.
// All paths are absolute and refer to explicitly configured local modules.
type LocalInputs struct {
	Packages, Files map[string]bool
}

// ResolveMissing maps unresolved imports to possible local inputs.
// An unresolved entry in go list -e has an import path but no directory.
// Consult only explicit local module roots while a graph is incomplete.
// Go itself remains responsible for choosing and validating packages.
func ResolveMissing(ctx context.Context, main string, imports []string) (inputs LocalInputs) {
	inputs = LocalInputs{Packages: map[string]bool{}, Files: map[string]bool{}}
	workFile := WorkFile(main)
	if workFile != "" {
		inputs.Files[workFile] = true
	}
	roots := map[string]string{}
	resolve := func(dir, name string) string {
		if filepath.IsAbs(name) {
			return filepath.Clean(name)
		}
		return filepath.Join(dir, name)
	}
	replacements := func(dir string, entries []*modfile.Replace) {
		for _, entry := range entries {
			if entry.New.Version == "" {
				roots[entry.Old.Path] = resolve(dir, entry.New.Path)
			}
		}
	}
	readModule := func(dir string) {
		path := filepath.Join(dir, "go.mod")
		inputs.Files[path] = true
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		if name := modfile.ModulePath(data); name != "" {
			roots[name] = dir
		}
		if mod, err := modfile.Parse(path, data, nil); err == nil {
			replacements(dir, mod.Replace)
		}
	}
	if workFile != "" {
		data, err := os.ReadFile(workFile)
		if err != nil {
			return
		}
		work, err := modfile.ParseWork(workFile, data, nil)
		if err != nil {
			return
		}
		dir := filepath.Dir(workFile)
		for _, use := range work.Use {
			if ctx.Err() != nil {
				return
			}
			readModule(resolve(dir, use.Path))
		}
		replacements(dir, work.Replace)
	} else {
		for dir := main; ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				readModule(dir)
				break
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	for _, path := range imports {
		if ctx.Err() != nil {
			return
		}
		if module.CheckImportPath(path) != nil {
			continue
		}
		var prefix string
		for name := range roots {
			if len(name) > len(prefix) && (path == name || strings.HasPrefix(path, name+"/")) {
				prefix = name
			}
		}
		if prefix == "" {
			continue
		}
		dir := roots[prefix]
		inputs.Files[filepath.Join(dir, "go.mod")] = true
		inputs.Files[filepath.Join(dir, "go.sum")] = true
		if path != prefix {
			suffix, err := filepath.Localize(path[len(prefix)+1:])
			if err != nil {
				continue
			}
			dir = filepath.Join(dir, suffix)
		}
		inputs.Packages[dir] = true
	}
	return inputs
}

// Unresolved reports incomplete local package discovery and the exact
// inputs that can make a future attempt succeed.
type Unresolved struct {
	Err    error
	Inputs LocalInputs
}

func (e *Unresolved) Error() string { return e.Err.Error() }
func (e *Unresolved) Unwrap() error { return e.Err }

package gotool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// Package describes the files selected by Go for the current target.
type Package struct {
	Dir, ImportPath, Name                              string
	Imports, GoFiles, InvalidGoFiles, CgoFiles, SFiles []string
	EmbedFiles, EmbedPatterns                          []string

	Module *struct {
		Path, Dir, GoMod string
		Main             bool
		Replace          *struct{ Version string }
	}
}

// Local excludes the standard library and downloaded module cache.
func (p *Package) Local() bool {
	return p.Dir != "" && p.Module != nil && (p.Module.Main || p.Module.Replace != nil && p.Module.Replace.Version == "")
}

type Packages map[string]*Package

// List resolves the import graph only when building. Keep partial metadata
// on broken saves so a corrected helper can still trigger the next build.
func List(ctx context.Context, dir string, roots ...string) (Packages, error) {
	packages := Packages{}
	if len(roots) == 0 {
		return packages, nil
	}
	args := []string{"list", "-deps", "-e", "-mod=readonly", "-buildvcs=false", "-json=Dir,ImportPath,Name,Imports,GoFiles,InvalidGoFiles,CgoFiles,SFiles,EmbedFiles,EmbedPatterns,Module", "--"}
	cmd := exec.CommandContext(ctx, Path(), append(args, roots...)...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	data, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("Go imports: %w: %.512s", err, exit.Stderr)
		}
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var p Package
		err := dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			return packages, nil
		}
		if err != nil {
			return nil, err
		}
		packages[p.ImportPath] = &p
	}
}

// Walk visits a package once. Returning false stops descent through that edge.
func (g Packages) Walk(roots []string, visit func(*Package) bool) {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(path string) {
		p := g[path]
		if p == nil || seen[path] {
			return
		}
		seen[path] = true
		if visit(p) {
			for _, dep := range p.Imports {
				walk(dep)
			}
		}
	}
	for _, path := range roots {
		walk(path)
	}
}

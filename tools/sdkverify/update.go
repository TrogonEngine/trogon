package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// version is a module path and version, as in a require line or either
// side of a replace line. A local directory on the right of a replace has
// no version.
type version struct {
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
}

func (v version) String() string {
	if v.Version == "" {
		return v.Path
	}
	return v.Path + " " + v.Version
}

// flag returns the form go mod edit accepts: path@version, or the path.
func (v version) flag() string {
	if v.Version == "" {
		return v.Path
	}
	return v.Path + "@" + v.Version
}

// fork is one replace line: the module Old is built from New.
type fork struct {
	Old version `json:"old"`
	New version `json:"new"`
}

func (f fork) String() string { return f.Old.String() + " => " + f.New.String() }

// modFile holds the parts of `go mod edit -json` the tool reads.
type modFile struct {
	Module  struct{ Path string }
	Require []struct {
		Path, Version string
		Indirect      bool
	}
	Replace []fork
}

// readModFile parses a go.mod file with the go command. The command runs in
// the file's own directory, so it names the file by its base name: a
// relative path such as next/go.mod would otherwise be looked up a second
// time under that directory.
func readModFile(ctx context.Context, r *runner, file string) (*modFile, error) {
	out, err := r.output(ctx, filepath.Dir(file), "go", "mod", "edit", "-json", filepath.Base(file))
	if err != nil {
		return nil, err
	}
	var m modFile
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		return nil, fmt.Errorf("%s: %v", file, err)
	}
	if m.Module.Path == "" {
		return nil, fmt.Errorf("%s: no module line", file)
	}
	return &m, nil
}

// loadModFile reads a go.mod named by src: a file, or else a Git object
// such as v0.1.0-alpha.12:go.mod in the repository at top.
func loadModFile(ctx context.Context, r *runner, top, src, tmp string) (*modFile, error) {
	file := src
	if _, err := os.Stat(src); err != nil {
		if top == "" {
			return nil, fmt.Errorf("%s: no such file, and no Git repository to read it from", src)
		}
		data, err := r.output(ctx, top, "git", "show", src)
		if err != nil {
			return nil, err
		}
		dir, err := os.MkdirTemp(tmp, "gomod-")
		if err != nil {
			return nil, err
		}
		file = filepath.Join(dir, "go.mod")
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			return nil, err
		}
	}
	return readModFile(ctx, r, file)
}

// update is a candidate SDK update: the pins and fork replacements it
// applies to a consumer, and the complete set the candidate SDK tests,
// which every consumer is checked against.
type update struct {
	From string `json:"from,omitempty"` // where the previous SDK go.mod came from
	To   string `json:"to"`             // where the candidate SDK go.mod came from

	Pins  []version `json:"pins"`           // requirements to set
	Forks []fork    `json:"forks"`          // replacements to set
	Drop  []version `json:"drop,omitempty"` // replacements the candidate removes

	IntendedPins  []version `json:"-"`
	IntendedForks []fork    `json:"-"`
}

// newUpdate returns the update from the SDK go.mod from (nil for none) to
// the candidate to. With from, only the pins and forks that differ are
// applied; without it, all of them. A non-empty sdkVersion also pins the
// SDK module itself.
func newUpdate(from, to *modFile, sdkVersion string) *update {
	u := &update{Pins: []version{}, Forks: []fork{}}
	for _, r := range to.Require {
		u.IntendedPins = append(u.IntendedPins, version{r.Path, r.Version})
	}
	if sdkVersion != "" {
		u.IntendedPins = append(u.IntendedPins, version{to.Module.Path, sdkVersion})
	}
	u.IntendedForks = slices.Clone(to.Replace)

	old := map[string]string{}
	oldForks := map[string]fork{}
	if from != nil {
		for _, r := range from.Require {
			old[r.Path] = r.Version
		}
		for _, f := range from.Replace {
			oldForks[f.Old.Path] = f
		}
	}
	for _, p := range u.IntendedPins {
		if v, ok := old[p.Path]; from == nil || !ok || v != p.Version {
			u.Pins = append(u.Pins, p)
		}
	}
	newForks := map[string]bool{}
	for _, f := range u.IntendedForks {
		newForks[f.Old.Path] = true
		if o, ok := oldForks[f.Old.Path]; from == nil || !ok || o != f {
			u.Forks = append(u.Forks, f)
		}
	}
	for path, f := range oldForks {
		if !newForks[path] {
			u.Drop = append(u.Drop, f.Old)
		}
	}
	sortVersions(u.Pins)
	sortVersions(u.Drop)
	sortVersions(u.IntendedPins)
	sortForks(u.Forks)
	sortForks(u.IntendedForks)
	return u
}

func sortVersions(vs []version) {
	slices.SortFunc(vs, func(a, b version) int { return strings.Compare(a.String(), b.String()) })
}

func sortForks(fs []fork) {
	slices.SortFunc(fs, func(a, b fork) int { return strings.Compare(a.String(), b.String()) })
}

// editArgs returns the go mod edit flags that apply u to a consumer whose
// go.mod is m and whose module graph is graph, by path, and the lines it
// changes for the report. Pins and forks of modules outside the graph, and
// those the graph already has, are left out.
func (u *update) editArgs(m *modFile, graph map[string]module) (args, applied []string) {
	for _, p := range u.Pins {
		g, ok := graph[p.Path]
		if !ok || g.Main || g.Version == p.Version {
			continue
		}
		args = append(args, "-require="+p.flag())
		applied = append(applied, "require "+p.String())
	}
	for _, f := range u.Forks {
		g, ok := graph[f.Old.Path]
		if !ok || g.Replace != nil && *g.Replace == f.New && slices.Contains(m.Replace, f) {
			continue
		}
		for _, r := range m.Replace {
			if r.Old.Path == f.Old.Path {
				args = append(args, "-dropreplace="+r.Old.flag())
			}
		}
		args = append(args, "-replace="+f.Old.flag()+"="+f.New.flag())
		applied = append(applied, "replace "+f.String())
	}
	for _, d := range u.Drop {
		for _, r := range m.Replace {
			if r.Old.Path == d.Path {
				args = append(args, "-dropreplace="+r.Old.flag())
				applied = append(applied, "drop replace "+r.String())
			}
		}
	}
	return args, applied
}

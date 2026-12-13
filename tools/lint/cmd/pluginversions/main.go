// Command pluginversions prints the SDK release matrix. It can propose compatible
// plugin updates and guard the resulting go.mod after go mod tidy.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const org = "github.com/trogonengine/"

var plugins = []string{org + "diagnostics", org + "effects", org + "mixer", org + "text"}

// The SDK's other modules follow the same update policy once go.mod names a
// release. A direct pseudo-version or an indirect requirement stays as it is.
var modules = []string{
	org + "agents", org + "animation", org + "assets", org + "core", org + "editor",
	org + "navigation", org + "physics", org + "playtest", org + "render",
}

var tracked = slices.Concat(plugins, modules)

func follows(r *modfile.Require) bool {
	return slices.Contains(plugins, r.Mod.Path) ||
		slices.Contains(modules, r.Mod.Path) && !r.Indirect && release(r.Mod.Version)
}

type pin struct {
	Path     string `json:"path"`
	Version  string `json:"version"`
	Indirect bool   `json:"indirect"`
}

type replacement struct {
	Path        string `json:"path"`
	Version     string `json:"version"`
	Fork        string `json:"fork"`
	ForkVersion string `json:"forkVersion"`
}

type matrix struct {
	SDK          string        `json:"sdk"`
	Go           string        `json:"go"`
	Toolchain    string        `json:"toolchain"`
	Modules      []pin         `json:"modules"`
	Replacements []replacement `json:"replacements"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, listVersions); err != nil {
		fmt.Fprintln(os.Stderr, "pluginversions:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer, discover func(string) ([]string, error)) error {
	fs := flag.NewFlagSet("pluginversions", flag.ContinueOnError)
	root := fs.String("root", "../..", "SDK directory containing VERSION and go.mod")
	base := fs.String("check-base", "", "allow only compatible plugin pin changes from this go.mod")
	update := fs.Bool("update", false, "write compatible plugin upgrades to go.mod")
	printJSON := fs.Bool("json", true, "print the SDK release matrix")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	data, err := os.ReadFile(filepath.Join(*root, "VERSION"))
	if err != nil {
		return err
	}
	sdk := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if !release(sdk) {
		return fmt.Errorf("VERSION must contain a canonical release or prerelease, got %q", sdk)
	}
	name := filepath.Join(*root, "go.mod")
	f, err := readModule(name)
	if err != nil {
		return err
	}
	if *base != "" {
		if err := checkBase(*base, f); err != nil {
			return err
		}
	}
	if *update {
		if err := upgrade(name, *base, f, discover); err != nil {
			return err
		}
	}
	if *printJSON {
		m := matrix{SDK: sdk, Go: f.Go.Version, Toolchain: f.Toolchain.Name, Replacements: []replacement{}}
		for _, r := range f.Require {
			if strings.HasPrefix(r.Mod.Path, org) {
				m.Modules = append(m.Modules, pin{r.Mod.Path, r.Mod.Version, r.Indirect})
			}
		}
		for _, r := range f.Replace {
			m.Replacements = append(m.Replacements, replacement{r.Old.Path, r.Old.Version, r.New.Path, r.New.Version})
		}
		slices.SortFunc(m.Modules, func(a, b pin) int { return cmp.Compare(a.Path, b.Path) })
		slices.SortFunc(m.Replacements, func(a, b replacement) int {
			return cmp.Or(cmp.Compare(a.Path, b.Path), semver.Compare(a.Version, b.Version))
		})
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(m)
	}
	return nil
}

func readModule(name string) (*modfile.File, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	// Parse normally expands abbreviated versions and drops build metadata.
	// Reject those before normalization can hide the declared pin.
	f, err := modfile.Parse(name, data, func(path, v string) (string, error) {
		if v == "" || module.CanonicalVersion(v) != v {
			return "", fmt.Errorf("%s: noncanonical version %q", path, v)
		}
		return v, nil
	})
	if err != nil {
		return nil, err
	}
	if f.Module == nil || f.Module.Mod.Path != org+"trogon" || f.Go == nil || f.Toolchain == nil {
		return nil, fmt.Errorf("%s: expected SDK module, go and toolchain directives", name)
	}
	require := make(map[string]*modfile.Require)
	for _, r := range f.Require {
		if require[r.Mod.Path] != nil {
			return nil, fmt.Errorf("%s: duplicate requirement %s", name, r.Mod.Path)
		}
		require[r.Mod.Path] = r
	}
	for _, path := range plugins {
		r := require[path]
		if r == nil || r.Indirect || !release(r.Mod.Version) || excluded(f, r.Mod) {
			return nil, fmt.Errorf("%s: %s requires a direct, canonical, non-excluded release pin", name, path)
		}
	}
	for _, r := range f.Replace {
		if r.Old.Version == "" || r.New.Version == "" || slices.Contains(tracked, r.Old.Path) || slices.Contains(tracked, r.New.Path) {
			return nil, fmt.Errorf("%s: only version-specific replacements outside the Trogon modules are allowed: %s => %s", name, r.Old, r.New)
		}
	}
	return f, nil
}

func excluded(f *modfile.File, m module.Version) bool {
	return slices.ContainsFunc(f.Exclude, func(e *modfile.Exclude) bool { return e.Mod == m })
}

func release(v string) bool {
	return v != "" && semver.Canonical(v) == v && !module.IsPseudoVersion(v)
}

// A prerelease can only advance on its own channel and target, or graduate
// to that target's stable version. Stable v0 pins stay on their minor line.
func compatible(from, to string) bool {
	if !release(to) || semver.Compare(to, from) <= 0 || semver.Major(to) != semver.Major(from) {
		return false
	}
	a, b := semver.Prerelease(from), semver.Prerelease(to)
	if a != "" {
		fromChannel, _, _ := strings.Cut(a, ".")
		toChannel, _, _ := strings.Cut(b, ".")
		return strings.TrimSuffix(from, a) == strings.TrimSuffix(to, b) && (b == "" || fromChannel == toChannel)
	}
	return b == "" && (semver.Major(from) != "v0" || semver.MajorMinor(from) == semver.MajorMinor(to))
}

func checkBase(name string, current *modfile.File) error {
	base, err := readModule(name)
	if err != nil {
		return err
	}
	// Replay only permitted edits. Comparing the complete result also covers
	// indirect dependencies, tools, exclusions and replacement directives.
	for _, old := range base.Require {
		if !follows(old) {
			continue
		}
		for _, r := range current.Require {
			if old.Mod.Path != r.Mod.Path || old.Mod.Version == r.Mod.Version {
				continue
			}
			if !compatible(old.Mod.Version, r.Mod.Version) {
				return fmt.Errorf("incompatible change %s => %s", old.Mod, r.Mod.Version)
			}
			if err := base.AddRequire(r.Mod.Path, r.Mod.Version); err != nil {
				return err
			}
		}
	}
	if !bytes.Equal(modfile.Format(base.Syntax), modfile.Format(current.Syntax)) {
		return fmt.Errorf("go.mod changed outside the allowed plugin pins")
	}
	return nil
}

func listVersions(path string) ([]string, error) {
	cmd := exec.Command("go", "list", "-m", "-versions", "-json", path+"@latest")
	cmd.Env = append(os.Environ(), "GOWORK=off")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var info struct {
		Path     string
		Versions []string
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	if info.Path != path || len(info.Versions) == 0 {
		return nil, fmt.Errorf("missing version list for %s", path)
	}
	return info.Versions, nil
}

func upgrade(name, base string, f *modfile.File, discover func(string) ([]string, error)) error {
	original := modfile.Format(f.Syntax)
	changed := false
	for _, r := range f.Require {
		path, from := r.Mod.Path, r.Mod.Version
		if !follows(r) {
			continue
		}
		versions, err := discover(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		best := from
		for _, v := range versions {
			if compatible(from, v) && semver.Compare(v, best) > 0 && !excluded(f, module.Version{Path: path, Version: v}) {
				best = v
			}
		}
		if best != from {
			if err := f.AddRequire(path, best); err != nil {
				return err
			}
			changed = true
		}
	}
	if !changed {
		return nil
	}
	// Recheck the proposed pins against the original release channel. A
	// prerelease that just graduated must not take a second jump to a patch.
	if base != "" {
		if err := checkBase(base, f); err != nil {
			return err
		}
	}
	current, err := readModule(name)
	if err != nil {
		return err
	}
	if !bytes.Equal(original, modfile.Format(current.Syntax)) {
		return fmt.Errorf("%s changed during discovery", name)
	}
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	// Never expose a partially updated go.mod if discovery or writing fails.
	tmp, err := os.CreateTemp(filepath.Dir(name), ".pluginversions-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(modfile.Format(f.Syntax)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}

// Command depcheck fails when a change upgrades more than one dependency
// (docs/blueprint/01-vision-scope-constraints.md, "Dependency Policy",
// item 2: upgrade one dependency per PR).
//
// It compares the require lines, the go line and the toolchain line of
// go.mod at a base revision with the same file at the head revision:
//
//   - at most one direct requirement (or the go or toolchain line) may
//     change: be added, removed or move to another version;
//   - changes to indirect requirements that come with it are allowed, as
//     go get moves them along; with no direct change, at most one indirect
//     requirement may change.
//
// Usage, anywhere in the repository:
//
//	go run ./cmd/depcheck -base main                 # in tools/lint
//	depcheck -base origin/main -head HEAD -modfile go.mod
//
// -head "" reads the working tree. Exit status: 0 when the change is
// within the rule, 1 when it is not, 2 on an error.
package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("depcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "main", "base revision")
	head := fs.String("head", "HEAD", `head revision; "" reads the working tree`)
	name := fs.String("modfile", "go.mod", "go.mod path from the repository root")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(stderr, "depcheck:", err)
		return 2
	}
	top = strings.TrimSpace(top)
	baseData, err := git("show", *base+":"+filepath.ToSlash(*name))
	if err != nil {
		fmt.Fprintln(stderr, "depcheck:", err)
		return 2
	}
	var headData string
	if *head == "" {
		b, err := os.ReadFile(filepath.Join(top, *name))
		if err != nil {
			fmt.Fprintln(stderr, "depcheck:", err)
			return 2
		}
		headData = string(b)
	} else if headData, err = git("show", *head+":"+filepath.ToSlash(*name)); err != nil {
		fmt.Fprintln(stderr, "depcheck:", err)
		return 2
	}

	changes, err := compare(*name, []byte(baseData), []byte(headData))
	if err != nil {
		fmt.Fprintln(stderr, "depcheck:", err)
		return 2
	}
	for _, c := range changes {
		fmt.Fprintln(stdout, c)
	}
	if msg := verdict(changes); msg != "" {
		fmt.Fprintln(stdout, "FAIL:", msg)
		return 1
	}
	fmt.Fprintf(stdout, "ok: %d dependency change(s) in %s\n", len(changes), *name)
	return 0
}

// A change is one requirement, or the go or toolchain line, that differs.
type change struct {
	Path     string // module path, or "go" or "toolchain"
	Old, New string // "" when absent
	Indirect bool   // marked // indirect at head (or at base, if removed)
}

func (c change) String() string {
	kind := "direct"
	if c.Indirect {
		kind = "indirect"
	}
	return fmt.Sprintf("%-8s %s %s -> %s", kind, c.Path, orNone(c.Old), orNone(c.New))
}

func orNone(v string) string {
	if v == "" {
		return "(none)"
	}
	return v
}

// compare parses both files and returns their differences, sorted by path.
func compare(name string, base, head []byte) ([]change, error) {
	b, err := modfile.Parse(name+"@base", base, nil)
	if err != nil {
		return nil, err
	}
	h, err := modfile.Parse(name+"@head", head, nil)
	if err != nil {
		return nil, err
	}
	type req struct {
		version  string
		indirect bool
	}
	reqs := func(f *modfile.File) map[string]req {
		m := map[string]req{}
		for _, r := range f.Require {
			m[r.Mod.Path] = req{r.Mod.Version, r.Indirect}
		}
		return m
	}
	br, hr := reqs(b), reqs(h)
	var out []change
	for p, o := range br {
		n, ok := hr[p]
		switch {
		case !ok:
			out = append(out, change{Path: p, Old: o.version, Indirect: o.indirect})
		case n.version != o.version:
			out = append(out, change{Path: p, Old: o.version, New: n.version, Indirect: n.indirect})
		}
	}
	for p, n := range hr {
		if _, ok := br[p]; !ok {
			out = append(out, change{Path: p, New: n.version, Indirect: n.indirect})
		}
	}
	// "1.27.0" is the first release of "1.27". A dependency that says so makes
	// the go command say it here as well.
	if o, n := goVersion(b), goVersion(h); o != n && !(strings.Count(o, ".") == 1 && o+".0" == n) {
		out = append(out, change{Path: "go", Old: o, New: n})
	}
	if o, n := toolchain(b), toolchain(h); o != n {
		out = append(out, change{Path: "toolchain", Old: o, New: n})
	}
	slices.SortFunc(out, func(x, y change) int { return cmp.Compare(x.Path, y.Path) })
	return out, nil
}

func goVersion(f *modfile.File) string {
	if f.Go == nil {
		return ""
	}
	return f.Go.Version
}

func toolchain(f *modfile.File) string {
	if f.Toolchain == nil {
		return ""
	}
	return f.Toolchain.Name
}

const (
	sdkPath    = "github.com/trogonengine/trogon"
	renderPath = "github.com/trogonengine/trogon/render"
	uiPath     = "github.com/trogonengine/ui"
)

// A UI consumer and the renderer must agree on the GPU event interface.
// Count a UI upgrade with the SDK only when the upgraded SDK pins both
// new versions exactly. An independent fork update still needs its own PR.
func matchesSDK(changes []change, load func(string) []byte) bool {
	var sdk, render, ui string
	for _, c := range changes {
		if c.Indirect || c.Old == "" || semver.Compare(c.New, c.Old) <= 0 {
			continue
		}
		switch c.Path {
		case sdkPath:
			sdk = c.New
		case renderPath:
			render = c.New
		case uiPath:
			ui = c.New
		}
	}
	if sdk == "" || render == "" || ui == "" {
		return false
	}
	m, err := modfile.Parse("go.mod", load(sdk), nil)
	if err != nil || m.Module == nil || m.Module.Mod.Path != sdkPath || len(m.Replace) != 0 {
		return false
	}
	pinned := func(path, version string) bool {
		return slices.ContainsFunc(m.Require, func(r *modfile.Require) bool {
			return r.Mod.Path == path && r.Mod.Version == version
		})
	}
	return pinned(renderPath, render) && pinned(uiPath, ui)
}

// Check only the module already downloaded for the build. A cache miss
// retains the ordinary rule that each fork counts separately.
func cachedSDK(version string) []byte {
	cmd := exec.Command("go", "list", "-mod=readonly", "-m", "-f", "{{.GoMod}}", sdkPath+"@"+version)
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GONOPROXY=none")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(strings.TrimSpace(string(out)))
	if err != nil {
		return nil
	}
	return data
}

// verdict returns why changes break the one-upgrade rule, or "".
func verdict(changes []change) string {
	var direct, indirect []string
	// A checkout upgrading the Trogon SDK also pins its matching components.
	// Count this set as one direct SDK change. Forks and third-party modules
	// still count separately, even when hosted by the same organization.
	sdk := false
	uiPinned := matchesSDK(changes, cachedSDK)
	for _, c := range changes {
		if uiPinned && c.Path == uiPath {
			continue
		}
		if !c.Indirect {
			switch c.Path {
			case sdkPath, "github.com/trogonengine/trogon/core", "github.com/trogonengine/trogon/physics", "github.com/trogonengine/trogon/navigation", "github.com/trogonengine/trogon/animation", "github.com/trogonengine/trogon/assets", renderPath, "github.com/trogonengine/trogon/playtest", "github.com/trogonengine/trogon/editor", "github.com/trogonengine/trogon/agents",
				"github.com/trogonengine/trogon/mixer", "github.com/trogonengine/trogon/diagnostics", "github.com/trogonengine/trogon/effects", "github.com/trogonengine/trogon/text",
				"github.com/trogonengine/trogon/procedural", "github.com/trogonengine/trogon/worlds", "github.com/trogonengine/trogon/characters", "github.com/trogonengine/trogon/mods":
				if sdk {
					continue
				}
				sdk = true
			}
		}
		if c.Indirect {
			indirect = append(indirect, c.Path)
		} else {
			direct = append(direct, c.Path)
		}
	}
	switch {
	case len(direct) > 1:
		return fmt.Sprintf("%d direct dependencies changed (%s); upgrade one per PR", len(direct), strings.Join(direct, ", "))
	case len(direct) == 0 && len(indirect) > 1:
		return fmt.Sprintf("%d indirect dependencies changed (%s) with no direct change; upgrade one per PR", len(indirect), strings.Join(indirect, ", "))
	}
	return ""
}

func git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

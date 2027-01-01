// Command sdkmatrix prints the versions an SDK checkout is built from: its
// VERSION, the Go toolchain and the Trogon forks that go.mod requires. The
// tool bundle carries it and cmd/toolcheck compares every tool against it.
package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"go/version"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const org = "github.com/trogonengine/"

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
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sdkmatrix:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sdkmatrix", flag.ContinueOnError)
	root := fs.String("root", "../..", "SDK directory containing VERSION, TROGON_GO_VERSION and go.mod")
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
	if sdk == "" || semver.Canonical(sdk) != sdk || module.IsPseudoVersion(sdk) {
		return fmt.Errorf("VERSION must contain a canonical release or prerelease, got %q", sdk)
	}
	f, err := readModule(filepath.Join(*root, "go.mod"))
	if err != nil {
		return err
	}
	// The go.mod toolchain is the bootstrap. Provenance must identify the
	// exact compiler that produced the native binaries.
	data, err = os.ReadFile(filepath.Join(*root, "TROGON_GO_VERSION"))
	if err != nil {
		return err
	}
	compiler := strings.TrimSpace(string(data))
	base, fork, ok := strings.Cut(compiler, "-trogon")
	if !ok || fork == "" || strings.Trim(fork, "0123456789") != "" || !version.IsValid(base) || version.Compare(base, f.Toolchain.Name) < 0 {
		return fmt.Errorf("invalid Trogon Go compiler %q for bootstrap %s", compiler, f.Toolchain.Name)
	}
	m := matrix{SDK: sdk, Go: f.Go.Version, Toolchain: compiler, Modules: []pin{}, Replacements: []replacement{}}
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
	for _, r := range f.Replace {
		if r.Old.Version == "" || r.New.Version == "" {
			return nil, fmt.Errorf("%s: only version-specific replacements are allowed: %s => %s", name, r.Old, r.New)
		}
	}
	return f, nil
}

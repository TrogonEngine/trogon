package trogon_test

// Dependency governance over the build graph of every cmd/ binary
// (docs/blueprint/02-dependency-dag-plugins.md, "Automated governance", and
// 01-vision-scope-constraints.md, "Banned build modes"):
//
//   - no package in the graph, third-party ones included, imports "C"
//     with the dynamic loader used in the seven cross-build targets;
//   - no package in the graph comes from a module on moduleDenylist;
//   - no build script or go:generate line uses -tags rust.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// crossTargets are the GOOS/GOARCH pairs the engine builds for with
// CGO_ENABLED=0: the matrix of the removed ci.yml cross-build job and of
// spikes/dep-audit-gogpu/crossbuild.sh.
var crossTargets = []string{
	"linux/amd64", "linux/arm64",
	"windows/amd64", "windows/arm64",
	"darwin/amd64", "darwin/arm64",
	"js/wasm",
}

// moduleDenylist names modules no cmd/ binary may depend on, with the
// reason. The blueprint bans gogpu's -tags rust backend (wgpu-native) and
// any module that imports "C" (01-vision-scope-constraints.md, "Banned
// build modes"); the entries are the wgpu-native bindings and the common
// cgo bindings an agent might reach for. A module is matched with its
// subpaths, so github.com/go-gl/glfw covers github.com/go-gl/glfw/v3.3.
var moduleDenylist = map[string]string{
	"github.com/go-webgpu/webgpu":         "wgpu-native bindings, the backend of gogpu's banned -tags rust build",
	"github.com/cogentcore/webgpu":        "wgpu-native bindings: a bundled native library",
	"github.com/rajveermalviya/go-webgpu": "wgpu-native bindings through cgo",
	"github.com/go-gl/glfw":               "cgo window library",
	"github.com/go-gl/gl":                 "cgo OpenGL bindings",
	"github.com/veandco/go-sdl2":          "cgo SDL bindings",
	"github.com/gen2brain/raylib-go":      "cgo raylib bindings",
	"github.com/mattn/go-sqlite3":         "cgo SQLite bindings",
	"golang.org/x/mobile":                 "cgo on its mobile targets",
}

// depPackage holds the fields of `go list -deps -json` the dependency
// rules read.
type depPackage struct {
	ImportPath string
	Standard   bool
	CgoFiles   []string
	Module     *struct{ Path, Version string }
	Error      *struct{ Err string }
}

func TestDependencyGraph(t *testing.T) {
	mains := mainPackages(t)
	if len(mains) == 0 {
		t.Fatal("no main package found under ./cmd/...")
	}
	for _, target := range crossTargets {
		// With cgo enabled, go list reports the files that import "C" as
		// CgoFiles; with it off they are silently left out, so the cgo rule
		// lists with it on. The denylist reads the graph that actually
		// ships, built with it off.
		for _, cgo := range []bool{true, false} {
			pkgs := listDeps(t, target, cgo, nil, mains...)
			if len(pkgs) == 0 {
				t.Fatalf("%s: go list found no packages", target)
			}
			var v []string
			if cgo {
				if strings.HasPrefix(target, "linux/") {
					// When the probe enables cgo on Linux, goffi swaps its
					// pure Go loader for dl_cgo.go. Check both graphs. Only
					// that exact probe-only file may disappear in the second.
					v = checkNoCgo(slices.DeleteFunc(pkgs, probeLoader))
					shipped := listDeps(t, target, true, []string{"-tags=goffi_dynimport"}, mains...)
					v = append(v, checkNoCgo(shipped)...)
				} else {
					v = checkNoCgo(pkgs)
				}
			} else {
				v = checkDenylist(pkgs)
			}
			for _, msg := range v {
				t.Errorf("%s: %s", target, msg)
			}
		}
	}
}

func probeLoader(p depPackage) bool {
	const mod = "github.com/trogonengine/goffi"
	return p.Module != nil && p.Module.Path == mod && p.ImportPath == mod+"/internal/dl" &&
		slices.Equal(p.CgoFiles, []string{"dl_cgo.go"})
}

// TestDependencyRulesCatchViolations proves each dependency rule fires.
func TestDependencyRulesCatchViolations(t *testing.T) {
	mod := func(p string) *struct{ Path, Version string } {
		return &struct{ Path, Version string }{Path: p, Version: "v1.0.0"}
	}
	const goffi = "github.com/trogonengine/goffi"
	loader := depPackage{ImportPath: goffi + "/internal/dl", Module: mod(goffi), CgoFiles: []string{"dl_cgo.go"}}
	if !probeLoader(loader) || len(checkNoCgo([]depPackage{loader})) != 1 {
		t.Error("only the default cgo probe may use the alternate goffi loader")
	}
	for _, p := range []depPackage{
		{ImportPath: goffi + "/internal/dl", Module: mod(goffi), CgoFiles: []string{"dl_cgo.go", "another.go"}},
		{ImportPath: goffi + "/other", Module: mod(goffi), CgoFiles: []string{"dl_cgo.go"}},
		{ImportPath: goffi + "/internal/dl", Module: mod("example.com/other"), CgoFiles: []string{"dl_cgo.go"}},
	} {
		if probeLoader(p) {
			t.Errorf("unrelated cgo imports escaped the probe: %v", p)
		}
	}
	tests := []struct {
		name string
		pkg  depPackage
		cgo  string // substring of the cgo rule's single violation; "" for none
		deny string // the same for the denylist rule
	}{
		{"standard library with cgo", depPackage{ImportPath: "net", Standard: true, CgoFiles: []string{"cgo_linux.go"}}, "", ""},
		{"pure third party", depPackage{ImportPath: "github.com/gogpu/wgpu", Module: mod("github.com/gogpu/wgpu")}, "", ""},
		{"third party with cgo", depPackage{ImportPath: "github.com/x/y", Module: mod("github.com/x/y"), CgoFiles: []string{"c.go"}},
			`imports "C"`, ""},
		{"engine package with cgo", depPackage{ImportPath: modulePath + "/plugins/x", Module: mod(modulePath), CgoFiles: []string{"c.go"}},
			`imports "C"`, ""},
		{"denied module", depPackage{ImportPath: "github.com/go-webgpu/webgpu/wgpu", Module: mod("github.com/go-webgpu/webgpu")},
			"", "on the denylist"},
		{"denied module, major version", depPackage{ImportPath: "github.com/go-gl/glfw/v3.3/glfw", Module: mod("github.com/go-gl/glfw/v3.3")},
			"", "on the denylist"},
		{"denylist matches whole path elements", depPackage{ImportPath: "github.com/go-gl/mathgl/mgl32", Module: mod("github.com/go-gl/mathgl")},
			"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, c := range []struct {
				rule string
				got  []string
				want string
			}{
				{"cgo", checkNoCgo([]depPackage{tt.pkg}), tt.cgo},
				{"denylist", checkDenylist([]depPackage{tt.pkg}), tt.deny},
			} {
				switch {
				case c.want == "" && len(c.got) != 0:
					t.Errorf("%s rule: unexpected violations: %q", c.rule, c.got)
				case c.want != "" && (len(c.got) != 1 || !strings.Contains(c.got[0], c.want)):
					t.Errorf("%s rule: violations = %q, want one containing %q", c.rule, c.got, c.want)
				}
			}
		})
	}

	// Exercise the denylist on a real graph even when the GPU version
	// no longer ships the optional backend. Inject the binding in memory
	// so the positive control does not depend on an obsolete build tag.
	t.Run("banned native binding", func(t *testing.T) {
		pkgs := listDeps(t, "linux/amd64", false, nil, mainPackages(t)...)
		if v := checkDenylist(pkgs); len(v) != 0 {
			t.Fatalf("unexpected denied modules in the default graph: %q", v)
		}
		const binding = "github.com/go-webgpu/webgpu"
		pkgs = append(pkgs, depPackage{ImportPath: binding + "/wgpu", Module: mod(binding)})
		if v := checkDenylist(pkgs); len(v) != 1 || !strings.Contains(v[0], binding+" is on the denylist") {
			t.Errorf("expected exactly one native binding violation, got %q", v)
		}
	})
}

// checkNoCgo reports every package outside the standard library that has
// files importing "C". The standard library's cgo files (net, os/user,
// runtime/cgo) are left out: they have pure-Go fallbacks that the
// CGO_ENABLED=0 build uses.
func checkNoCgo(pkgs []depPackage) []string {
	var out []string
	for _, p := range pkgs {
		if p.Standard || len(p.CgoFiles) == 0 {
			continue
		}
		out = append(out, p.ImportPath+`: imports "C" in `+strings.Join(p.CgoFiles, ", ")+
			"; shipped binaries build with CGO_ENABLED=0 and no module may use cgo")
	}
	return out
}

// checkDenylist reports every package that comes from a denied module.
func checkDenylist(pkgs []depPackage) []string {
	var out []string
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		for denied, why := range moduleDenylist {
			if under(p.Module.Path, denied) {
				out = append(out, p.ImportPath+": module "+p.Module.Path+" is on the denylist ("+why+")")
			}
		}
	}
	return out
}

// mainPackages returns the import paths of the main packages under cmd/.
func mainPackages(t *testing.T) []string {
	t.Helper()
	out := goCommand(t, nil, "list", "-f", `{{if eq .Name "main"}}{{.ImportPath}}{{end}}`, "./cmd/...", "github.com/trogonengine/trogon/agents/cmd/...", "github.com/trogonengine/trogon/editor/cmd/...")
	return strings.Fields(string(out))
}

// listDeps runs `go list -deps` for one GOOS/GOARCH target.
func listDeps(t *testing.T, target string, cgo bool, flags []string, pkgs ...string) []depPackage {
	t.Helper()
	goos, goarch, _ := strings.Cut(target, "/")
	env := []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"}
	if cgo {
		env[2] = "CGO_ENABLED=1"
	}
	args := append([]string{"list", "-deps", "-e", "-json=ImportPath,Standard,CgoFiles,Module,Error"}, flags...)
	out := goCommand(t, env, append(args, pkgs...)...)

	var list []depPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p depPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decoding go list output: %v", err)
		}
		if p.Error != nil {
			t.Fatalf("%s: go list: package %s: %s", target, p.ImportPath, p.Error.Err)
		}
		list = append(list, p)
	}
	return list
}

// goCommand runs the go command in the module root with extra environment
// and returns its standard output.
func goCommand(t *testing.T, env []string, args ...string) []byte {
	t.Helper()
	cmd := goCmd(t, env, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, stderr.Bytes())
	}
	return out
}

// rustTagRE matches a -tags flag whose list holds the rust tag: -tags rust,
// -tags=rust, -tags "x,rust", GOFLAGS=-tags=rust.
var rustTagRE = regexp.MustCompile(`-tags(=|\s+)["']?[^\s"']*\brust\b`)

// TestNoRustBuildTag checks that no build or release script, and no
// go:generate line, builds with gogpu's banned -tags rust backend
// (01-vision-scope-constraints.md, "Banned build modes"). Scripts are shell,
// PowerShell, batch, make, Docker and YAML files anywhere in the repository.
func TestNoRustBuildTag(t *testing.T) {
	scanned := 0
	for _, root := range sdkRoots(t) {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if !isBuildScript(path) && filepath.Ext(path) != ".go" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scanned++
			for _, v := range rustTagLines(path, data) {
				t.Error(v)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if scanned < 100 {
		t.Fatalf("scanned only %d files; the walk is not seeing the repository", scanned)
	}
}

// TestRustTagRuleCatchesViolations proves the -tags rust rule fires.
func TestRustTagRuleCatchesViolations(t *testing.T) {
	tests := []struct {
		name, file, text string
		bad              bool
	}{
		{"shell script", "build.sh", "go build -tags rust ./cmd/game\n", true},
		{"equals form", "release.sh", "GOFLAGS=-tags=rust go build ./...\n", true},
		{"tag list", "x.ps1", `go build -tags "debug,rust" .` + "\n", true},
		{"workflow", "ci.yml", "run: go build -tags='rust' ./...\n", true},
		{"go:generate", "gen.go", "//go:generate go build -tags rust -o x .\n", true},
		{"other tag", "build.sh", "go build -tags agentapi ./cmd/game\n", false},
		{"comment", "build.sh", "# never use -tags rust\necho trust\n", false},
		{"after a command", "build.sh", "go build -tags rust . # see below\n", true},
		{"tag that contains rust", "build.sh", "go build -tags rusty .\n", false},
		{"go code outside go:generate", "x.go", `var s = "-tags rust"` + "\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rustTagLines(tt.file, []byte(tt.text)); (len(got) != 0) != tt.bad {
				t.Errorf("violations = %q, want any: %v", got, tt.bad)
			}
		})
	}
}

// isBuildScript reports whether path names a script the rust-tag rule reads.
func isBuildScript(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".mk", ".yml", ".yaml":
		return true
	}
	base := filepath.Base(path)
	return base == "Makefile" || base == "GNUmakefile" || base == "Dockerfile"
}

// rustTagLines returns one message per line of a file that builds with
// -tags rust. In Go files only go:generate lines count; in scripts, every
// line but a whole-line comment (a comment may say the mode is banned).
func rustTagLines(path string, data []byte) []string {
	var out []string
	goFile := filepath.Ext(path) == ".go"
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		trimmed := strings.TrimSpace(line)
		if goFile && !strings.HasPrefix(trimmed, "//go:generate") {
			continue
		}
		if !goFile && (strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "::") ||
			strings.HasPrefix(strings.ToUpper(trimmed), "REM ")) {
			continue
		}
		if rustTagRE.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: builds with -tags rust, a banned build mode: %s", path, n, strings.TrimSpace(line)))
		}
	}
	return out
}

// goCmd returns a go command run in the module root with extra
// environment.
func goCmd(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go command not found: %v", err)
	}
	cmd := exec.Command(goTool, args...)
	cmd.Env = append(slices.Clone(os.Environ()), env...)
	return cmd
}

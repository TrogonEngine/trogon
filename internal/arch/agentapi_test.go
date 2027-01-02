package arch_test

// Compile-time exclusion of the agent API (docs/blueprint/10-agent-api.md,
// "Safety guardrails"; docs/checklists/ci-gates.md, "Release binary has no
// agentapi symbols"). Every file of plugins/agentapi, and every file that
// imports it, is behind the agentapi build tag, so a release build (no
// tag) cannot reach it. Two checks, each with a positive control built
// with the tag:
//
//   - the build graph: `go list -deps` of every cmd/ binary, on every
//     cross-build target, holds no package under plugins/agentapi;
//   - the binary: cmd/headless built for linux/amd64 has no symbol of the
//     package in its ELF symbol table and not its import path anywhere in
//     its bytes (which also covers a stripped build: function and type
//     names stay in the pclntab and the type data).
//
// The graph check is the primary one: it is exact, fast and covers every
// binary and target. The binary check proves the graph check measures
// what ships.

import (
	"bytes"
	"debug/elf"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	agentapiPkg = "github.com/trogonengine/trogon/authoring/agents/agentapi"
	agentapiTag = "agentapi"
)

// agentapiPackages returns the packages of a graph under plugins/agentapi.
func agentapiPackages(pkgs []depPackage) []string {
	var out []string
	for _, p := range pkgs {
		if under(p.ImportPath, agentapiPkg) {
			out = append(out, p.ImportPath)
		}
	}
	return out
}

func TestReleaseGraphHasNoAgentAPI(t *testing.T) {
	mains := mainPackages(t)
	if !slices.Contains(mains, headlessPkg) {
		t.Fatalf("cmd/headless is not among the main packages %q", mains)
	}
	for _, target := range crossTargets {
		if found := agentapiPackages(listDeps(t, target, false, nil, mains...)); len(found) > 0 {
			t.Errorf("%s: the release build of the cmd/ binaries includes %q; put it behind the %s build tag",
				target, found, agentapiTag)
		}
		// The control: with the tag, headless hosts the API. The tagged
		// graph meets the same dependency rules as the release one.
		tagged := listDeps(t, target, false, []string{"-tags=" + agentapiTag}, headlessPkg)
		if len(agentapiPackages(tagged)) == 0 {
			t.Fatalf("%s: cmd/headless -tags %s does not include %s: the check proves nothing", target, agentapiTag, agentapiPkg)
		}
		for _, v := range checkDenylist(tagged) {
			t.Errorf("%s: cmd/headless -tags %s: %s", target, agentapiTag, v)
		}
	}
}

func TestReleaseBinaryHasNoAgentAPISymbols(t *testing.T) {
	if testing.Short() {
		t.Skip("links cmd/headless twice; -short skips it")
	}
	dir := t.TempDir()
	build := func(name string, tags ...string) string {
		out := filepath.Join(dir, name)
		args := []string{"build", "-o", out}
		if len(tags) > 0 {
			args = append(args, "-tags="+strings.Join(tags, ","))
		}
		goCommandCombined(t, []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0"}, append(args, headlessPkg)...)
		return out
	}
	release, err := agentapiTraces(build("headless"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range release {
		t.Errorf("the release cmd/headless binary holds %s", s)
	}
	tagged, err := agentapiTraces(build("headless-agentapi", agentapiTag))
	if err != nil {
		t.Fatal(err)
	}
	if len(tagged) < 2 {
		t.Errorf("cmd/headless -tags %s shows %q: the check proves nothing", agentapiTag, tagged)
	}
}

// agentapiTraces returns what of plugins/agentapi an ELF binary holds:
// the first of its symbols, and its import path in the raw bytes.
func agentapiTraces(name string) ([]string, error) {
	f, err := elf.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range syms {
		if strings.HasPrefix(s.Name, agentapiPkg+".") || strings.HasPrefix(s.Name, agentapiPkg+"/") {
			out = append(out, "symbol "+s.Name)
			break
		}
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(b, []byte(agentapiPkg)) {
		out = append(out, "the string "+agentapiPkg)
	}
	return out, nil
}

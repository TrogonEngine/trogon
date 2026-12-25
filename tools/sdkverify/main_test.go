package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The fake world: an engine module the SDK pins (eng: v1.0.1 behaves as
// v1.0.0, v1.1.0 does not), an upstream module the SDK forks (gpu) and its
// fork (gpufork, which keeps the upstream module path), and a runner
// module with a second project inside it (suite and its example/demo).
// testdata/modules holds them by path@version; fakeProxy serves them to
// the go command from a file proxy, so the tests need no network.

// sdkA, sdkB and sdkC are SDK go.mod files: B moves the engine and the
// fork without changing behaviour, C moves the engine to a release that
// changes it.
const (
	sdkA = `module example.com/sdk

go 1.27

require (
	example.com/eng v1.0.0
	example.com/gpu v1.0.0
	example.com/suite v1.0.0
)

replace example.com/gpu v1.0.0 => example.com/gpufork v1.0.0
`
	sdkB = `module example.com/sdk

go 1.27

require (
	example.com/eng v1.0.1
	example.com/gpu v1.0.0
	example.com/suite v1.0.1
)

replace example.com/gpu v1.0.0 => example.com/gpufork v1.0.1
`
	sdkC = `module example.com/sdk

go 1.27

require (
	example.com/eng v1.1.0
	example.com/gpu v1.0.0
	example.com/suite v1.0.0
)

replace example.com/gpu v1.0.0 => example.com/gpufork v1.0.0
`
)

// fakeProxy serves testdata/modules through a file GOPROXY with its own
// module cache and returns a scratch directory.
func fakeProxy(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command:", err)
	}
	root := t.TempDir()
	proxy := filepath.Join(root, "proxy")
	dirs, err := filepath.Glob(filepath.Join("testdata", "modules", "example.com", "*@*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no fake modules: %v", err)
	}
	lists := map[string][]string{}
	for _, dir := range dirs {
		name, ver, _ := strings.Cut(filepath.Base(dir), "@")
		mod := "example.com/" + name
		at := filepath.Join(proxy, filepath.FromSlash(mod), "@v")
		lists[at] = append(lists[at], ver)
		gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(at, ver+".mod"), gomod)
		mustWrite(t, filepath.Join(at, ver+".info"), fmt.Appendf(nil, `{"Version":%q,"Time":"2026-01-01T00:00:00Z"}`, ver))
		mustWrite(t, filepath.Join(at, ver+".zip"), moduleZip(t, dir, mod+"@"+ver))
	}
	for at, vers := range lists {
		mustWrite(t, filepath.Join(at, "list"), []byte(strings.Join(vers, "\n")+"\n"))
	}
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GONOPROXY", "")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GONOSUMDB", "")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOMODCACHE", filepath.Join(root, "modcache"))
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOTOOLCHAIN", "local")
	return root
}

func moduleZip(t *testing.T, dir, prefix string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		w, err := zw.Create(prefix + "/" + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func mustWrite(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := writeFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// goIn runs the go command in dir with the test's environment.
func goIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := (&runner{}).output(context.Background(), dir, "go", args...); err != nil {
		t.Fatal(err)
	}
}

// gameConsumer copies testdata/game to a scratch checkout, with gomod in
// place of its go.mod when not "", and tidies it there.
func gameConsumer(t *testing.T, root, name, gomod string) consumer {
	t.Helper()
	dir := filepath.Join(root, "checkouts", name)
	if err := copyDir(filepath.Join("testdata", "game"), dir); err != nil {
		t.Fatal(err)
	}
	if gomod != "" {
		mustWrite(t, filepath.Join(dir, "go.mod"), []byte(gomod))
	}
	goIn(t, dir, "mod", "tidy")
	return consumer{Name: name, Repo: dir, Routes: []route{{Name: "game", Package: "./cmd/game"}}}
}

// demoConsumer makes a Git repository of the suite module tagged v1.0.0
// and returns its example/demo as a consumer of its own, as the lamps
// example is used.
func demoConsumer(t *testing.T, root string) consumer {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git:", err)
	}
	repo := filepath.Join(root, "checkouts", "suite")
	if err := copyDir(filepath.Join("testdata", "modules", "example.com", "suite@v1.0.0"), repo); err != nil {
		t.Fatal(err)
	}
	r := &runner{}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "."},
		{"-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "suite"},
		{"tag", "v1.0.0"},
	} {
		if _, err := r.output(context.Background(), repo, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	return consumer{
		Name: "demo", Repo: repo, Ref: "HEAD", Path: "example/demo",
		Module: "demo", Parent: "example.com/suite",
		Routes: []route{{Name: "demo", Package: "./cmd/demo", Dir: "testdata"}},
	}
}

// The consumer that ships with the SDK is where the tool looks for it.
func TestLampsIsInSDK(t *testing.T) {
	top := filepath.Join("..", "..")
	mod, err := os.ReadFile(filepath.Join(top, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range defaultConsumers("waterworks", top, "HEAD") {
		if c.Module == "" {
			continue // a checkout of its own
		}
		if c.Repo != top || !strings.HasPrefix(string(mod), "module "+c.Parent+"\n") {
			t.Errorf("%s: %s is not the module of %s", c.Name, c.Parent, c.Repo)
		}
		for _, r := range c.Routes {
			for _, dir := range []string{r.Package, r.Dir} {
				if info, err := os.Stat(filepath.Join(c.Repo, c.Path, dir)); err != nil || !info.IsDir() {
					t.Errorf("%s: no %s: %v", c.Name, dir, err)
				}
			}
		}
	}
}

// verifyFake checks the update from the SDK go.mod from ("" for none) to
// to on the consumers.
func verifyFake(t *testing.T, root, from, to string, consumers ...consumer) *report {
	t.Helper()
	tmp, err := os.MkdirTemp(root, "work-")
	if err != nil {
		t.Fatal(err)
	}
	toFile := filepath.Join(tmp, "to", "go.mod")
	mustWrite(t, toFile, []byte(to))
	fromFile := ""
	if from != "" {
		fromFile = filepath.Join(tmp, "from", "go.mod")
		mustWrite(t, fromFile, []byte(from))
	}
	rep, err := verify(context.Background(), &runner{}, tmp, "", fromFile, toFile, "", time.Minute, consumers)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func phaseOf(t *testing.T, c consumerReport, name string) phase {
	t.Helper()
	for _, p := range c.Phases {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("%s has no %s phase (error %q)", c.Name, name, c.Error)
	return phase{}
}

func forkStatus(p phase, mod string) forkCheck {
	for _, f := range p.Forks {
		if f.Module == mod {
			return f
		}
	}
	return forkCheck{}
}

// treeHash digests every file under dir, .git included.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		fmt.Fprintf(h, "%s %d\n", p, len(data))
		h.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Git can rewrite the index during a read-only status check. Force a stale
// stat entry so an inherited GIT_OPTIONAL_LOCKS=1 would change the file.
func TestReadOnlyGitLeavesIndexUntouched(t *testing.T) {
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	demo := demoConsumer(t, t.TempDir())
	name := filepath.Join(demo.Repo, "go.mod")
	old := time.Unix(1000000000, 0)
	if err := os.Chtimes(name, old, old); err != nil {
		t.Fatal(err)
	}
	before := treeHash(t, demo.Repo)
	status, err := (&runner{}).output(context.Background(), demo.Repo, "git", "status", "--porcelain")
	if err != nil || status != "" {
		t.Fatalf("status %q: %v", status, err)
	}
	if treeHash(t, demo.Repo) != before {
		t.Fatal("Git refreshed the consumer checkout")
	}
}

// A behaviour-neutral update passes on both consumers: they build, have
// the intended fork, replay the same route results, and the revert gives
// back the baseline. The checkouts are untouched and the report does not
// depend on where it ran.
func TestNeutralUpdatePasses(t *testing.T) {
	root := fakeProxy(t)
	game := gameConsumer(t, root, "game", "")
	demo := demoConsumer(t, root)
	before := []string{treeHash(t, game.Repo), treeHash(t, demo.Repo)}

	rep := verifyFake(t, root, sdkA, sdkB, game, demo)
	if !rep.OK {
		t.Fatalf("report not ok:\n%s", text(rep))
	}
	g, d := rep.Consumers[0], rep.Consumers[1]
	wantApplied := []string{
		"require example.com/eng v1.0.1",
		"replace example.com/gpu v1.0.0 => example.com/gpufork v1.0.1",
	}
	if !slices.Equal(g.Applied, wantApplied) {
		t.Errorf("game applied %q, want %q", g.Applied, wantApplied)
	}
	if f := forkStatus(phaseOf(t, g, "baseline"), "example.com/gpu"); f.Status != forkWrong || f.Actual != "example.com/gpufork v1.0.0" {
		t.Errorf("game baseline fork = %+v, want wrong (built from gpufork v1.0.0)", f)
	}
	if f := forkStatus(phaseOf(t, g, "update"), "example.com/gpu"); f.Status != forkOK {
		t.Errorf("game update fork = %+v, want ok", f)
	}
	if moved := phaseOf(t, g, "update").Graph.Moved; len(moved) != 2 {
		t.Errorf("game update moved %q, want eng and gpu", moved)
	}
	if !slices.Equal(d.Applied, []string{"require example.com/suite v1.0.1"}) {
		t.Errorf("demo applied %q", d.Applied)
	}
	if !strings.Contains(d.Source, "as demo requiring example.com/suite v1.0.0") {
		t.Errorf("demo source %q does not name the tagged version", d.Source)
	}
	if f := forkStatus(phaseOf(t, d, "update"), "example.com/gpu"); f.Status != forkUnused {
		t.Errorf("demo fork = %+v, want unused", f)
	}
	for _, c := range rep.Consumers {
		base := phaseOf(t, c, "baseline")
		if len(base.Routes) != 1 || base.Routes[0].Lines == 0 || base.Routes[0].Exit != 0 {
			t.Errorf("%s baseline routes = %+v", c.Name, base.Routes)
		}
		if rev := phaseOf(t, c, "revert"); rev.Graph.Hash != base.Graph.Hash || len(rev.Graph.Moved) != 0 {
			t.Errorf("%s revert graph %s moved %q, baseline %s", c.Name, rev.Graph.Hash, rev.Graph.Moved, base.Graph.Hash)
		}
	}

	after := []string{treeHash(t, game.Repo), treeHash(t, demo.Repo)}
	if !slices.Equal(before, after) {
		t.Error("a consumer checkout changed")
	}
	again := verifyFake(t, root, sdkA, sdkB, game, demo)
	if a, b := jsonOf(t, rep), jsonOf(t, again); a != b {
		t.Errorf("two runs differ:\n%s\n%s", a, b)
	}
}

// An update that changes behaviour is reported as a difference on the
// route that sees it, and reverting the pins restores the baseline.
func TestBehaviourChangeIsReported(t *testing.T) {
	root := fakeProxy(t)
	rep := verifyFake(t, root, sdkA, sdkC, gameConsumer(t, root, "game", ""))
	c := rep.Consumers[0]
	if rep.OK || c.Verdict.Unchanged || !c.Verdict.Restored || !c.Verdict.Builds || !c.Verdict.Forks {
		t.Fatalf("verdict %+v ok=%v, want only the routes changed:\n%s", c.Verdict, rep.OK, text(rep))
	}
	upd := phaseOf(t, c, "update")
	if want := `line 1: "engine two", was "engine one"`; upd.Routes[0].Change != want {
		t.Errorf("update change = %q, want %q", upd.Routes[0].Change, want)
	}
	if rev := phaseOf(t, c, "revert"); rev.Routes[0].Change != "" || rev.Routes[0].Hash != phaseOf(t, c, "baseline").Routes[0].Hash {
		t.Errorf("revert route = %+v, want the baseline result", rev.Routes[0])
	}
	if out := text(rep); !strings.Contains(out, "CHANGED: line 1") || !strings.Contains(out, "sdkverify: FAIL") {
		t.Errorf("text report does not show the change:\n%s", out)
	}
}

// A consumer without the fork, or with another one, is reported against
// the fork the SDK intends; so is an update whose replace line cannot
// apply because the consumer selects a different upstream version.
func TestForkDetection(t *testing.T) {
	root := fakeProxy(t)
	const header = "module example.com/game\n\ngo 1.27\n\n"
	nofork := gameConsumer(t, root, "nofork", header+"require (\n\texample.com/eng v1.0.0\n\texample.com/gpu v1.0.0\n)\n")
	newer := gameConsumer(t, root, "newer", header+"require (\n\texample.com/eng v1.0.0\n\texample.com/gpu v1.1.0\n)\n")
	rep := verifyFake(t, root, sdkA, sdkB, nofork, newer)

	c := rep.Consumers[0]
	if f := forkStatus(phaseOf(t, c, "baseline"), "example.com/gpu"); f.Status != forkMissing || f.Selected != "v1.0.0" || f.Intended != "example.com/gpufork v1.0.1" {
		t.Errorf("nofork baseline = %+v, want missing", f)
	}
	if f := forkStatus(phaseOf(t, c, "update"), "example.com/gpu"); f.Status != forkOK {
		t.Errorf("nofork update = %+v, want ok", f)
	}
	if !c.Verdict.Forks || c.Verdict.Unchanged || !c.Verdict.Restored {
		t.Errorf("nofork verdict %+v: the fork now applies, so the GPU route changes", c.Verdict)
	}
	if ch := phaseOf(t, c, "update").Routes[0].Change; ch != `line 2: "gpu fork", was "gpu upstream"` {
		t.Errorf("nofork change = %q", ch)
	}

	c = rep.Consumers[1]
	if f := forkStatus(phaseOf(t, c, "update"), "example.com/gpu"); f.Status != forkMissing || f.Selected != "v1.1.0" {
		t.Errorf("newer update = %+v, want missing at v1.1.0: the replace is for v1.0.0", f)
	}
	if c.Verdict.Forks || rep.OK {
		t.Errorf("newer verdict %+v ok=%v, want the forks to fail", c.Verdict, rep.OK)
	}
	if out := text(rep); !strings.Contains(out, "fork example.com/gpu v1.1.0: missing (built from upstream, intended example.com/gpufork v1.0.1)") {
		t.Errorf("text report does not name the missing fork:\n%s", out)
	}
}

func TestCheckForks(t *testing.T) {
	intended := []fork{
		{version{"a", "v1"}, version{"fork/a", "v2"}},
		{version{"b", "v1"}, version{"fork/b", "v2"}},
		{version{"c", "v1"}, version{"fork/c", "v2"}},
		{version{"d", "v1"}, version{"fork/d", "v2"}},
		{version{"e", ""}, version{"fork/e", "v2"}},
	}
	mods := []module{
		{Path: "main", Main: true},
		{Path: "a", Version: "v1", Replace: &version{"fork/a", "v2"}},
		{Path: "b", Version: "v1"},
		{Path: "c", Version: "v1", Replace: &version{"fork/c", "v1"}},
		{Path: "e", Version: "v3", Replace: &version{"../e", ""}},
		{Path: "x", Version: "v1", Replace: &version{"fork/x", "v1"}},
	}
	var got []string
	for _, c := range checkForks(mods, intended) {
		got = append(got, c.Module+" "+c.Status)
	}
	want := []string{"a ok", "b missing", "c wrong", "d unused", "e wrong", "x extra"}
	if !slices.Equal(got, want) {
		t.Errorf("checkForks = %q, want %q", got, want)
	}
}

func TestNewUpdate(t *testing.T) {
	mf := func(reqs []version, forks []fork) *modFile {
		m := &modFile{}
		m.Module.Path = "sdk"
		for _, r := range reqs {
			m.Require = append(m.Require, struct {
				Path, Version string
				Indirect      bool
			}{r.Path, r.Version, false})
		}
		m.Replace = forks
		return m
	}
	from := mf([]version{{"a", "v1"}, {"b", "v1"}}, []fork{
		{version{"x", "v1"}, version{"fx", "v1"}},
		{version{"y", "v1"}, version{"fy", "v1"}},
	})
	to := mf([]version{{"a", "v1"}, {"b", "v2"}, {"c", "v1"}}, []fork{
		{version{"x", "v1"}, version{"fx", "v2"}},
	})
	u := newUpdate(from, to, "v9")
	if got := fmt.Sprint(u.Pins); got != "[b v2 c v1 sdk v9]" {
		t.Errorf("delta pins = %s", got)
	}
	if got := fmt.Sprint(u.Forks); got != "[x v1 => fx v2]" {
		t.Errorf("delta forks = %s", got)
	}
	if got := fmt.Sprint(u.Drop); got != "[y v1]" {
		t.Errorf("delta drop = %s", got)
	}
	full := newUpdate(nil, to, "")
	if len(full.Pins) != 3 || len(full.Forks) != 1 || len(full.Drop) != 0 {
		t.Errorf("full update = %+v", full)
	}

	consumer := mf(nil, []fork{{version{"y", ""}, version{"../y", ""}}, {version{"x", "v0"}, version{"fx", "v0"}}})
	consumer.Module.Path = "game"
	graph := map[string]module{
		"b": {Path: "b", Version: "v2"},
		"c": {Path: "c", Version: "v0"},
		"x": {Path: "x", Version: "v1"},
	}
	args, applied := u.editArgs(consumer, graph)
	wantArgs := []string{"-require=c@v1", "-dropreplace=x@v0", "-replace=x@v1=fx@v2", "-dropreplace=y"}
	if !slices.Equal(args, wantArgs) {
		t.Errorf("editArgs = %q, want %q", args, wantArgs)
	}
	if len(applied) != 3 {
		t.Errorf("applied = %q", applied)
	}
}

func TestCompareRoute(t *testing.T) {
	base := routeResult{Exit: 0, Hash: "h1", stdout: []string{"a", "b"}}
	for _, tt := range []struct {
		r    routeResult
		want string
	}{
		{routeResult{Exit: 0, Hash: "h1", stdout: []string{"a", "b"}}, ""},
		{routeResult{Exit: 1, Hash: "h1", stdout: []string{"a", "b"}}, "exit 1, was 0"},
		{routeResult{Exit: 0, Hash: "h2", stdout: []string{"a", "c"}}, `line 2: "c", was "b"`},
		{routeResult{Exit: 0, Hash: "h3", stdout: []string{"a"}}, `line 2: "", was "b"`},
		{routeResult{Build: "error"}, "does not build"},
	} {
		if got := compareRoute(base, tt.r); got != tt.want {
			t.Errorf("compareRoute(%+v) = %q, want %q", tt.r, got, tt.want)
		}
	}
}

func TestRewriteImports(t *testing.T) {
	dir := t.TempDir()
	src := "package main\n\nimport (\n\t\"example.com/suite\"\n\t\"example.com/suite/example/demo\"\n\t\"example.com/suite/example/demo/sub\"\n\t\"example.com/suite/example/demox\"\n)\n"
	mustWrite(t, filepath.Join(dir, "cmd", "main.go"), []byte(src))
	if err := rewriteImports(dir, "example.com/suite/example/demo", "demo"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "cmd", "main.go"))
	want := "package main\n\nimport (\n\t\"example.com/suite\"\n\t\"demo\"\n\t\"demo/sub\"\n\t\"example.com/suite/example/demox\"\n)\n"
	if string(got) != want {
		t.Errorf("rewritten:\n%s\nwant:\n%s", got, want)
	}
}

func text(rep *report) string {
	var b bytes.Buffer
	writeText(&b, rep)
	return b.String()
}

func jsonOf(t *testing.T, rep *report) string {
	t.Helper()
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A go.mod named by a relative path with a directory in it is read from
// that directory, not from the directory twice over.
func TestReadModFileRelativePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "next"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "next", "go.mod"), []byte("module example.com/next\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	m, err := readModFile(context.Background(), &runner{}, filepath.Join("next", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Module.Path != "example.com/next" {
		t.Errorf("module %q", m.Module.Path)
	}
}

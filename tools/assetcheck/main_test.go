package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, data := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func meta(guid string) string {
	return `{"schema_version": 1, "guid": "` + guid + `", "importer": "wgsl"}` + "\n"
}

func runIn(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	t.Chdir(dir)
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String() + errb.String()
}

func TestCleanRoot(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"assets/shaders/a.wgsl":      "fn a() {}\n",
		"assets/shaders/a.wgsl.meta": meta("0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"),
		"assets/caf\u00e9.wgsl":      "fn b() {}\n", // NFC: fine
		"assets/caf\u00e9.wgsl.meta": meta("1b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"),
		"assets/README.txt":          "no importer, no .meta needed\n",
	})
	if code, out := runIn(t, dir); code != 0 {
		t.Errorf("exit %d on a clean root:\n%s", code, out)
	}
}

func TestNoRoot(t *testing.T) {
	code, out := runIn(t, t.TempDir())
	if code != 0 || !strings.Contains(out, "no asset roots") {
		t.Errorf("exit %d without assets/:\n%s", code, out)
	}
	if code, _ := runIn(t, t.TempDir(), "missing"); code != 2 {
		t.Errorf("exit %d for a named root that does not exist, want 2", code)
	}
}

// TestBadRoot: each kind of problem fails the check, and nothing is
// created: a missing .meta stays missing.
func TestBadRoot(t *testing.T) {
	dir := t.TempDir()
	const g = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"
	writeTree(t, dir, map[string]string{
		"assets/a.wgsl":               "fn a() {}\n",
		"assets/a.wgsl.meta":          meta(g),
		"assets/b.wgsl":               "fn b() {}\n",
		"assets/b.wgsl.meta":          meta(g), // copied by hand
		"assets/nometa.wgsl":          "fn c() {}\n",
		"assets/gone.wgsl.meta":       meta("2b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"),
		"assets/cafe\u0301.wgsl":      "fn d() {}\n", // NFD
		"assets/cafe\u0301.wgsl.meta": meta("3b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"),
		"assets/Rock.wgsl":            "fn e() {}\n",
		"assets/Rock.wgsl.meta":       meta("4b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"),
		"assets/rock.wgsl":            "fn f() {}\n",
		"assets/rock.wgsl.meta":       meta("5b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"),
	})
	code, out := runIn(t, dir)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	wants := []string{
		"assets/b.wgsl.meta: duplicate GUID " + g + ", also in a.wgsl.meta",
		"assets/nometa.wgsl: has no .meta",
		"assets/gone.wgsl.meta: orphaned .meta",
		"assets/cafe\u0301.wgsl: holds the combining mark U+0301",
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, "assets")); len(ents) == 12 {
		// Only a case-sensitive file system can hold both.
		wants = append(wants, "assets/rock.wgsl: differs from Rock.wgsl only in case")
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "nometa.wgsl.meta")); !os.IsNotExist(err) {
		t.Errorf("assetcheck created a .meta: %v", err)
	}
}

func TestGitPaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	writeTree(t, dir, map[string]string{"docs/Readme.md": "x\n", "src/main.go": "package main\n"})
	if code, out := runIn(t, dir, "-git"); code != 0 {
		t.Errorf("exit %d on a clean repository:\n%s", code, out)
	}
	writeTree(t, dir, map[string]string{"Docs/other.md": "y\n", "src/ma\u0303o.go": "package main\n"})
	code, out := runIn(t, dir, "-git")
	if code != 1 || !strings.Contains(out, "src/ma\u0303o.go: holds the combining mark U+0303") {
		t.Errorf("exit %d, want 1 and the NFD name:\n%s", code, out)
	}
	if ents, _ := os.ReadDir(dir); len(ents) == 4 && !strings.Contains(out, "docs: differs from Docs only in case") {
		t.Errorf("the directory collision is not reported:\n%s", out)
	}
}

// TestGitSkipsRoots: -git does not report a problem under an asset root
// twice, but still sees a directory colliding with the root.
func TestGitSkipsRoots(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	writeTree(t, dir, map[string]string{"assets/ma\u0303o.txt": "x\n", "Assets/other.txt": "y\n"})
	code, out := runIn(t, dir, "-git")
	if code != 1 || strings.Count(out, "U+0303") != 1 {
		t.Errorf("exit %d, want 1 and the NFD name once:\n%s", code, out)
	}
	if ents, _ := os.ReadDir(dir); len(ents) == 3 && !strings.Contains(out, "assets: differs from Assets only in case") {
		t.Errorf("the collision with the root is not reported:\n%s", out)
	}
}

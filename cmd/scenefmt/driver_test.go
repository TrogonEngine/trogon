package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGitDriverSetupAndRebase follows the §13 merge-driver acceptance: a
// clone whose .gitattributes names the driver but whose config lacks it
// is detected; once installed, a rebase of one branch onto another that
// edits a different entity of the same scene replays cleanly.
func TestGitDriverSetupAndRebase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	if testing.Short() {
		t.Skip("builds scenefmt and runs git")
	}
	bin := filepath.Join(t.TempDir(), "scenefmt")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	dir, home := t.TempDir(), t.TempDir()
	env := append(os.Environ(), "HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(home, "gitconfig"),
		"LC_ALL=C", "LANGUAGE=C", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = dir, env
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
		return string(b)
	}
	checkDriver := func() (int, string) {
		t.Helper()
		cmd := exec.Command(bin, "-check-driver", dir)
		cmd.Env = env
		var out bytes.Buffer
		cmd.Stderr = &out
		err := cmd.Run()
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), out.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0, out.String()
	}
	const file = "levels/room.scene"
	write := func(s string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	// Not a scene repository yet: nothing to check.
	if code, out := checkDriver(); code != 0 {
		t.Fatalf("no attributes: exit %d %s", code, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.scene merge=trogon-scene\n*.prefab merge=trogon-scene\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := checkDriver(); code != 1 || !strings.Contains(out, "git config merge.trogon-scene.driver") {
		t.Fatalf("missing setup: exit %d %s", code, out)
	}
	git("config", "merge.trogon-scene.driver", "'"+bin+"' -merge %O %A %B -path %P")
	if code, out := checkDriver(); code != 0 {
		t.Fatalf("installed: exit %d %s", code, out)
	}

	base := roomScene(t)
	write(base)
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "left")
	left := edit(t, base, moveChild, movedTo)
	write(left)
	git("commit", "-q", "-am", "left")
	git("checkout", "-q", "-b", "right", "main")
	write(edit(t, base, doorKey, key("blue")))
	git("commit", "-q", "-am", "right")
	git("rebase", "-q", "left")
	got := readFile(t, filepath.Join(dir, file))
	if got != edit(t, left, doorKey, key("blue")) {
		t.Fatalf("rebased scene lacks an edit:\n%s", got)
	}
	if b, err := exec.Command(bin, "-check", filepath.Join(dir, file)).CombinedOutput(); err != nil {
		t.Fatalf("scenefmt -check: %v\n%s", err, b)
	}
	if log := git("log", "--format=%s", "-3"); log != "right\nleft\nbase\n" {
		t.Fatalf("history after rebase:\n%s", log)
	}

	// Usage and a directory outside git.
	if code, _ := checkDriverIn(t, bin, t.TempDir()); code != 2 {
		t.Fatalf("outside a repository: exit %d", code)
	}
	if b, err := exec.Command(bin, "-check-driver", dir, dir).CombinedOutput(); err == nil {
		t.Fatalf("two directories accepted: %s", b)
	}
}

func checkDriverIn(t *testing.T, bin, dir string) (int, string) {
	t.Helper()
	cmd := exec.Command(bin, "-check-driver")
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), string(b)
	}
	return 0, string(b)
}

// TestCheckDriverInProcess covers -check-driver's outcomes without
// building the binary.
func TestCheckDriverInProcess(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	code := func(args ...string) (int, string) {
		var stderr bytes.Buffer
		return run(args, &bytes.Buffer{}, &stderr), stderr.String()
	}
	if c, out := code("-check-driver", dir); c != 0 {
		t.Fatalf("no attributes: %d %s", c, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.prefab merge=trogon-scene\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, out := code("-check-driver", dir); c != 1 || !strings.Contains(out, "line merges") {
		t.Fatalf("missing: %d %s", c, out)
	}
	if out, err := exec.Command("git", "-C", dir, "config", "merge.trogon-scene.driver", "scenefmt -merge %O %A %B").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if c, out := code("-check-driver", dir); c != 0 {
		t.Fatalf("installed: %d %s", c, out)
	}
	if c, _ := code("-check-driver", t.TempDir()); c != 2 {
		t.Fatalf("outside git: %d", c)
	}
	if c, _ := code("-check-driver", dir, dir); c != 2 {
		t.Fatalf("two directories: %d", c)
	}
}

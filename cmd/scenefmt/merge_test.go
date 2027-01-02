package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The two entities of testdata/good/room.scene and edits of each.
const (
	moveChild = `"position": [0.1, 1e-07, 0]`
	movedTo   = `"position": [0.5, 1e-07, 0]`
	doorKey   = `"key": "red"`
)

func roomScene(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/good/room.scene")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func edit(t *testing.T, s, old, new string) string {
	t.Helper()
	if strings.Count(s, old) != 1 {
		t.Fatalf("scene lacks %q", old)
	}
	return strings.Replace(s, old, new, 1)
}

func key(k string) string { return `"key": "` + k + `"` }

// writeTriple writes base, ours and theirs into dir and returns their paths.
func writeTriple(t *testing.T, dir, base, ours, theirs string) (string, string, string) {
	t.Helper()
	var names [3]string
	for i, s := range []string{base, ours, theirs} {
		names[i] = filepath.Join(dir, []string{"base", "ours", "theirs"}[i])
		if err := os.WriteFile(names[i], []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return names[0], names[1], names[2]
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func engineTypes(t *testing.T) *world.Types {
	t.Helper()
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	return types
}

// TestMergeClean: edits of different entities merge into ours, canonical,
// with -path before or after the three files (git's driver line puts it
// after).
func TestMergeClean(t *testing.T) {
	base := roomScene(t)
	left, right := edit(t, base, moveChild, movedTo), edit(t, base, doorKey, key("blue"))
	want := edit(t, left, doorKey, key("blue"))
	for _, form := range []func(b, o, th string) []string{
		func(b, o, th string) []string { return []string{"-merge", b, o, th} },
		func(b, o, th string) []string { return []string{"-merge", b, o, th, "-path", "room.scene"} },
		func(b, o, th string) []string { return []string{"-merge", "-path", "room.scene", b, o, th} },
	} {
		b, o, th := writeTriple(t, t.TempDir(), base, left, right)
		args := form(b, o, th)
		if code, out := scenefmt(t, args...); code != 0 || out != "" {
			t.Fatalf("%v: exit %d:\n%s", args, code, out)
		}
		if got := readFile(t, o); got != want {
			t.Fatalf("%v: merged\n%s\nwant\n%s", args, got, want)
		}
		if code, out := scenefmt(t, "-check", o); code != 0 {
			t.Fatalf("merge not canonical: %s", out)
		}
	}
}

// TestMergeAddAdd: with no common ancestor git passes an empty base; two
// additions of the file with different entities merge.
func TestMergeAddAdd(t *testing.T) {
	room := roomScene(t)
	i := strings.Index(room, "    {\n      \"id\": \"605d")
	first := room[:i-2] + "\n  ]\n}\n"
	second := room[:strings.Index(room, "    {")] + room[i:]
	b, o, th := writeTriple(t, t.TempDir(), "", first, second)
	if code, out := scenefmt(t, "-merge", b, o, th); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := readFile(t, o); got != room {
		t.Fatalf("merged\n%s", got)
	}
}

// TestMergeConflict: the same field set differently on both sides fails
// with a typed conflict list, keeps ours byte for byte, and writes the
// editor's conflict file when -path names the file.
func TestMergeConflict(t *testing.T) {
	base := roomScene(t)
	ours, theirs := edit(t, base, doorKey, key("blue")), edit(t, base, doorKey, key("green"))
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("levels", 0o700); err != nil {
		t.Fatal(err)
	}
	b, o, th := writeTriple(t, dir, base, ours, theirs)
	code, out := scenefmt(t, "-merge", b, o, th, "-path", "levels/room.scene")
	wantLine := `levels/room.scene: conflict /entities/605d5733-5305-8f06-ac0d-941349190ef3/components/game.door/key: different values (base "red", ours "blue", theirs "green")`
	if code != 1 || !strings.Contains(out, wantLine) || !strings.Contains(out, "levels/room.scene: 1 structural conflicts, ours kept") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := readFile(t, o); got != ours {
		t.Fatalf("ours changed:\n%s", got)
	}
	side := readFile(t, "levels/room.scene"+merge.GitSidecarSuffix)
	c, err := merge.OpenGitConflict(engineTypes(t), "levels/room.scene", []byte(ours), []byte(side))
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Resolve([]byte(ours), []byte(side), map[string]merge.Side{"/entities/605d5733-5305-8f06-ac0d-941349190ef3/components/game.door/key": merge.Theirs})
	if err != nil || string(r.Data) != theirs {
		t.Fatalf("resolve from the conflict file: %v\n%s", err, r.Data)
	}

	// Without -path: no conflict file, the list names ours.
	b, o, th = writeTriple(t, t.TempDir(), base, ours, theirs)
	if code, out := scenefmt(t, "-merge", b, o, th); code != 1 || !strings.Contains(out, o+": conflict /entities/") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

// TestMergeDropsOldConflictFile: a conflict file of an earlier merge of the
// same path, such as git's own merge of several common ancestors, does not
// outlive the merge that decides.
func TestMergeDropsOldConflictFile(t *testing.T) {
	base := roomScene(t)
	blue, green := edit(t, base, doorKey, key("blue")), edit(t, base, doorKey, key("green"))
	dir := t.TempDir()
	t.Chdir(dir)
	const side = "room.scene" + merge.GitSidecarSuffix
	for _, tc := range []struct {
		theirs string
		code   int
	}{{edit(t, base, moveChild, movedTo), 0}, {"not json", 1}} {
		b, o, th := writeTriple(t, dir, base, blue, green)
		if code, out := scenefmt(t, "-merge", b, o, th, "-path", "room.scene"); code != 1 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		readFile(t, side)
		b, o, th = writeTriple(t, dir, base, blue, tc.theirs)
		if code, out := scenefmt(t, "-merge", b, o, th, "-path", "room.scene"); code != tc.code {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		if _, err := os.Stat(side); err == nil {
			t.Fatalf("exit %d left the old conflict file", tc.code)
		}
	}
}

// TestMergeConflictValues: a deleted entity shows as absent, and a long
// value is cut to one short line on a character boundary.
func TestMergeConflictValues(t *testing.T) {
	base := roomScene(t)
	long := strings.Repeat("é", 40)
	i := strings.Index(base, "    {\n      \"id\": \"605d")
	deleted := base[:i-2] + "\n  ]\n}\n"
	b, o, th := writeTriple(t, t.TempDir(), base, deleted, edit(t, base, doorKey, key(long)))
	code, out := scenefmt(t, "-merge", b, o, th)
	if code != 1 || !strings.Contains(out, "delete versus edit") || !strings.Contains(out, "ours absent") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, o, th = writeTriple(t, t.TempDir(), base, edit(t, base, doorKey, key("x"+long)), edit(t, base, doorKey, key(long)))
	code, out = scenefmt(t, "-merge", b, o, th)
	cut := `theirs "` + strings.Repeat("é", 29) + `...)`
	if code != 1 || !strings.Contains(out, cut) {
		t.Fatalf("exit %d, want %q:\n%s", code, cut, out)
	}
}

// TestMergeNoConflictFile: the conflict file needs a canonical ours and a
// place to go; without either the merge still reports the conflict.
func TestMergeNoConflictFile(t *testing.T) {
	base := roomScene(t)
	ours, theirs := edit(t, base, doorKey, key("blue")), edit(t, base, doorKey, key("green"))
	dir := t.TempDir()
	t.Chdir(dir)
	b, o, th := writeTriple(t, dir, base, strings.ReplaceAll(ours, "\n", "\n "), theirs)
	if code, out := scenefmt(t, "-merge", b, o, th, "-path", "room.scene"); code != 1 || !strings.Contains(out, "room.scene: no .conflict.json written: ") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if err := os.WriteFile("file", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b, o, th = writeTriple(t, dir, base, ours, theirs)
	if code, out := scenefmt(t, "-merge", b, o, th, "-path", "file/room.scene"); code != 1 || !strings.Contains(out, "file/room.scene: no .conflict.json written: ") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if _, err := os.Stat("room.scene" + merge.GitSidecarSuffix); err == nil {
		t.Fatal("conflict file written for a non-canonical ours")
	}
}

// TestMergeNotScene: an input that is not a scene (here a file with
// conflict markers, and one that is not JSON) is not merged: ours stays.
func TestMergeNotScene(t *testing.T) {
	base := roomScene(t)
	for _, theirs := range []string{"<<<<<<< ours\n", "not json"} {
		b, o, th := writeTriple(t, t.TempDir(), base, base, theirs)
		code, out := scenefmt(t, "-merge", b, o, th)
		if code != 1 || !strings.Contains(out, ": not merged, ours kept: ") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		if readFile(t, o) != base {
			t.Fatal("ours changed")
		}
	}
}

func TestMergeUsage(t *testing.T) {
	dir := t.TempDir()
	b, o, th := writeTriple(t, dir, "", "", "")
	for _, args := range [][]string{
		{"-merge", b, o},
		{"-merge", b, o, th, "extra"},
		{"-merge", b, o, th, "-bogus"},
		{"-merge", "-check", b, o, th},
		{"-merge", "-w", b, o, th},
		{"-merge", b, o, filepath.Join(dir, "missing")},
	} {
		if code, out := scenefmt(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2:\n%s", args, code, out)
		}
	}
}

// TestMergeWriteFails: a merge that cannot be written over ours is an
// I/O error.
func TestMergeWriteFails(t *testing.T) {
	base := roomScene(t)
	dir := t.TempDir()
	b, o, th := writeTriple(t, dir, base, edit(t, base, moveChild, movedTo), edit(t, base, doorKey, key("blue")))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if f, err := os.CreateTemp(dir, "probe"); err == nil {
		f.Close()
		t.Skip("directory still writable (running as root?)")
	}
	if code, out := scenefmt(t, "-merge", b, o, th); code != 2 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

// TestGitMergeDriver runs real git merges through a freshly built scenefmt
// configured as the merge driver, as docs/guides/scene-merge.md installs it.
func TestGitMergeDriver(t *testing.T) {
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
	base := roomScene(t)
	const file = "levels/room.scene"

	// repo commits base on main, left on branch left and right on branch
	// right, checks right out and merges left into it from levels/.
	repo := func(left, right string) (dir string, out string, err error) {
		dir = t.TempDir()
		home := t.TempDir()
		// A clean git: no user or system config, untranslated messages.
		env := append(os.Environ(), "HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(home, "gitconfig"),
			"LC_ALL=C", "LANGUAGE=C", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		git := func(args ...string) string {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = env
			b, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, b)
			}
			return string(b)
		}
		write := func(name, s string) {
			t.Helper()
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git("init", "-q", "-b", "main")
		git("config", "commit.gpgsign", "false")
		git("config", "merge.trogon-scene.name", "Trogon structural scene merge")
		git("config", "merge.trogon-scene.driver", "'"+bin+"' -merge %O %A %B -path %P")
		write(".gitattributes", "*.scene merge=trogon-scene\n*.prefab merge=trogon-scene\n")
		write(file, base)
		git("add", ".")
		git("commit", "-q", "-m", "base")
		git("checkout", "-q", "-b", "left")
		write(file, left)
		git("commit", "-q", "-am", "left")
		git("checkout", "-q", "-b", "right", "main")
		write(file, right)
		git("commit", "-q", "-am", "right")
		cmd := exec.Command("git", "merge", "--no-edit", "left")
		cmd.Dir = filepath.Join(dir, "levels")
		cmd.Env = env
		b, err := cmd.CombinedOutput()
		return dir, string(b) + git("status", "--porcelain"), err
	}

	t.Run("different entities", func(t *testing.T) {
		left, right := edit(t, base, moveChild, movedTo), edit(t, base, doorKey, key("blue"))
		dir, out, err := repo(left, right)
		if err != nil {
			t.Fatalf("git merge: %v\n%s", err, out)
		}
		got := readFile(t, filepath.Join(dir, file))
		if !strings.Contains(got, movedTo) || !strings.Contains(got, key("blue")) || got != edit(t, left, doorKey, key("blue")) {
			t.Fatalf("merged scene lacks an edit:\n%s", got)
		}
		if b, err := exec.Command(bin, "-check", filepath.Join(dir, file)).CombinedOutput(); err != nil {
			t.Fatalf("scenefmt -check: %v\n%s", err, b)
		}
		if strings.TrimSpace(out) == "" || strings.Contains(out, "CONFLICT") {
			t.Fatalf("merge output:\n%s", out)
		}
	})

	t.Run("same field", func(t *testing.T) {
		ours := edit(t, base, doorKey, key("green"))
		dir, out, err := repo(edit(t, base, doorKey, key("blue")), ours)
		if err == nil || !strings.Contains(out, "CONFLICT") || !strings.Contains(out, "UU "+file) {
			t.Fatalf("git merge did not report a conflict: %v\n%s", err, out)
		}
		if !strings.Contains(out, file+": conflict /entities/605d5733-5305-8f06-ac0d-941349190ef3/components/game.door/key: different values") {
			t.Fatalf("no typed conflict list:\n%s", out)
		}
		got := readFile(t, filepath.Join(dir, file))
		if got != ours || !json.Valid([]byte(got)) || bytes.Contains([]byte(got), []byte("<<<<<<<")) {
			t.Fatalf("worktree file is not ours:\n%s", got)
		}
		side := readFile(t, filepath.Join(dir, file+merge.GitSidecarSuffix))
		if _, err := merge.OpenGitConflict(engineTypes(t), file, []byte(got), []byte(side)); err != nil {
			t.Fatalf("conflict file: %v", err)
		}
	})
}

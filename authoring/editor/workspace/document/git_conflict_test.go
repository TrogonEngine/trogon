package document

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestGitConflictReview(t *testing.T) {
	a, root, ours := fixture(t)
	d := openRoom(t, a, root, false)
	stage := func(x string) []byte {
		return bytes.Replace(ours, []byte("[1.5, 0, -2.25]"), []byte("["+x+", 0, -2.25]"), 1)
	}
	companion := d.path + merge.GitSidecarSuffix
	write := func(x string) []byte {
		st, _ := world.StoreOf(d.w)
		data, err := merge.MarshalGitSidecar(st.Types(), "room.scene", stage("2"), ours, bytes.Replace(stage(x), []byte("red"), []byte("blue"), 1))
		must(t, err)
		must(t, os.WriteFile(companion, data, 0600))
		return data
	}
	write("3")
	conflict := func(err error, prefix string) *Conflict {
		t.Helper()
		var c *Conflict
		if !errors.As(err, &c) || len(c.Fields) != 1 || !strings.HasPrefix(c.Fields[0].Path, prefix) {
			t.Fatalf("wanted %s, got %v", prefix, err)
		}
		return c
	}
	choose := func(c *Conflict, side merge.Side) error {
		c.Resolution.Choices[c.Fields[0].Path] = side
		return SaveResolved([]*Document{d}, map[*Document]Resolution{d: c.Resolution})
	}
	c := conflict(d.InspectGitConflict(), "/git/")
	conflict(d.Save(), "/git/")
	latest := write("4")
	c = conflict(choose(c, merge.Theirs), "/git/")
	if len(c.Resolution.Choices) != 0 || !bytes.Contains(c.Fields[0].Theirs, []byte("4")) {
		t.Fatal("stale sidecar choice", c)
	}
	must(t, d.Edit("local", move(6)))
	c = conflict(choose(c, merge.Theirs), "/git/")
	c = conflict(choose(c, merge.Theirs), "/editor/")
	if position(d) != 6 || !d.Dirty() {
		t.Fatal("published before resolving local edits")
	}
	original, err := os.ReadFile(d.path)
	must(t, err)
	if !bytes.Equal(original, ours) {
		t.Fatal("changed disk before final choice")
	}
	must(t, choose(c, merge.Ours))
	got, err := os.ReadFile(d.path)
	must(t, err)
	if position(d) != 6 || d.Dirty() || !bytes.Contains(got, []byte("blue")) || !errors.Is(d.Undo(), ErrHistory) {
		t.Fatalf("bad result %s", got)
	}
	if _, err := os.Lstat(companion); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	list, err := filepath.Glob(filepath.Join(filepath.Dir(d.journal.path), "resolved-*", "room.scene.conflict.json"))
	must(t, err)
	if len(list) != 1 {
		t.Fatal(list)
	}
	kept, err := os.ReadFile(list[0])
	must(t, err)
	if !bytes.Equal(kept, latest) {
		t.Fatal("wrong companion archived")
	}
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	if position(d) != 6 || d.Dirty() {
		t.Fatal("reopen")
	}
}

func TestGitConflictGuard(t *testing.T) {
	a, root, orig := fixture(t)
	d := openRoom(t, a, root, false)
	companion := d.path + merge.GitSidecarSuffix
	st, _ := world.StoreOf(d.w)
	change := func(v string) []byte { return bytes.Replace(orig, []byte("red"), []byte(v), 1) }
	data, err := merge.MarshalGitSidecar(st.Types(), "room.scene", change("green"), orig, change("blue"))
	must(t, err)
	must(t, os.WriteFile(companion, data, 0600))
	must(t, os.Mkdir(filepath.Join(root, ".git"), 0700))
	must(t, os.WriteFile(filepath.Join(root, ".git", "MERGE_HEAD"), nil, 0600))
	var c *Conflict
	if !errors.As(d.InspectGitConflict(), &c) {
		t.Fatal("pair unavailable during merge")
	}
	c.Resolution.Choices[c.Fields[0].Path] = merge.Theirs
	save := func() error { return SaveResolved([]*Document{d}, map[*Document]Resolution{d: c.Resolution}) }
	lock := filepath.Join(root, ".git", "index.lock")
	must(t, os.WriteFile(lock, nil, 0600))
	if !errors.Is(save(), checkout.ErrBusy) {
		t.Fatal("ignored index lock")
	}
	must(t, os.Remove(lock))
	must(t, os.WriteFile(d.path, change("yellow"), 0600))
	if !errors.Is(save(), ErrExternal) {
		t.Fatal("stale scene")
	}
	got, err := os.ReadFile(d.path)
	must(t, err)
	if !bytes.Equal(got, change("yellow")) {
		t.Fatal("overwrote concurrent edit")
	}
	must(t, os.WriteFile(d.path, orig, 0600))
	must(t, os.Remove(companion))
	if !errors.Is(save(), ErrExternal) {
		t.Fatal("lost companion")
	}
	if err := os.Symlink(d.path, companion); err != nil {
		t.Skip(err)
	}
	if !errors.Is(d.Save(), ErrExternal) {
		t.Fatal("followed symlink")
	}
}

// TestAbandonedGitConflict: a companion that a merge left behind, valid or
// not, does not refuse saves once Git has one version of the scene again.
func TestAbandonedGitConflict(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	a, root, orig := fixture(t)
	git := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Stdin = root, strings.NewReader(input)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(root, "none"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("", "init", "-q")
	git("", "add", "room.scene")
	d := openRoom(t, a, root, false)
	companion := d.path + merge.GitSidecarSuffix
	st, _ := world.StoreOf(d.w)
	change := func(v string) []byte { return bytes.Replace(orig, []byte("red"), []byte(v), 1) }
	valid, err := merge.MarshalGitSidecar(st.Types(), "room.scene", change("green"), orig, change("blue"))
	must(t, err)
	for i, data := range [][]byte{valid, bytes.Replace(valid, []byte("blue"), []byte("gold"), 1)} {
		must(t, os.WriteFile(companion, data, 0600))
		must(t, d.InspectGitConflict())
		must(t, d.Save()) // without edits
		if _, err := os.Lstat(companion); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("the abandoned file stayed", err)
		}
		must(t, os.WriteFile(companion, data, 0600))
		must(t, d.Edit("move", move(float32(6+i))))
		must(t, d.Save())
		if d.Dirty() {
			t.Fatal("not saved")
		}
		kept, err := filepath.Glob(filepath.Join(filepath.Dir(d.journal.path), "resolved-*", "room.scene.conflict.json"))
		must(t, err)
		if len(kept) != 2*(i+1) {
			t.Fatal("kept", kept)
		}
	}

	// With the scene unmerged in the index the file counts.
	now := snapshot(t, d)
	valid, err = merge.MarshalGitSidecar(st.Types(), "room.scene", bytes.Replace(now, []byte("red"), []byte("green"), 1), now, bytes.Replace(now, []byte("red"), []byte("blue"), 1))
	must(t, err)
	must(t, os.WriteFile(companion, valid, 0600))
	blob := git("", "hash-object", "room.scene", "-w")
	var stages strings.Builder
	fmt.Fprintf(&stages, "0 %s\troom.scene\n", strings.Repeat("0", len(blob)))
	for stage := 1; stage <= 3; stage++ {
		fmt.Fprintf(&stages, "100644 %s %d\troom.scene\n", blob, stage)
	}
	git(stages.String(), "update-index", "--index-info")
	var c *Conflict
	if !errors.As(d.InspectGitConflict(), &c) || !errors.As(d.Save(), &c) {
		t.Fatal("ignored a conflict that Git still has")
	}
}

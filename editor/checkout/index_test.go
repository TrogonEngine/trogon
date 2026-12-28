package checkout

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitIn returns a function that runs git in dir without user settings.
func gitIn(t *testing.T, dir string) func(input string, args ...string) string {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir()
	return func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(input)
		cmd.Env = append(os.Environ(), "HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(home, "gitconfig"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

func TestSettled(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "room.scene")
	if ok, err := Settled(outside); ok || err != nil {
		t.Fatal("outside a repository", ok, err)
	}
	for _, format := range []string{"sha1", "sha256"} {
		for _, version := range []string{"2", "3", "4"} {
			t.Run(format+" v"+version, func(t *testing.T) {
				root := t.TempDir()
				git := gitIn(t, root)
				git("", "init", "-q", "--object-format="+format)
				if err := os.MkdirAll(filepath.Join(root, "levels"), 0o700); err != nil {
					t.Fatal(err)
				}
				names := []string{"a", "levels/hall.scene", "levels/hallway.scene", "levels/room.scene", "levels/room.scene.bak", "z/" + strings.Repeat("long", 40)}
				var index strings.Builder
				blob := git("one", "hash-object", "-w", "--stdin")
				for _, name := range names {
					fmt.Fprintf(&index, "100644 %s 0\t%s\n", blob, name)
				}
				git(index.String(), "update-index", "--index-version", version, "--index-info")
				if version == "3" { // which git writes only for extended flags
					if err := os.WriteFile(filepath.Join(root, "new"), nil, 0o600); err != nil {
						t.Fatal(err)
					}
					git("", "add", "-N", "new")
				}
				settled := func(name string) bool {
					t.Helper()
					ok, err := Settled(filepath.Join(root, name))
					if err != nil {
						t.Fatal(name, err)
					}
					return ok
				}
				for _, name := range names {
					if !settled(name) {
						t.Error("not settled:", name)
					}
				}
				if settled("levels/attic.scene") {
					t.Error("an untracked file is settled")
				}
				room := "levels/room.scene"
				zero := strings.Repeat("0", len(blob))
				git(fmt.Sprintf("0 %s\t%s\n100644 %s 1\t%s\n100644 %s 2\t%s\n100644 %s 3\t%s\n", zero, room, blob, room, blob, room, blob, room), "update-index", "--index-info")
				if settled(room) || !settled("levels/room.scene.bak") {
					t.Error("unmerged path")
				}
				git("", "update-index", "--force-remove", room)
				git("100644 "+blob+" 0\t"+room+"\n", "update-index", "--index-info")
				head := filepath.Join(root, ".git", "MERGE_HEAD")
				if err := os.WriteFile(head, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				if settled(room) {
					t.Error("settled while a merge is under way")
				}
				if err := os.Rename(head, filepath.Join(root, ".git", "index.lock")); err != nil {
					t.Fatal(err)
				}
				if _, err := Settled(filepath.Join(root, room)); !errors.Is(err, ErrBusy) {
					t.Error("read a locked index", err)
				}
			})
		}
	}
	// Bytes that are no index are never settled, and never panic.
	for _, data := range []string{"", "DIRC", "DIRC\x00\x00\x00\x02\x00\x00\x00\x01short", "DIRC\x00\x00\x00\x04\xff\xff\xff\xff" + strings.Repeat("\xff", 200)} {
		if merged, ok := mergedEntry([]byte(data), "a", 20); merged || ok {
			t.Errorf("read %q", data)
		}
	}
}

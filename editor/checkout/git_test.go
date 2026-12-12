package checkout

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckoutLocks(t *testing.T) {
	root := t.TempDir()
	main := filepath.Join(root, "main")
	work := filepath.Join(root, "linked")
	control := filepath.Join(main, ".git", "worktrees", "linked")
	for _, path := range []string{control, filepath.Join(work, "game", "rooms")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(work, ".git")
	for _, target := range []string{control, "../main/.git/worktrees/linked"} {
		if err := os.WriteFile(file, []byte("gitdir: "+target+"\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := Directory(filepath.Join(work, "game", "rooms")); err != nil || got != control {
			t.Fatal(got, err)
		}
	}
	for _, name := range []string{"index.lock", "HEAD.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-apply", "rebase-merge", "sequencer"} {
		lock := filepath.Join(control, name)
		if err := os.Mkdir(lock, 0700); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(Check(work, true), ErrBusy) || Check(main, true) != nil {
			t.Fatal(name)
		}
		if errors.Is(Check(work, false), ErrBusy) != (filepath.Ext(name) == ".lock") {
			t.Fatal("manual", name)
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(main, ".git", "index.lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(Check(main, true), ErrBusy) || Check(work, true) != nil {
		t.Fatal("main lock")
	}
}

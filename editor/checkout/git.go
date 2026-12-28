// Package checkout locates the current worktree's Git control directory
// without running git or reading global configuration.
package checkout

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrBusy = errors.New("Git is updating this checkout, retry after it finishes")

// Directory returns the nearest .git directory, following a linked
// worktree's gitfile relative to the checkout, or "" outside a repository.
func Directory(root string) (string, error) {
	_, control, err := find(root)
	return control, err
}

// find also returns the root of the worktree.
func find(root string) (work, control string, err error) {
	dir, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	for {
		path := filepath.Join(dir, ".git")
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			parent := filepath.Dir(dir)
			if parent == dir {
				return "", "", nil
			}
			dir = parent
			continue
		}
		if err != nil {
			return "", "", err
		}
		if info.IsDir() {
			return dir, path, nil
		}
		if !info.Mode().IsRegular() || info.Size() > 65536 {
			return "", "", fmt.Errorf("invalid Git control file %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", "", err
		}
		target, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), "gitdir: ")
		if !ok || target == "" || strings.ContainsAny(target, "\r\n") {
			return "", "", fmt.Errorf("invalid gitdir in %s", path)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		info, err = os.Stat(target)
		if err != nil {
			return "", "", err
		}
		if !info.IsDir() {
			return "", "", fmt.Errorf("invalid gitdir %s", target)
		}
		return dir, filepath.Clean(target), nil
	}
}

// Check pauses automatic reload throughout a multi-step Git operation.
// Explicit saves can resolve conflicts between steps, but never run
// while Git owns the index or HEAD lock.
func Check(root string, automatic bool) error {
	dir, err := Directory(root)
	if err != nil || dir == "" {
		return err
	}
	files := []string{"index.lock", "HEAD.lock"}
	if automatic {
		files = append(files, "rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer")
	}
	for _, name := range files {
		_, err := os.Lstat(filepath.Join(dir, name))
		if err == nil {
			return ErrBusy
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

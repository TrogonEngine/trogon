package document

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A missing companion is distinct from an empty, invalid one. Refuse
// symlinks, special files and unbounded reads on the editor thread.
func readSidecar(path string) ([]byte, error) {
	return readConflictFile(path, merge.MaxGitSidecarBytes, true)
}

func readConflictFile(path string, limit int64, optional bool) ([]byte, error) {
	info, err := os.Lstat(path)
	if optional && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > limit {
		return nil, fmt.Errorf("%w: invalid conflict input %s", ErrExternal, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(info, now) {
		return nil, ErrExternal
	}
	b, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil || int64(len(b)) != info.Size() {
		return nil, ErrExternal
	}
	return b, nil
}

// retireSidecar moves away a companion that Git no longer waits for: the
// merge was aborted, or committed without this conflict. Such a file must
// not come between the scene and its next save. It returns the companion
// that still counts.
func (d *Document) retireSidecar(sidecar []byte) ([]byte, error) {
	if sidecar == nil {
		return nil, nil
	}
	settled, err := checkout.Settled(d.path)
	if err != nil || !settled {
		return sidecar, err
	}
	return nil, d.archiveSidecar(sidecar)
}

// InspectGitConflict is read-only. It works during a merge or rebase
// between Git operations, even when the scene itself has not changed.
func (d *Document) InspectGitConflict() error {
	if err := checkout.Check(filepath.Dir(d.path), false); err != nil {
		return err
	}
	sidecar, err := readSidecar(d.path + merge.GitSidecarSuffix)
	if err != nil || sidecar == nil {
		return err
	}
	if settled, err := checkout.Settled(d.path); err != nil || settled {
		return err
	}
	disk, err := readConflictFile(d.path, merge.MaxGitSceneBytes, false)
	if err != nil {
		return err
	}
	local, err := d.Snapshot()
	if err != nil {
		return err
	}
	_, _, err = d.resolveGit(local, disk, sidecar, Resolution{})
	return err
}

// Resolve the three Git stages first. A second three-way merge folds in
// unsaved editor changes. The same path can require a different choice in
// each step, so keep their JSON pointers and decisions distinct.
func (d *Document) resolveGit(local, disk, sidecar []byte, r Resolution) ([]byte, *replacement, error) {
	if len(d.pendingMoves) > 0 {
		return nil, nil, ErrPaired
	}
	inputs := [3][32]byte{d.base, sha256.Sum256(local), sha256.Sum256(disk)}
	hash := sha256.Sum256(sidecar)
	if inputs != r.inputs || hash != r.git {
		r = Resolution{inputs: inputs, git: hash, Choices: map[string]merge.Side{}}
	}
	st, _ := world.StoreOf(d.w)
	pair, err := merge.OpenGitConflict(st.Types(), strings.TrimPrefix(d.w.Name(), "edit:"), disk, sidecar)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrExternal, err)
	}
	stage := func(prefix string, mergeStage func(map[string]merge.Side) (merge.Result, error)) ([]byte, error) {
		choices := make(map[string]merge.Side)
		for path, side := range r.Choices {
			if key, ok := strings.CutPrefix(path, prefix); ok {
				choices[key] = side
			}
		}
		result, err := mergeStage(choices)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrExternal, err)
		}
		for i := range result.Conflicts {
			c := &result.Conflicts[i]
			if c.Path == "/" {
				return nil, fmt.Errorf("%w: %s", ErrExternal, c.Reason)
			}
			c.Path = prefix + c.Path
		}
		if len(result.Conflicts) > 0 {
			return nil, &Conflict{d, r, result.Conflicts}
		}
		return result.Data, nil
	}
	data, err := stage("/git", func(choices map[string]merge.Side) (merge.Result, error) {
		return pair.Resolve(disk, sidecar, choices)
	})
	if err != nil {
		return nil, nil, err
	}
	if d.Dirty() {
		data, err = stage("/editor", func(choices map[string]merge.Side) (merge.Result, error) {
			return merge.Scene(st.Types(), d.baseData, local, data, choices)
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return d.prepareExternal(data)
}

func checkSidecar(path string, expected []byte) error {
	current, err := readSidecar(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return fmt.Errorf("%w: %w", ErrExternal, merge.ErrGitConflictChanged)
	}
	return nil
}

// Preserve the exact companion for recovery. Never overwrite a previous
// archive or remove a replacement supplied by a concurrent Git operation.
func (d *Document) archiveSidecar(expected []byte) error {
	name := d.path + merge.GitSidecarSuffix
	if err := checkout.Check(filepath.Dir(name), false); err != nil {
		return err
	}
	if err := checkSidecar(name, expected); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(d.journal.path), "resolved-")
	if err != nil {
		return err
	}
	target := filepath.Join(dir, filepath.Base(name))
	if err := os.Rename(name, target); err != nil {
		return err
	}
	if err := checkSidecar(target, expected); err != nil {
		// Restore a raced companion only if no newer file has appeared.
		return fmt.Errorf("unexpected companion retained at %s: %w", target, errors.Join(err, os.Link(target, name)))
	}
	return nil
}

package browser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"

	"github.com/trogonengine/trogon/content/assets/bake/vfs"
)

// Moved is a file that got another path.
type Moved struct{ From, To string }

// Back lists the moves that undo done.
func Back(done []Moved) []Moved {
	var out []Moved
	for _, m := range slices.Backward(done) {
		out = append(out, Moved{m.To, m.From})
	}
	return out
}

// ReadFile reads a file of the project, but no link and no hidden file.
func ReadFile(root *os.Root, name string, limit int64) ([]byte, error) {
	if !valid(name) {
		return nil, fs.ErrInvalid
	}
	return read(root, name, limit)
}

// ErrPartly says that a failed [MoveAll] could not put every file back.
var ErrPartly = errors.New("some files have moved")

// MoveAll moves all files or none. Each one goes with its sidecar, and the
// paths to it are corrected, as [ConfirmMove] does. keep reports a file that
// must not change now, such as one with unsaved edits, and may be nil. step
// is called before each file and may be nil too.
//
// One file after the other moves, so that files which name each other end up
// with the right paths. After a failure those that moved go back.
func MoveAll(ctx context.Context, root *os.Root, moves []Moved, keep func(string) bool, step func(int)) error {
	return new(inspector).moveAll(ctx, root, moves, keep, step)
}

func (c *inspector) moveAll(ctx context.Context, root *os.Root, moves []Moved, keep func(string) bool, step func(int)) error {
	if err := checkMoves(root, moves); err != nil {
		return err
	}
	// While they move one by one, a screen and its picture can be apart.
	index, err := c.inspect(ctx, root)
	if err != nil {
		return err
	}
	for _, links := range index.Direct {
		if err := apart(links, moves); err != nil {
			return err
		}
	}
	for i, m := range moves {
		err := ctx.Err()
		if err == nil {
			if step != nil {
				step(i)
			}
			err = c.moveOne(ctx, root, m, keep)
		}
		if err == nil {
			continue
		}
		for _, b := range Back(moves[:i]) {
			if back := c.moveOne(context.WithoutCancel(ctx), root, b, nil); back != nil {
				err = errors.Join(err, ErrPartly, fmt.Errorf("%s stayed there: %w", b.From, back))
			}
		}
		return err
	}
	return nil
}

// checkMoves finds what can be known before the first file moves.
func checkMoves(root *os.Root, moves []Moved) error {
	from, to := map[string]bool{}, map[string]bool{}
	for _, m := range moves {
		if !valid(m.From) || !valid(m.To) {
			return fmt.Errorf("%s cannot move there: %w", path.Base(m.From), fs.ErrInvalid)
		}
		if key := vfs.FoldKey(m.To); from[m.From] || to[key] {
			return fmt.Errorf("two of the files are named %s", path.Base(m.To))
		}
		from[m.From], to[vfs.FoldKey(m.To)] = true, true
		if a := assetRoot(m.From); a != assetRoot(m.To) {
			if a == "assets" {
				return fmt.Errorf("%s has to stay in assets/, where the scenes find it", path.Base(m.From))
			}
			return fmt.Errorf("%s cannot move into assets/. Import it there instead", path.Base(m.From))
		}
		for _, name := range []string{m.From, path.Dir(m.To)} {
			info, err := root.Lstat(name)
			if err != nil {
				return err
			}
			// Lstat, so that no link leads out of the project.
			if name == m.From && !info.Mode().IsRegular() || name != m.From && !info.IsDir() {
				return fmt.Errorf("%s is a link, or no file or folder of the project", name)
			}
		}
		if err := checkDestination(root, m.From, m.To); errors.Is(err, fs.ErrExist) {
			return taken(m.To)
		} else if err != nil {
			return err
		}
	}
	return nil
}

func taken(name string) error {
	if dir := path.Dir(name); dir != "." {
		return fmt.Errorf("%s/ has a file named %s already", dir, path.Base(name))
	}
	return fmt.Errorf("the project folder has a file named %s already", path.Base(name))
}

func (c *inspector) moveOne(ctx context.Context, root *os.Root, m Moved, keep func(string) bool) error {
	w, err := planMove(ctx, root, c, m.From, m.To)
	if err != nil {
		return fmt.Errorf("%s: %w", path.Base(m.From), err)
	}
	if keep != nil {
		for _, name := range append(slices.Clone(w.Rewrites), m.From) {
			if keep(name) {
				return fmt.Errorf("close %s before moving %s", name, path.Base(m.From))
			}
		}
	}
	if err := w.commit(ctx, root); err != nil {
		return fmt.Errorf("%s: %w", path.Base(m.From), err)
	}
	return nil
}

// UsedError says that a file cannot go because another one uses it.
type UsedError struct{ Path, By string }

func (e *UsedError) Error() string { return e.Path + " is used by " + e.By }

// TrashAll moves all files to the trash or none. They may use each other, but
// nothing else may use them.
func TrashAll(ctx context.Context, root *os.Root, items []Item, step func(int)) ([]Trashed, error) {
	var done []Trashed
	undo := func(err error) ([]Trashed, error) {
		left, back := RestoreAll(root, done)
		if back != nil {
			err = errors.Join(err, fmt.Errorf("%d files are still in the trash: %w", len(left), back))
		}
		return nil, err
	}
	left := slices.Clone(items)
	var c inspector
	for len(left) > 0 {
		// A file goes after the ones that use it.
		index, err := c.inspect(ctx, root)
		if err == nil {
			err = index.Complete()
		}
		if err != nil {
			return undo(err)
		}
		var used []Item
		for _, it := range left {
			if len(index.Consumers[it.Path]) > 0 {
				used = append(used, it)
				continue
			}
			if step != nil {
				step(len(done))
			}
			t, err := Trash(ctx, root, it, index)
			if err != nil {
				return undo(fmt.Errorf("%s: %w", path.Base(it.Path), err))
			}
			done = append(done, t)
		}
		if len(used) == len(left) {
			return undo(&UsedError{used[0].Path, index.Consumers[used[0].Path][0].From})
		}
		left = used
	}
	return done, nil
}

// RestoreAll brings the files of one [TrashAll] back. When a name is taken by
// now, nothing comes back. It returns those that are still in the trash.
func RestoreAll(root *os.Root, files []Trashed) ([]Trashed, error) {
	for _, t := range files {
		if err := checkDestination(root, "", t.Item.Path); errors.Is(err, fs.ErrExist) {
			return files, taken(t.Item.Path)
		} else if err != nil {
			return files, err
		}
	}
	for i, t := range slices.Backward(files) {
		if _, err := Restore(root, t); err != nil {
			return files[:i+1], fmt.Errorf("%s: %w", path.Base(t.Item.Path), err)
		}
	}
	return nil, nil
}

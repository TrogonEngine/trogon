package studioext

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RebuildOnChange waits for a stable edit in the linked local Go modules,
// then builds once. A second save during compilation requires a new review.
func RebuildOnChange(ctx context.Context, cache string, sources []Source, log io.Writer) (Installation, error) {
	if err := Check(sources); err != nil {
		return Installation{}, err
	}
	start, err := inputs(ctx, sources)
	if err != nil {
		return Installation{}, err
	}
	edited, err := waitForEdit(ctx, sources, start, time.Second)
	if err != nil {
		return Installation{}, err
	}
	build, err := Install(ctx, cache, sources, log)
	if err != nil {
		return Installation{}, err
	}
	after, err := inputs(ctx, sources)
	if err != nil {
		return Installation{}, err
	}
	if after != edited {
		return Installation{}, errors.New("plugin sources changed during compilation, rebuild before reopening")
	}
	return build, nil
}

type inputStamp [sha256.Size]byte

func waitForEdit(ctx context.Context, sources []Source, start inputStamp, interval time.Duration) (inputStamp, error) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	last := start
	for {
		select {
		case <-ctx.Done():
			return inputStamp{}, ctx.Err()
		case <-tick.C:
			next, err := inputs(ctx, sources)
			if err != nil {
				return inputStamp{}, err
			}
			if next != start && next == last {
				return next, nil
			}
			last = next
		}
	}
}

// Hash file names and contents in lexical order. Editors frequently rename
// files over the originals, and modification times alone can miss a save.
func inputs(ctx context.Context, sources []Source) (inputStamp, error) {
	h := sha256.New()
	var local bool
	for _, src := range sources {
		if src.Dir == "" {
			continue
		}
		local = true
		fmt.Fprintf(h, "%q\n", src.Module)
		root, err := os.OpenRoot(src.Dir)
		if err != nil {
			return inputStamp{}, err
		}
		err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			base := d.Name()
			if name != "." && (strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") || base == "testdata") {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || strings.HasSuffix(base, "_test.go") {
				return nil
			}
			switch filepath.Ext(base) {
			case ".go", ".s", ".h", ".c", ".syso":
			default:
				if name != "go.mod" && name != "go.sum" {
					return nil
				}
			}
			f, err := root.Open(name)
			if err != nil {
				return err
			}
			defer f.Close()
			digest := sha256.New()
			if _, err := io.Copy(digest, f); err != nil {
				return err
			}
			fmt.Fprintf(h, "%q %x\n", name, digest.Sum(nil))
			return nil
		})
		root.Close()
		if err != nil {
			return inputStamp{}, err
		}
	}
	if !local {
		return inputStamp{}, errors.New("link a local plugin first")
	}
	return inputStamp(h.Sum(nil)), nil
}

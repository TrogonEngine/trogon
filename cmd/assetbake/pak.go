package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/trogonengine/assets/bake"
	"github.com/trogonengine/assets/pak"
)

// bakePak bakes a project's asset tree and writes its release pack:
//
//	assetbake pak -root assets -out game.pak [-cache .engine/bake]
//
// The cache makes a re-bake incremental (only sources whose dependency
// graph changed are baked again); without -cache a fresh temporary cache
// is used. Any problem in the tree or warning from an importer fails the
// command, so a pak never ships half-right. The pak is written through a
// temporary file and renamed, then opened and verified.
func bakePak(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("assetbake pak", flag.ContinueOnError)
	root := fs.String("root", "", "asset source directory")
	dst := fs.String("out", "", "pak file to write")
	cache := fs.String("cache", "", "bake cache directory (default: a temporary one)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || *dst == "" || fs.NArg() != 0 {
		return errors.New("usage: assetbake pak -root DIR -out FILE [-cache DIR]")
	}
	dir := *cache
	if dir == "" {
		tmp, err := os.MkdirTemp("", "assetbake-pak-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	}
	var warnings bytes.Buffer
	b, err := bake.Open(bake.Config{Root: *root, CacheDir: dir, Log: slog.New(slog.NewTextHandler(&warnings, nil))})
	if err != nil {
		return err
	}
	defer b.Close()
	if p := b.Problems(); len(p) > 0 {
		return fmt.Errorf("asset tree problems: %v", p)
	}
	tmp, err := os.CreateTemp(filepath.Dir(*dst), "."+filepath.Base(*dst)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	objects, err := b.Objects(context.Background())
	if err != nil {
		tmp.Close()
		return err
	}
	entries := make([]pak.Entry, len(objects))
	for i, o := range objects {
		entries[i] = pak.Entry{GUID: o.GUID, Data: o.Data}
	}
	if err := pak.Write(tmp, entries); err != nil {
		tmp.Close()
		return err
	}
	if warnings.Len() > 0 {
		tmp.Close()
		return errors.New("bake warnings:\n" + warnings.String())
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	st, err := tmp.Stat()
	if err != nil {
		tmp.Close()
		return err
	}
	r, err := pak.Open(tmp, st.Size(), pak.DefaultLimits())
	if err == nil {
		err = r.Verify()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("written pak does not verify: %w", err)
	}
	if err := os.Rename(tmp.Name(), *dst); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: %d entries, %d bytes\n", *dst, r.Len(), st.Size())
	return nil
}

package studioupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"strings"

	"golang.org/x/mod/semver"
	"golang.org/x/mod/sumdb/dirhash"
)

const MaxLiveSize = 64 << 10

type source struct {
	files map[string][32]byte
	live  []byte
}

// Compare the actual module contents, never a release title, label or diff
// supplied by a project. If we cannot prove it is data-only, use a handoff.
func LiveDelta(ctx context.Context, cache, current, tag string) ([]byte, error) {
	if !eligible(current, tag) || semver.Canonical(current) != current {
		return nil, nil
	}
	dir, err := os.MkdirTemp(cache, ".compare-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	next, err := readModule(ctx, dir, tag)
	if err != nil || next.live == nil {
		return nil, err
	}
	prev, err := readModule(ctx, dir, current)
	if err != nil {
		return nil, err
	}
	return liveOnly(prev, next), nil
}

func liveOnly(prev, next source) []byte {
	if !maps.Equal(prev.files, next.files) || bytes.Equal(prev.live, next.live) {
		return nil
	}
	return next.live
}

func readModule(ctx context.Context, dir, tag string) (source, error) {
	var mod struct{ Zip, Sum, Version, Path string }
	out, err := goCommand(ctx, dir, "mod", "download", "-json", module+"@"+tag).Output()
	if err != nil {
		return source{}, err
	}
	if err = json.Unmarshal(out, &mod); err != nil {
		return source{}, err
	}
	if mod.Path != module || mod.Version != tag || mod.Sum == "" {
		return source{}, errors.New("unexpected Studio module")
	}
	sum, err := dirhash.HashZip(mod.Zip, dirhash.Hash1)
	if err != nil || sum != mod.Sum {
		return source{}, errors.New("Studio module checksum mismatch")
	}
	z, err := zip.OpenReader(mod.Zip)
	if err != nil {
		return source{}, err
	}
	defer z.Close()
	return inspect(&z.Reader, module+"@"+tag+"/")
}

func inspect(z *zip.Reader, prefix string) (source, error) {
	s := source{files: make(map[string][32]byte)}
	for _, file := range z.File {
		name, ok := strings.CutPrefix(file.Name, prefix)
		if !ok {
			return source{}, fmt.Errorf("unexpected module entry %q", file.Name)
		}
		switch name {
		case "VERSION", "CHANGELOG.md", "authoring/editor/CHANGELOG.md":
			continue
		case "authoring/editor/studio/live.json":
			if file.UncompressedSize64 > MaxLiveSize {
				return source{}, errors.New("oversized Studio settings")
			}
			data, err := fs.ReadFile(z, file.Name)
			if err != nil {
				return source{}, err
			}
			s.live = data
		default:
			f, err := file.Open()
			if err != nil {
				return source{}, err
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			if err = errors.Join(err, f.Close()); err != nil {
				return source{}, err
			}
			s.files[name] = [32]byte(h.Sum(nil))
		}
	}
	return s, nil
}

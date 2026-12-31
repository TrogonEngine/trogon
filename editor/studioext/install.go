package studioext

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
)

// Installation is a completed local Studio build, independent of any
// project. ID covers both the source list and the executable.
type Installation struct {
	ID      string
	Sources []Source
	Built   time.Time
}

const manifest = "extensions.json"

func executable() string {
	if runtime.GOOS == "windows" {
		return "studio.exe"
	}
	return "studio"
}

func digest(path string, data []byte) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	h.Write(data)
	h.Write([]byte{0})
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Install publishes a complete build at once. Failed builds leave every
// existing executable and its manifest intact.
func Install(ctx context.Context, cache string, sources []Source, log io.Writer) (Installation, error) {
	if !filepath.IsAbs(cache) {
		return Installation{}, errors.New("choose an absolute Studio extension cache")
	}
	if err := ctx.Err(); err != nil {
		return Installation{}, err
	}
	data, err := json.Marshal(sources)
	if err != nil {
		return Installation{}, err
	}
	if len(data) > 1<<20 {
		return Installation{}, errors.New("extension list too large")
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return Installation{}, err
	}
	dir, err := os.MkdirTemp(cache, ".building-")
	if err != nil {
		return Installation{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, executable())
	if err := Build(ctx, path, sources, log); err != nil {
		return Installation{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, manifest), data, 0600); err != nil {
		return Installation{}, err
	}
	id, err := digest(path, data)
	if err != nil {
		return Installation{}, err
	}
	if err := ctx.Err(); err != nil {
		return Installation{}, err
	}
	if err := os.Rename(dir, filepath.Join(cache, id)); err != nil {
		// Identical output may already have been staged by another window.
		old, readErr := readBuild(cache, id)
		if readErr != nil {
			return Installation{}, err
		}
		if _, verifyErr := old.Executable(cache); verifyErr != nil {
			return Installation{}, verifyErr
		}
		return old, nil
	}
	return readBuild(cache, id)
}

func validID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == id
}

func readBuild(cache, id string) (Installation, error) {
	if !validID(id) || !filepath.IsAbs(cache) {
		return Installation{}, errors.New("invalid Studio build location")
	}
	dir := filepath.Join(cache, id)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return Installation{}, errors.New("missing Studio build folder")
	}
	var build Installation
	for _, name := range []string{manifest, executable()} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return Installation{}, fmt.Errorf("missing regular file %s", name)
		}
		if name == manifest {
			if info.Size() > 1<<20 {
				return Installation{}, errors.New("extension list too large")
			}
			build.Built = info.ModTime()
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, manifest))
	if err != nil {
		return Installation{}, err
	}
	if err := json.Unmarshal(data, &build.Sources); err != nil {
		return Installation{}, err
	}
	if err := Check(build.Sources); err != nil {
		return Installation{}, err
	}
	build.ID = id
	return build, nil
}

// Installed reads only the local manifests. Running an executable requires a
// separate selection and verification. Keep valid builds visible on error.
func Installed(cache string) ([]Installation, error) {
	entries, err := os.ReadDir(cache)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var builds []Installation
	var problems []error
	for _, entry := range entries {
		if !entry.IsDir() || !validID(entry.Name()) {
			continue
		}
		build, err := readBuild(cache, entry.Name())
		if err != nil {
			problems = append(problems, fmt.Errorf("Studio build %.10s: %w", entry.Name(), err))
			continue
		}
		builds = append(builds, build)
	}
	slices.SortFunc(builds, func(a, b Installation) int {
		return cmp.Or(b.Built.Compare(a.Built), cmp.Compare(a.ID, b.ID))
	})
	return builds, errors.Join(problems...)
}

// Executable rechecks the selected source list and bytes just before handoff.
// A digest detects changes since staging. It cannot establish trust in code.
func (b Installation) Executable(cache string) (string, error) {
	found, err := readBuild(cache, b.ID)
	if err != nil {
		return "", err
	}
	if !slices.Equal(found.Sources, b.Sources) {
		return "", errors.New("extension list changed since review")
	}
	path := filepath.Join(cache, b.ID, executable())
	data, err := json.Marshal(found.Sources)
	if err != nil {
		return "", err
	}
	id, err := digest(path, data)
	if err != nil {
		return "", err
	}
	if id != b.ID {
		return "", errors.New("Studio build changed since installation")
	}
	return path, nil
}

// Remove deletes only a reviewed, inactive build and its manifest. Leave
// modified builds, source folders and unrelated files alone.
func (b Installation) Remove(cache string) error {
	path, err := b.Executable(cache)
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	running, err := os.Stat(self)
	if err != nil {
		return err
	}
	target, err := os.Stat(path)
	if err != nil {
		return err
	}
	if os.SameFile(running, target) {
		return errors.New("switch to another build before deleting the running one")
	}
	dir := filepath.Dir(path)
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) != 2 {
		return errors.New("build folder has other files, leaving it unchanged")
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, manifest)); err != nil {
		return err
	}
	return os.Remove(dir)
}

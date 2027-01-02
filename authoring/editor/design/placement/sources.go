package placement

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)

const maxSource = 1 << 20

// SourceFile is relative to the project's tools/placements directory.
func SourceFile(name string) string { return path.Join(name, "main.go") }

// Build a snapshot so that checking a preview compares exactly the source
// that was compiled, including any added or removed helper files.
type sources map[string][]byte

func readSources(files fs.FS, name string) (sources, error) {
	if !tool.ValidName(name) {
		return nil, errors.New("invalid placement tool name")
	}
	info, err := fs.Lstat(files, name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s must be a tool directory", name)
	}
	entries, err := fs.ReadDir(files, name)
	if err != nil {
		return nil, err
	}
	src := sources{}
	left := maxSource
	for _, entry := range entries {
		file := entry.Name()
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") || strings.HasPrefix(file, "_") || strings.HasPrefix(file, ".") {
			continue
		}
		if len(src) >= 32 {
			return nil, errors.New("a placement tool may use up to 32 Go files")
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("%s must be a regular Go file", file)
		}
		f, err := files.Open(path.Join(name, file))
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(left+1)))
		f.Close()
		if err != nil {
			return nil, err
		}
		left -= len(data)
		if left < 0 {
			return nil, errors.New("placement sources exceed 1 MiB")
		}
		src[file] = data
	}
	if _, ok := src["main.go"]; !ok {
		return nil, fmt.Errorf("missing %s", SourceFile(name))
	}
	return src, nil
}

func (s sources) check(files fs.FS, name string) error {
	now, err := readSources(files, name)
	if err != nil {
		return err
	}
	if !maps.EqualFunc(s, now, bytes.Equal) {
		return fmt.Errorf("%s changed. Preview it again", name)
	}
	return nil
}

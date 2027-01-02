package livego

import (
	"context"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

// Include each local package reached by the selected rule once. Files of a
// package selected by build constraints on another target don't invalidate it.
// The preview owns shared packages, including any state used by main.
func helperInputs(ctx context.Context, sum hash.Hash, graph gotool.Packages, roots []string, dir string) (gotool.EmbedIndex, error) {
	var host map[string]bool
	if path := os.Getenv("TROGON_LIVE_HOST_PACKAGES"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &host); err != nil {
			return nil, err
		}
	}
	dirs := gotool.EmbedIndex{}
	var files []string
	var missing []string
	graph.Walk(roots, func(p *gotool.Package) bool {
		if p.Dir == "" {
			missing = append(missing, p.ImportPath)
			return false
		}
		if host[p.Dir] {
			return false
		}
		if p.Local() {
			dirs[p.Dir] = p.Embeds()
			for _, names := range [][]string{p.GoFiles, p.CgoFiles, p.SFiles, p.InvalidGoFiles, p.EmbedFiles} {
				for _, name := range names {
					files = append(files, filepath.Join(p.Dir, name))
				}
			}
		}
		return true
	})
	if len(missing) != 0 {
		// Keep accepted helper watches and follow the newly edited graph
		// as well, even before the first source of an import exists.
		inputs := gotool.ResolveMissing(ctx, dir, missing)
		for path := range dirs {
			inputs.Packages[path] = true
		}
		return nil, &gotool.Unresolved{Err: fmt.Errorf("livego: cannot resolve imported package %q", missing[0]), Inputs: inputs}
	}
	slices.Sort(files)
	for _, file := range slices.Compact(files) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := hashInput(ctx, sum, file); err != nil {
			return nil, err
		}
	}
	return dirs, nil
}

// Stream large embedded assets, allowing a newer save to cancel this pass.
func hashInput(ctx context.Context, sum hash.Hash, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	fmt.Fprintf(sum, "%s\x00%d\x00", path, info.Size())
	for left := info.Size(); left > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(sum, f, min(left, 1<<20))
		if err != nil {
			return err
		}
		left -= n
	}
	return nil
}

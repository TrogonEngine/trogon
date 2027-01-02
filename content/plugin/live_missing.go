package plugin

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

type inputStamp struct {
	modified time.Time
	size     int64
}

// No recursive walks. This fallback is active only while an import cannot
// be resolved, when a native watch may have no directory to attach to.
func missingSnapshot(inputs gotool.LocalInputs) map[string]inputStamp {
	files := map[string]inputStamp{}
	record := func(name string) {
		if info, err := os.Stat(name); err == nil && info.Mode().IsRegular() {
			files[name] = inputStamp{info.ModTime(), info.Size()}
		}
	}
	for name := range inputs.Files {
		record(name)
	}
	for dir := range inputs.Packages {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if liveSource(entry.Name()) {
				record(filepath.Join(dir, entry.Name()))
			}
		}
	}
	return files
}

func (l *Live) waitMissing(ctx context.Context, inputs gotool.LocalInputs, before map[string]inputStamp) bool {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-l.changed:
			return true
		case <-ticker.C:
			if !maps.Equal(before, missingSnapshot(inputs)) {
				return true
			}
		}
	}
}

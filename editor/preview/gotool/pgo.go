// Package gotool shares Go build settings between Play and export.
package gotool

import (
	"fmt"
	"os"
	"path/filepath"
)

// PGO resolves the profile before the build changes working directory.
// Leave Go's default.pgo discovery intact unless the user selected a file.
func PGO(profile string) (string, error) {
	if profile == "" {
		return "", nil
	}
	path, err := filepath.Abs(profile)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("PGO: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", fmt.Errorf("PGO: expected a nonempty CPU profile at %q", path)
	}
	return "-pgo=" + path, nil
}

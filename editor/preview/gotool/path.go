package gotool

import (
	"os"
	"path/filepath"
)

// Path selects the same Go wrapper for Studio builds and their workers.
// Resolve it before commands change to the project's working directory.
func Path() string {
	path := os.Getenv("TROGON_GO")
	if path == "" {
		return "go"
	}
	if filepath.Dir(path) != "." || filepath.Base(path) != path {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
	}
	return path
}

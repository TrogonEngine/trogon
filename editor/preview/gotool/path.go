package gotool

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Only trust the wrapper shipped next to the compiler that built Studio.
// Never discover executables in a game directory or its parent folders.
func compilerWrapper(version, root string) string {
	if strings.Contains(version, "-trogon") && filepath.IsAbs(root) {
		if path, err := exec.LookPath(filepath.Join(root, "trogon", "go")); err == nil {
			return path
		}
	}
	return "go"
}

// Path selects the same Go wrapper for Studio builds and their workers.
// Resolve it before commands change to the project's working directory.
func Path() string {
	path, explicit := os.LookupEnv("TROGON_GO")
	if !explicit {
		return compilerWrapper(runtime.Version(), runtime.GOROOT())
	}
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

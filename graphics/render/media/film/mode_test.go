package film

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/trogonengine/trogon/graphics/render"
)

// TestOutputMode checks that other users can read a new frame and its
// receipt, and that rendering a frame again keeps the modes they have.
func TestOutputMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	name := filepath.Join(t.TempDir(), "00000000.exr")
	frame := &render.ReferenceFrame{Width: 1, Height: 1, Pixels: make([]render.ReferencePixel, 1)}
	write := func(want os.FileMode) {
		t.Helper()
		if err := publish(name, frame, receipt{}, false, frameHeader{}); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{name, name + ".json"} {
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s: mode %#o, want %#o", filepath.Base(file), got, want)
			}
		}
	}
	write(0o644)
	for _, file := range []string{name, name + ".json"} {
		if err := os.Chmod(file, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	write(0o640)
}

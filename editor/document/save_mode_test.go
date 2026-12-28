package document

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSaveKeepsModeAndLink: a project may belong to a team, and a scene may be
// a link to a shared one.
func TestSaveKeepsModeAndLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes, and links need a privilege")
	}
	a, root, _ := fixture(t)
	path := filepath.Join(root, "room.scene")
	shared := filepath.Join(t.TempDir(), "shared.scene")
	must(t, os.Rename(path, shared))
	must(t, os.Chmod(shared, 0o664))
	must(t, os.Symlink(shared, path))
	d := openRoom(t, a, root, false)
	must(t, d.Edit("drag", move(7)))
	must(t, d.Save())
	link, err := os.Lstat(path)
	must(t, err)
	info, err := os.Stat(shared)
	must(t, err)
	data, err := os.ReadFile(shared)
	must(t, err)
	if link.Mode()&os.ModeSymlink == 0 || info.Mode() != 0o664 || !strings.Contains(string(data), "7") {
		t.Fatalf("link %v, shared file %v:\n%s", link.Mode(), info.Mode(), data)
	}
	must(t, d.Edit("again", move(8)))
	must(t, d.Save())
}

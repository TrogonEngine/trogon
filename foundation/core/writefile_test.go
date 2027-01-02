package core_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestWriteProjectFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes, and links need a privilege")
	}
	dir := t.TempDir()
	mode := func(name string) os.FileMode {
		t.Helper()
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode()
	}
	write := func(name string) {
		t.Helper()
		if err := core.WriteProjectFile(name, []byte("new"), nil); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(name); err != nil || string(b) != "new" {
			t.Fatalf("%s holds %q, %v", name, b, err)
		}
	}

	// A new file gets the mode any program would give it here.
	plain, fresh := filepath.Join(dir, "plain"), filepath.Join(dir, "fresh")
	if err := os.WriteFile(plain, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	write(fresh)
	if got, want := mode(fresh), mode(plain); got != want {
		t.Errorf("new file %v, want %v", got, want)
	}

	// One that is there keeps its own, whatever the umask.
	for _, perm := range []os.FileMode{0, 0o664, 0o600, 0o755} {
		if err := os.Chmod(plain, perm); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteProjectFile(plain, []byte("new"), nil); err != nil {
			t.Fatal(err)
		}
		if got := mode(plain); got != perm {
			t.Errorf("mode %v, want %v", got, perm)
		}
	}

	// A link stays one, and the file it names gets the contents.
	shared := filepath.Join(t.TempDir(), "shared")
	if err := os.WriteFile(shared, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o664); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(shared, link); err != nil {
		t.Fatal(err)
	}
	write(link)
	if mode(link)&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if b, _ := os.ReadFile(shared); string(b) != "new" || mode(shared) != 0o664 {
		t.Errorf("the shared file holds %q, mode %v", b, mode(shared))
	}
	lost := filepath.Join(dir, "lost")
	if err := os.Symlink(filepath.Join(dir, "none"), lost); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteProjectFile(lost, nil, nil); !errors.Is(err, os.ErrNotExist) || mode(lost)&os.ModeSymlink == 0 {
		t.Errorf("a link to nothing: %v", err)
	}

	// A refused write leaves nothing behind.
	refused := errors.New("refused")
	if err := core.WriteProjectFile(plain, []byte("bad"), func() error { return refused }); err != refused {
		t.Errorf("check: %v", err)
	}
	if b, _ := os.ReadFile(plain); string(b) != "new" {
		t.Errorf("refused, but holds %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}

	// Saves and journals stay private.
	private := filepath.Join(dir, "private")
	if err := core.WriteFileAtomic(private, nil); err != nil || mode(private) != 0o600 {
		t.Errorf("private file %v, %v", mode(private), err)
	}
}

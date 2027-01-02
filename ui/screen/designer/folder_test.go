package designer

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFolder(t *testing.T) {
	top := t.TempDir()
	dir := filepath.Join(top, "ui")
	put := func(name, text string, mode os.FileMode) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(text), mode)); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "A.screen")
	put(file, "one", 0o600)
	put(filepath.Join(top, "Out.screen"), "one", 0o600)
	write := Folder(dir)
	holds := func(name, want string) {
		t.Helper()
		if got, _ := os.ReadFile(name); string(got) != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(name), got, want)
		}
	}
	for _, c := range []struct {
		name, old, text string
		ok, changed     bool
		want            string // in A.screen
	}{
		{"A.screen", "", "new", false, false, "one"},         // it is there
		{"A.screen", "zero", "new", false, true, "one"},      // somebody else has changed it
		{"A.screen", "zero", "", false, true, "one"},         // nor does it go
		{"A.screen", "one", "one", true, false, "one"},       // only looks
		{"A.screen", "one", "two", true, false, "two"},       //
		{"B.screen", "one", "two", false, true, "two"},       // somebody else has removed it
		{"../Out.screen", "one", "two", false, false, "two"}, // outside
		{"../New.screen", "", "two", false, false, "two"},
		{"B.screen", "", "b", true, false, "two"},
		{"A.screen", "two", "", true, false, ""},
	} {
		err := write(c.name, c.old, c.text)
		if (err == nil) != c.ok || errors.Is(err, ErrChanged) != c.changed {
			t.Errorf("%s from %q to %q: %v", c.name, c.old, c.text, err)
		}
		holds(file, c.want)
	}
	holds(filepath.Join(top, "Out.screen"), "one")
	holds(filepath.Join(dir, "B.screen"), "b")
	if all, _ := os.ReadDir(dir); len(all) != 1 {
		t.Errorf("it leaves %v", all)
	}

	if runtime.GOOS == "windows" {
		return
	}
	put(file, "one", 0o600)
	if err := write("A.screen", "one", "two"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file may be read by others now: %v, %v", info, err)
	}
	if err := os.Symlink("A.screen", filepath.Join(dir, "Link.screen")); err != nil {
		t.Fatal(err)
	}
	if err := write("Link.screen", "two", "three"); err == nil {
		t.Error("a link is replaced")
	}
	holds(file, "two")
}

package filestamp

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStamp(t *testing.T) {
	name := filepath.Join(t.TempDir(), "file")
	write := func(text string, at time.Time) fs.FileInfo {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, at, at); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	now := time.Now()
	old := now.Add(-time.Hour)
	info := write("one", old)
	if (Stamp{}).Holds(info) || !New(info).Holds(info) {
		t.Fatal("a file that did not change")
	}
	for _, next := range []fs.FileInfo{write("two", old.Add(time.Second)), write("three", old)} {
		if New(info).Holds(next) {
			t.Fatal("another content")
		}
	}
	if err := os.Rename(name, name+".old"); err != nil {
		t.Fatal(err)
	}
	if New(info).Holds(write("one", old)) {
		t.Fatal("another file")
	}
	if fresh := write("one", now); New(fresh).Holds(fresh) {
		t.Fatal("a file that was only just written may change within the same tick")
	}
}

package browser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A listing reads a sidecar again only once it changed, and also reads those
// that changed too shortly ago to tell.
func TestMemoReadsOnlyWhatChanged(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	old := time.Now().Add(-time.Hour)
	write := func(name, text string, at time.Time) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "1", old)
	write("b", "1", old)
	write("new", "1", time.Now())
	var m Memo[string]
	check := func(reads int, want ...string) {
		t.Helper()
		m.Next()
		n := 0
		for i, name := range []string{"a", "b", "new"} {
			got, err := m.Get(root, name, func() (string, error) {
				n++
				b, err := root.ReadFile(name)
				return string(b), err
			})
			if err != nil || got != want[i] {
				t.Errorf("%s: %q, %v, want %q", name, got, err, want[i])
			}
		}
		if n != reads {
			t.Errorf("%d reads, want %d", n, reads)
		}
	}
	check(3, "1", "1", "1")
	check(1, "1", "1", "1")
	write("a", "2", old.Add(time.Second)) // the same size
	write("new", "2", time.Now())
	check(2, "2", "1", "2")
	// Another file with the same size and time takes the place of b.
	write("c", "3", old)
	if err := os.Rename(filepath.Join(dir, "c"), filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	check(2, "2", "3", "2")
}

func BenchmarkListAgain(b *testing.B) {
	dir := b.TempDir()
	old := time.Now().Add(-time.Hour)
	for i := range 5000 {
		name := filepath.Join(dir, fmt.Sprintf("a%d.png", i))
		meta := fmt.Sprintf(`{"schema_version":1,"guid":"00000000-0000-7000-8000-%012x","importer":"texture"}`, i+1)
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(name+".meta", []byte(meta), 0o600); err != nil {
			b.Fatal(err)
		}
		if err := os.Chtimes(name+".meta", old, old); err != nil {
			b.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer root.Close()
	for _, again := range []bool{false, true} {
		b.Run(fmt.Sprintf("again=%t", again), func(b *testing.B) {
			var l Lister
			for b.Loop() {
				if !again {
					l = Lister{}
				}
				if items, err := l.List(context.Background(), root); err != nil || len(items) != 5000 {
					b.Fatal(len(items), err)
				}
			}
		})
	}
}

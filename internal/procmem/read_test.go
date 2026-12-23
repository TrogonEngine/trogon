package procmem

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	for _, c := range []struct {
		status string
		ok     bool
	}{
		{"Name: x\nVmHWM:\t14 kB\nVmRSS: 3 kB\n", true},
		{"VmRSS: 3 kB\nVmHWM: 14 kB\n", true},
		{"VmRSS: 3 kB\n", false},
		{"VmRSS: 3 B\nVmHWM: 14 kB\n", false},
		{"VmRSS: 9007199254740992 kB\nVmHWM: 14 kB\n", false},
		{"VmRSS: -7 kB\nVmHWM: 14 kB\n", false},
	} {
		path := filepath.Join(t.TempDir(), "status")
		if err := os.WriteFile(path, []byte(c.status), 0600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rss, peak, ok := Read(f, make([]byte, 4096))
		f.Close()
		if ok != c.ok || ok && (rss != 3072 || peak != 14336) {
			t.Fatalf("%q: %d %d %v", c.status, rss, peak, ok)
		}
	}
}

// The counters come after Groups:, which can run past the scratch space
// for a user in a few hundred groups; Read still finds them.
func TestReadLongStatus(t *testing.T) {
	var groups strings.Builder
	groups.WriteString("Name:\tx\nGroups:\t")
	for i := range 500 {
		fmt.Fprintf(&groups, "%d ", 1000000000+i)
	}
	status := groups.String() + "\nVmHWM:\t14 kB\nVmRSS:\t3 kB\nThreads:\t1\n"
	path := filepath.Join(t.TempDir(), "status")
	if err := os.WriteFile(path, []byte(status), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sizes := []int{4096, 5000, len(status), 1 << 16}
	for size := 13; size <= 300; size++ { // 13: the length of the VmHWM line
		sizes = append(sizes, size)
	}
	for _, size := range sizes {
		rss, peak, ok := Read(f, make([]byte, size))
		if !ok || rss != 3072 || peak != 14336 {
			t.Errorf("buffer %d for %d bytes: %d %d %v", size, len(status), rss, peak, ok)
		}
	}
	// A counter line longer than the buffer is skipped like any other.
	if _, _, ok := Read(f, make([]byte, 8)); ok {
		t.Error("read counters from lines longer than the buffer")
	}
}

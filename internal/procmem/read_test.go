package procmem

import (
	"os"
	"path/filepath"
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

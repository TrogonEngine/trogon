package gotool

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfilePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if flag, err := PGO(""); flag != "" || err != nil {
		t.Fatal(flag, err)
	}
	if err := os.WriteFile("empty", nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"empty", "missing", "."} {
		if _, err := PGO(path); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	const input = "flight training.pprof"
	if err := os.WriteFile(input, []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(input)
	if flag, err := PGO(input); err != nil || flag != "-pgo="+abs {
		t.Fatal(flag, err)
	}
}

func TestWrapperSelection(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TROGON_GO", "")
	if Path() != "go" {
		t.Fatal(Path())
	}
	t.Setenv("TROGON_GO", "./trogon/go")
	want, _ := filepath.Abs("./trogon/go")
	if Path() != want {
		t.Fatal(Path(), want)
	}
}

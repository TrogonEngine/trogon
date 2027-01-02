package studioext

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.org/tool\n"), 0600); err != nil {
		t.Fatal(err)
	}
	local, err := Local(dir)
	if err != nil || local.Module != "example.org/tool" || local.Dir != dir {
		t.Fatal(local, err)
	}
	remote, err := Pinned("github.com/team/draw/v2@v2.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := Check([]Source{local, remote}); err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]Source{
		{local, local}, {remote, {Module: remote.Module, Version: "v2.0.0"}},
		{{Module: local.Module, Dir: "../relative"}},
		{{Module: remote.Module, Dir: dir, Version: remote.Version}},
		{{Module: "github.com/foo/bar", Version: "latest"}},
		{{Module: local.Module}},
	} {
		if Check(list) == nil {
			t.Fatalf("accepted %+v", list)
		}
	}
}

func TestPinnedModule(t *testing.T) {
	for _, src := range []string{"github.com/team/tool@latest", "../tool@v1.0.0", "example.com/x/y@v1.2.3", "github.com/a/b@v2.0.0", "github.com/owner/repo@v1"} {
		if _, err := Pinned(src); err == nil {
			t.Fatal(src)
		}
	}
	if _, err := Pinned("github.com/owner/repo@v1.2.3"); err != nil {
		t.Fatal(err)
	}
}

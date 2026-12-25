package project

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestReleasedEngine(t *testing.T) {
	engine := func(version, sum string) debug.Module {
		return debug.Module{Path: engineModule, Version: version, Sum: sum}
	}
	const commit = "v0.4.1-0.20261225124400-0123456789ab"
	for _, c := range []struct {
		name string
		main debug.Module
		deps []*debug.Module
		want string
	}{
		{"go install of a release", engine("v0.4.0", "h1:a="), nil, "v0.4.0"},
		{"go install of a commit", engine(commit, "h1:a="), nil, commit},
		{"release files", engine("v0.4.0", ""), nil, "v0.4.0"},
		{"pre-release files", engine("v0.5.0-beta.1", ""), nil, "v0.5.0-beta.1"},
		{"a tag with changes", engine("v0.4.0+dirty", ""), nil, ""},
		{"a local commit", engine(commit, ""), nil, ""},
		{"no version", engine("(devel)", ""), nil, ""},
		{"a game's program", debug.Module{Path: "example.test/game"}, []*debug.Module{{Path: engineModule, Version: "v0.4.0"}}, "v0.4.0"},
	} {
		if got := releasedEngine(&debug.BuildInfo{Main: c.main, Deps: c.deps}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A go.work around the checkout counts only if it uses the checkout.
func TestWorkspaceOfOtherWork(t *testing.T) {
	root := t.TempDir()
	checkout := filepath.Join(root, "engine")
	for _, c := range []struct {
		uses string
		want bool
	}{{"./other", false}, {"./engine\n\t./other", true}} {
		if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.27.0\n\nuse (\n\t"+c.uses+"\n)\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		work, _, err := workspace(checkout)
		if err != nil || !strings.Contains(string(work), filepath.ToSlash(checkout)) || strings.Contains(string(work), "other") != c.want {
			t.Errorf("%s: %v\n%s", c.uses, err, work)
		}
	}
}

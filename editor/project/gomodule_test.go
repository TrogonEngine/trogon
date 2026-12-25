package project

import (
	"runtime/debug"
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

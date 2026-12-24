package main

import (
	"strings"
	"testing"
)

const baseMod = `module example.com/m

go 1.27

toolchain go1.27.1

require (
	github.com/gogpu/gogpu v0.56.0
	github.com/gogpu/wgpu v0.35.6
	github.com/go-gl/mathgl v1.2.0
)

require (
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/gogpu/naga v0.22.7 // indirect
)
`

func TestVerdict(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(string) string
		n     int    // changes found
		fails string // substring of the verdict; "" when within the rule
	}{
		{"no change", func(s string) string { return s }, 0, ""},
		{"go adds a zero patch", func(s string) string {
			return strings.Replace(s, "go 1.27", "go 1.27.0", 1)
		}, 0, ""},
		{"a direct upgrade and a Go patch", func(s string) string {
			s = strings.Replace(s, "wgpu v0.35.6", "wgpu v0.35.7", 1)
			return strings.Replace(s, "go 1.27", "go 1.27.1", 1)
		}, 2, "2 direct dependencies changed"},
		{"a direct upgrade and a Go minor", func(s string) string {
			s = strings.Replace(s, "wgpu v0.35.6", "wgpu v0.35.7", 1)
			return strings.Replace(s, "go 1.27", "go 1.28.0", 1)
		}, 2, "2 direct dependencies changed"},
		{"one direct upgrade", func(s string) string {
			return strings.Replace(s, "wgpu v0.35.6", "wgpu v0.35.7", 1)
		}, 1, ""},
		{"one direct upgrade and its indirect deps", func(s string) string {
			s = strings.Replace(s, "wgpu v0.35.6", "wgpu v0.36.0", 1)
			s = strings.Replace(s, "naga v0.22.7", "naga v0.23.0", 1)
			return strings.Replace(s, "goffi v0.6.8", "goffi v0.7.0", 1)
		}, 3, ""},
		{"two direct upgrades", func(s string) string {
			s = strings.Replace(s, "wgpu v0.35.6", "wgpu v0.35.7", 1)
			return strings.Replace(s, "gogpu v0.56.0", "gogpu v0.57.0", 1)
		}, 2, "2 direct dependencies changed"},
		{"a direct upgrade and a new module", func(s string) string {
			s = strings.Replace(s, "wgpu v0.35.6", "wgpu v0.35.7", 1)
			return strings.Replace(s, "mathgl v1.2.0\n", "mathgl v1.2.0\n\tgithub.com/x/y v1.0.0\n", 1)
		}, 2, "2 direct dependencies changed"},
		{"a direct upgrade and a toolchain bump", func(s string) string {
			s = strings.Replace(s, "wgpu v0.35.6", "wgpu v0.35.7", 1)
			return strings.Replace(s, "go1.27.1", "go1.27.2", 1)
		}, 2, "2 direct dependencies changed"},
		{"a removed direct dependency", func(s string) string {
			return strings.Replace(s, "\tgithub.com/go-gl/mathgl v1.2.0\n", "", 1)
		}, 1, ""},
		{"one indirect upgrade", func(s string) string {
			return strings.Replace(s, "goffi v0.6.8", "goffi v0.6.9", 1)
		}, 1, ""},
		{"two indirect upgrades alone", func(s string) string {
			s = strings.Replace(s, "goffi v0.6.8", "goffi v0.6.9", 1)
			return strings.Replace(s, "naga v0.22.7", "naga v0.22.8", 1)
		}, 2, "2 indirect dependencies changed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes, err := compare("go.mod", []byte(baseMod), []byte(tt.edit(baseMod)))
			if err != nil {
				t.Fatal(err)
			}
			if len(changes) != tt.n {
				t.Errorf("changes = %v, want %d", changes, tt.n)
			}
			got := verdict(changes)
			switch {
			case tt.fails == "" && got != "":
				t.Errorf("verdict = %q, want none", got)
			case tt.fails != "" && !strings.Contains(got, tt.fails):
				t.Errorf("verdict = %q, want one containing %q", got, tt.fails)
			}
		})
	}
}

func TestBadModfile(t *testing.T) {
	if _, err := compare("go.mod", []byte("module x\nrequire (\n"), []byte(baseMod)); err == nil {
		t.Error("a broken go.mod parsed")
	}
}

// TestAgainstThisRepository runs the command on the real go.mod against
// its own HEAD, which has no changes.
func TestAgainstThisRepository(t *testing.T) {
	var out, errOut strings.Builder
	if code := run([]string{"-base", "HEAD", "-head", "HEAD", "-modfile", "go.mod"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "ok: 0 dependency change(s)") {
		t.Errorf("output = %q", out.String())
	}
}

func TestSDKModulesMoveTogether(t *testing.T) {
	revisions := []change{{Path: "github.com/trogonengine/trogon"}, {Path: "github.com/trogonengine/trogon/core"}, {Path: "github.com/trogonengine/trogon/assets"}}
	for _, name := range []string{"github.com/trogonengine/trogon/mixer", "github.com/trogonengine/trogon/diagnostics", "github.com/trogonengine/trogon/effects", "github.com/trogonengine/trogon/text", "github.com/trogonengine/trogon/procedural", "github.com/trogonengine/trogon/worlds", "github.com/trogonengine/trogon/characters", "github.com/trogonengine/trogon/mods"} {
		revisions = append(revisions, change{Path: name})
	}
	if msg := verdict(revisions); msg != "" {
		t.Fatal(msg)
	}
	for _, path := range []string{"github.com/trogonengine/trogon/audio3d", "github.com/trogonengine/corex", "github.com/trogonengine/mods-extra", "github.com/trogonengine/ui", "github.com/gogpu/gogpu", "go"} {
		if verdict(append(revisions, change{Path: path})) == "" {
			t.Errorf("unrelated dependency grouped into SDK: %s", path)
		}
	}
}

func TestUIFollowsOnlyThePinnedSDKMatrix(t *testing.T) {
	const matrix = `module github.com/trogonengine/trogon
require github.com/trogonengine/trogon/render v0.2.0
require github.com/trogonengine/ui v0.3.0 // indirect
`
	group := []change{
		{Path: sdkPath, Old: "v0.1.0", New: "v0.2.0"},
		{Path: renderPath, Old: "v0.1.0", New: "v0.2.0"},
		{Path: uiPath, Old: "v0.1.0", New: "v0.3.0"},
	}
	for _, tt := range []struct {
		name    string
		changes []change
		mod     string
		want    bool
	}{
		{"aligned", group, matrix, true},
		{"missing SDK", group[1:], matrix, false},
		{"unchanged render", []change{group[0], group[2]}, matrix, false},
		{"cache miss", group, "", false},
		{"bad manifest", group, "require (", false},
		{"different module", group, strings.Replace(matrix, sdkPath, "example.com/game", 1), false},
		{"different renderer", group, strings.Replace(matrix, "v0.2.0", "v0.2.1", 1), false},
		{"different UI", group, strings.Replace(matrix, "v0.3.0", "v0.3.1", 1), false},
		{"replacement", group, matrix + "replace github.com/trogonengine/ui => ../ui", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := matchesSDK(tt.changes, func(v string) []byte {
				if v != "v0.2.0" {
					t.Fatalf("looked up SDK %s", v)
				}
				return []byte(tt.mod)
			})
			if got != tt.want {
				t.Fatalf("matchesSDK = %t, want %t", got, tt.want)
			}
		})
	}
}

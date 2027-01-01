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

func TestForksCountSeparately(t *testing.T) {
	sdk := change{Path: sdkPath, New: "v0.2.0"}
	if msg := verdict([]change{sdk}); msg != "" {
		t.Fatal(msg)
	}
	for _, path := range []string{"github.com/trogonengine/ui", "github.com/trogonengine/gpu", "github.com/gogpu/gogpu", "go"} {
		if verdict([]change{sdk, {Path: path, New: "v0.2.0"}}) == "" {
			t.Errorf("counted %s with the SDK", path)
		}
	}
}

func TestDroppingOurModules(t *testing.T) {
	drop := []change{{Path: org + "core", Old: "v0.1.0"}, {Path: org + "render", Old: "v0.1.0"}}
	if msg := verdict(drop); msg != "" {
		t.Fatal(msg)
	}
	if verdict(append(drop, change{Path: "a.example/x", Old: "v1.0.0"}, change{Path: "b.example/y", Old: "v1.0.0"})) == "" {
		t.Error("two foreign requirements dropped in one change")
	}
}

func TestForksFollowTheSDK(t *testing.T) {
	const mod = `module github.com/trogonengine/trogon
require github.com/trogonengine/gpu v0.2.0
require github.com/trogonengine/ui v0.3.0 // indirect
`
	group := []change{
		{Path: sdkPath, Old: "v0.1.0", New: "v0.2.0"},
		{Path: org + "gpu", Old: "v0.1.0", New: "v0.2.0"},
		{Path: org + "ui", Old: "v0.1.0", New: "v0.3.0"},
	}
	for _, tt := range []struct {
		name    string
		changes []change
		mod     string
		ui, gpu bool
	}{
		{"aligned", group, mod, true, true},
		{"no SDK change", group[1:], mod, false, false},
		{"SDK downgrade", []change{{Path: sdkPath, Old: "v0.3.0", New: "v0.2.0"}, group[1], group[2]}, mod, false, false},
		{"cache miss", group, "", false, false},
		{"bad manifest", group, "require (", false, false},
		{"different module", group, strings.Replace(mod, sdkPath, "example.com/game", 1), false, false},
		{"different UI", group, strings.Replace(mod, "v0.3.0", "v0.3.1", 1), false, true},
		{"replacement", group, mod + "replace github.com/trogonengine/ui => ../ui", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := withSDK(tt.changes, func(v string) []byte {
				if v != "v0.2.0" {
					t.Fatalf("looked up SDK %s", v)
				}
				return []byte(tt.mod)
			})
			if got[org+"ui"] != tt.ui || got[org+"gpu"] != tt.gpu {
				t.Fatalf("withSDK = %v, want ui %t and gpu %t", got, tt.ui, tt.gpu)
			}
		})
	}
}

func TestNativeMigration(t *testing.T) {
	migration := []change{
		{Path: org + "audio", Old: "v0.1.0", New: "v0.2.0-native.1"},
		{Path: org + "gpu", Old: "v0.1.0", New: "v0.2.0-native.1"},
		{Path: org + "platform", Old: "v0.56.0", New: "v0.57.0-native.1"},
		{Path: org + "goffi", Old: "v0.6.9"},
	}
	if msg := verdict(groupNativeMigration(migration)); msg != "" {
		t.Fatal(msg)
	}
	for i := range migration {
		partial := append([]change(nil), migration[:i]...)
		partial = append(partial, migration[i+1:]...)
		if verdict(groupNativeMigration(partial)) == "" {
			t.Errorf("accepted missing %s", migration[i].Path)
		}
	}
	for name, edit := range map[string]func([]change){
		"indirect":          func(c []change) { c[0].Indirect = true },
		"other release":     func(c []change) { c[1].New = "v0.2.0-native.2" },
		"downgrade":         func(c []change) { c[2].Old = "v0.58.0" },
		"retained provider": func(c []change) { c[3].New = "v0.7.0" },
		"new dependency":    func(c []change) { c[0].Old = "" },
	} {
		c := append([]change(nil), migration...)
		edit(c)
		if verdict(groupNativeMigration(c)) == "" {
			t.Errorf("accepted %s", name)
		}
	}
	for _, extra := range []string{"go", "toolchain", org + "ui", "example.com/module"} {
		c := append(migration, change{Path: extra, Old: "v1.0.0", New: "v1.1.0"})
		if verdict(groupNativeMigration(c)) == "" {
			t.Errorf("accepted extra upgrade %s", extra)
		}
	}
}

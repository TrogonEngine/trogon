package check

import "testing"

func TestProjectModules(t *testing.T) {
	for _, mod := range []string{"trogon", "waterworks", "core", "render", "assets", "editor", "agents", "playtest", "animation", "physics", "navigation", "mixer", "diagnostics", "effects", "text"} {
		root := Org + mod
		for _, path := range []string{root, root + "/internal/test"} {
			if !InProject(path, "") {
				t.Errorf("missed project package %s", path)
			}
		}
		for _, path := range []string{root + ".test", root + "/internal/test.test", root + "x", root + "x/cmd/demo"} {
			if InProject(path, "") {
				t.Errorf("matched out-of-scope path %s", path)
			}
		}
	}
	for _, path := range []string{Org + "ui", Org + "gogpu", Org + "audio", "example.com/render", "github.com/trogonenginex/core"} {
		if InProject(path, "") {
			t.Errorf("matched external package %s", path)
		}
	}
}

func TestPluginBoundaries(t *testing.T) {
	for pkg, want := range map[string]bool{
		"text/fonts":                false,
		"text/fonts/sub":            true,
		"text/fontsx":               true,
		"core/world":                true,
		"core/world/internal/chunk": true,
		"core/worlds":               false,
		"core/contracts/world":      false,
		"core/tools/schemagen":      false,
		"agents/agentapi":           true,
		"agents/proposal":           false,
		"editor/ui":                 true,
		"editor/ui/widgets":         true,
		"editor/document":           false,
		"editor/cmd/editor":         false,
		"playtest/experiment":       false,
		"assets/bake":               true,
		"navigation":                true,
		"physics":                   true,
		"animation":                 true,
		"render":                    true,
		"render/testscene":          false,
		"render/window":             true,
		"render/scenerender":        true,
		"render/window.test":        false,
		"render/tools/gpugen":       false,
		"render/cmd/demo":           false,
		"mixer/gogpu":               true, "diagnostics": true, "text/shape": true, "effects": true, "effects2": false, "trogon/plugins/audio": true,
		"waterworks/game/session": false,
	} {
		if got := InProject(Org+pkg, "plugins"); got != want {
			t.Errorf("plugin coverage for %s: got %t, want %t", pkg, got, want)
		}
	}
}

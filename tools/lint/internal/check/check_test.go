package check

import "testing"

func TestProjectModules(t *testing.T) {
	for _, mod := range []string{"trogon", "waterworks", "trogon/core", "trogon/render", "trogon/worlds"} {
		root := Org + mod
		for _, path := range []string{root, root + "/internal/test"} {
			if !InProject(path, "") {
				t.Errorf("missed project package %s", path)
			}
		}
		for _, path := range []string{root + ".test", root + "/internal/test.test"} {
			if InProject(path, "") {
				t.Errorf("matched out-of-scope path %s", path)
			}
		}
	}
	for _, path := range []string{Org + "trogonx", Org + "waterworksx/cmd/demo", Org + "core", Org + "ui", Org + "gogpu", Org + "audio", "example.com/render", "github.com/trogonenginex/core"} {
		if InProject(path, "") {
			t.Errorf("matched external package %s", path)
		}
	}
}

func TestPluginBoundaries(t *testing.T) {
	for pkg, want := range map[string]bool{
		"trogon/text/fonts":                false,
		"trogon/text/fonts/sub":            true,
		"trogon/text/fontsx":               true,
		"trogon/core/store":                true,
		"trogon/core/store/internal/chunk": true,
		"trogon/core/stores":               false,
		"trogon/core/contracts/world":      false,
		"trogon/core/tools/schemagen":      false,
		"trogon/agents/agentapi":           true,
		"trogon/agents/proposal":           false,
		"trogon/editor/ui":                 true,
		"trogon/editor/ui/widgets":         true,
		"trogon/editor/document":           false,
		"trogon/editor/cmd/editor":         false,
		"trogon/playtest/experiment":       false,
		"trogon/assets/bake":               true,
		"trogon/navigation":                true,
		"trogon/physics":                   true,
		"trogon/animation":                 true,
		"trogon/render":                    true,
		"trogon/render/testscene":          false,
		"trogon/render/shapes":             false,
		"trogon/render/film":               false,
		"trogon/mixer/audio3d":             false,
		"trogon/render/window":             true,
		"trogon/render/scenerender":        true,
		"trogon/render/window.test":        false,
		"trogon/render/tools/gpugen":       false,
		"trogon/render/cmd/demo":           false,
		"trogon/mixer/gogpu":               true, "trogon/diagnostics": true, "trogon/text/shape": true, "trogon/effects": true, "trogon/effects2": false, "trogon/plugins/audio": true,
		"waterworks/game/session": false,
	} {
		if got := InProject(Org+pkg, "plugins"); got != want {
			t.Errorf("plugin coverage for %s: got %t, want %t", pkg, got, want)
		}
	}
}

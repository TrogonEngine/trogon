package check

import "testing"

func TestProjectModules(t *testing.T) {
	for _, mod := range []string{"trogon", "waterworks", "trogon/foundation/core", "trogon/graphics/render", "trogon/environment/worlds"} {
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
		"trogon/presentation/text/fonts":              false,
		"trogon/presentation/text/fonts/sub":          true,
		"trogon/presentation/text/fontsx":             true,
		"trogon/foundation/core/store":                true,
		"trogon/foundation/core/store/internal/chunk": true,
		"trogon/foundation/core/stores":               false,
		"trogon/foundation/core/contracts/world":      false,
		"trogon/foundation/core/tools/schemagen":      false,
		"trogon/authoring/agents/agentapi":            true,
		"trogon/authoring/agents/proposal":            false,
		"trogon/authoring/editor/ui":                  true,
		"trogon/authoring/editor/ui/widgets":          true,
		"trogon/authoring/editor/workspace/document":  false,
		"trogon/authoring/editor/cmd/editor":          false,
		"trogon/testing/playtest/experiment":          false,
		"trogon/content/assets/bake":                  true,
		"trogon/simulation/navigation":                true,
		"trogon/simulation/physics":                   true,
		"trogon/actors/animation":                     true,
		"trogon/graphics/render":                      true,
		"trogon/graphics/render/testscene":            false,
		"trogon/graphics/render/scene/shapes":         false,
		"trogon/graphics/render/media/film":           false,
		"trogon/audio/audio3d":                        false,
		"trogon/graphics/render/window":               true,
		"trogon/graphics/render/scene/scenerender":    true,
		"trogon/graphics/render/window.test":          false,
		"trogon/graphics/render/tools/gpugen":         false,
		"trogon/graphics/render/cmd/demo":             false,
		"trogon/audio/mixer/gogpu":                    true, "trogon/foundation/diagnostics": true, "trogon/presentation/text/shape": true, "trogon/graphics/effects": true, "trogon/effects2": false, "trogon/plugins/audio": true,
		"waterworks/game/session": false,
	} {
		if got := InProject(Org+pkg, "plugins"); got != want {
			t.Errorf("plugin coverage for %s: got %t, want %t", pkg, got, want)
		}
	}
}

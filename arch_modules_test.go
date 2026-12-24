package trogon_test

// Each external module has a single architectural place in the SDK.
// Map nested imports before the module root so contracts, tools and
// platform adapters keep their original dependency and ownership rules.
import (
	"path/filepath"
	"strings"
	"testing"
)

var components = []string{
	"github.com/trogonengine/trogon/mixer",
	"github.com/trogonengine/trogon/diagnostics",
	"github.com/trogonengine/trogon/effects",
	"github.com/trogonengine/trogon/text",

	"github.com/trogonengine/trogon/core",
	"github.com/trogonengine/trogon/physics",
	"github.com/trogonengine/trogon/navigation",
	"github.com/trogonengine/trogon/animation",
	"github.com/trogonengine/trogon/assets",
	"github.com/trogonengine/trogon/render",
	"github.com/trogonengine/trogon/playtest",
	"github.com/trogonengine/trogon/editor",
	"github.com/trogonengine/trogon/agents",
}

// These first-party libraries share the SDK's licence policy. Keep the
// list exact so third-party forks in the same organization are audited.
var libraries = []string{
	"github.com/trogonengine/trogon/mods",
	"github.com/trogonengine/trogon/characters",
	"github.com/trogonengine/trogon/gameui",
	"github.com/trogonengine/trogon/procedural",
	"github.com/trogonengine/trogon/worlds",
}

func sdkPackages() []string {
	paths := []string{"./..."}
	for _, m := range components {
		paths = append(paths, m+"/...")
	}
	return paths
}

func architecturePath(p string) string {
	// These leaves share pure operations between render backends. Their
	// descendants still follow the plugin rules.
	for _, leaf := range []string{"gpupolicy", "gpulimits", "builtinshader"} {
		if p == "github.com/trogonengine/trogon/render/internal/"+leaf {
			return modulePath + "/internal/" + leaf
		}
	}
	for _, entry := range []struct{ prefix, layer string }{
		{"github.com/trogonengine/trogon/editor/examples/minimal", "examples/minimal"},
		{"github.com/trogonengine/trogon/agents/cmd/mcp-bridge", "cmd/mcp-bridge"},
		{"github.com/trogonengine/trogon/core/tools/schemagen", "tools/schemagen"},
		{"github.com/trogonengine/trogon/render/tools/gpugen", "tools/gpugen"},
		{"github.com/trogonengine/trogon/playtest/experiment", "editor/experiment"},
		{"github.com/trogonengine/trogon/assets/cmd/assetlink", "cmd/assetlink"},
		{"github.com/trogonengine/trogon/effects/cmd/effectgen", "cmd/effectgen"},
		{"github.com/trogonengine/trogon/render/cmd/scene2d", "cmd/scene2d"},
		{"github.com/trogonengine/trogon/render/cmd/camera", "cmd/camera"},
		{"github.com/trogonengine/trogon/render/cmd/devicefeatures", "cmd/devicefeatures"},
		{"github.com/trogonengine/trogon/render/cmd/ground", "cmd/ground"},
		{"github.com/trogonengine/trogon/render/cmd/lights", "cmd/lights"},
		{"github.com/trogonengine/trogon/render/cmd/looks", "cmd/looks"},
		{"github.com/trogonengine/trogon/render/cmd/materials", "cmd/materials"},
		{"github.com/trogonengine/trogon/render/cmd/rays", "cmd/rays"},
		{"github.com/trogonengine/trogon/render/cmd/sky", "cmd/sky"},
		{"github.com/trogonengine/trogon/render/cmd/water", "cmd/water"},
		{"github.com/trogonengine/trogon/render/cmd/neuraltex", "cmd/neuraltex"},
		{"github.com/trogonengine/trogon/render/cmd/prism", "cmd/prism"},
		{"github.com/trogonengine/trogon/render/cmd/qualify", "cmd/qualify"},
		{"github.com/trogonengine/trogon/render/cmd/splats", "cmd/splats"},
		{"github.com/trogonengine/trogon/render/dynamicgi/cmd/room", "cmd/room"},
		{"github.com/trogonengine/trogon/render/virtualtexture/cmd/tiles", "cmd/tiles"},
		{"github.com/trogonengine/trogon/render/scenerender", "plugins/scenerender"},
		{"github.com/trogonengine/trogon/render/testscene", "testscene"},
		// Films are decoded without the renderer; scenes and tools both use them.
		{"github.com/trogonengine/trogon/render/video", "video"},
		{"github.com/trogonengine/trogon/agents/proposal", "editor/proposal"},
		{"github.com/trogonengine/trogon/agents/agentapi", "plugins/agentapi"},
		{"github.com/trogonengine/trogon/core/contracts", "contracts"},
		// The graph runtime sits above the kernel and consumes its contracts.
		{"github.com/trogonengine/trogon/core/gameplay", "game/gameplay"},
		{"github.com/trogonengine/trogon/render/window", "plugins/window"},
		{"github.com/trogonengine/trogon/core/world", "plugins/world"},
		{"github.com/trogonengine/trogon/navigation", "plugins/nav"},
		{"github.com/trogonengine/trogon/animation", "plugins/anim"},
		{"github.com/trogonengine/trogon/editor/ui", "plugins/ui"},
		{"github.com/trogonengine/trogon/physics", "plugins/physics"},
		{"github.com/trogonengine/trogon/assets", "plugins/assets"},
		{"github.com/trogonengine/trogon/render", "plugins/render"},
		{"github.com/trogonengine/trogon/editor/cmd", "cmd/studio"},
		{"github.com/trogonengine/trogon/editor", "editor"},
		{"github.com/trogonengine/trogon/core", "core"},
		{"github.com/trogonengine/trogon/mixer", "plugins/audio"},
		{"github.com/trogonengine/trogon/diagnostics", "plugins/diag"},
		{"github.com/trogonengine/trogon/effects", "plugins/particles"},
		{"github.com/trogonengine/trogon/text/fonts", "assets/fonts"},
		{"github.com/trogonengine/trogon/text", "plugins/text"},

		{"github.com/trogonengine/trogon/agents", "cmd/agents"},
		{"github.com/trogonengine/trogon/playtest", "editor/playtest"},
	} {
		if under(p, entry.prefix) {
			return modulePath + "/" + entry.layer + strings.TrimPrefix(p, entry.prefix)
		}
	}
	return p
}

func sdkRoots(t *testing.T) map[string]string {
	t.Helper()
	roots := map[string]string{modulePath: "."}
	for _, m := range components {
		dir := strings.TrimSpace(string(goCommand(t, nil, "list", "-m", "-f", "{{.Dir}}", m)))
		if !filepath.IsAbs(dir) {
			t.Fatalf("cannot locate %s, got %q", m, dir)
		}
		roots[m] = dir
	}
	return roots
}

func TestModuleLayers(t *testing.T) {
	for _, m := range components {
		if !under(architecturePath(m), modulePath) {
			t.Errorf("missing layer: %s", m)
		}
	}
}

func TestGameplayLayer(t *testing.T) {
	for pkg, want := range map[string]string{
		"gameplay": "game/gameplay", "gameplay/code": "game/gameplay/code",
		"gameplayextra": "core/gameplayextra", "exact": "core/exact",
	} {
		if got := architecturePath("github.com/trogonengine/trogon/core/" + pkg); got != modulePath+"/"+want {
			t.Errorf("%s mapped to %s, expected %s", pkg, got, want)
		}
	}
}

func TestEffectGeneratorLayer(t *testing.T) {
	const effects = "github.com/trogonengine/trogon/effects"
	for path, want := range map[string]string{
		effects:                         "plugins/particles",
		effects + "/cmd/effectgen":      "cmd/effectgen",
		effects + "/cmd/effectgenextra": "plugins/particles/cmd/effectgenextra",
	} {
		if got := architecturePath(path); got != modulePath+"/"+want {
			t.Errorf("architecturePath(%q) = %q, want %q", path, got, modulePath+"/"+want)
		}
	}
}

func TestGraphicsDemoLayers(t *testing.T) {
	const render = "github.com/trogonengine/trogon/render/"
	for path, want := range map[string]string{
		"cmd/splats":               "cmd/splats",
		"cmd/splatsextra":          "plugins/render/cmd/splatsextra",
		"dynamicgi/cmd/room":       "cmd/room",
		"dynamicgi/cmd/roomextra":  "plugins/render/dynamicgi/cmd/roomextra",
		"virtualtexture/cmd/tiles": "cmd/tiles",
		"virtualtexture/cmd/other": "plugins/render/virtualtexture/cmd/other",
		"scenerender":              "plugins/scenerender",
	} {
		if got := architecturePath(render + path); got != modulePath+"/"+want {
			t.Errorf("unexpected layer for %s: %s", path, got)
		}
	}
}

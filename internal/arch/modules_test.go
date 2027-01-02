package arch_test

// Each engine folder has a single architectural place in the SDK.
// Map nested imports before the folder's root so contracts, tools and
// platform adapters keep their original dependency and ownership rules.
import (
	"strings"
	"testing"
)

var components = []string{
	"github.com/trogonengine/trogon/audio/mixer",
	"github.com/trogonengine/trogon/foundation/diagnostics",
	"github.com/trogonengine/trogon/graphics/effects",
	"github.com/trogonengine/trogon/presentation/text",

	"github.com/trogonengine/trogon/foundation/core",
	"github.com/trogonengine/trogon/simulation/physics",
	"github.com/trogonengine/trogon/simulation/navigation",
	"github.com/trogonengine/trogon/actors/animation",
	"github.com/trogonengine/trogon/content/assets",
	"github.com/trogonengine/trogon/graphics/render",
	"github.com/trogonengine/trogon/testing/playtest",
	"github.com/trogonengine/trogon/authoring/editor",
	"github.com/trogonengine/trogon/authoring/agents",
}

func architecturePath(p string) string {
	// These leaves share pure operations between render backends. Their
	// descendants still follow the plugin rules.
	for _, leaf := range []string{"gpupolicy", "gpulimits", "builtinshader"} {
		if p == "github.com/trogonengine/trogon/graphics/render/internal/"+leaf {
			return modulePath + "/internal/" + leaf
		}
	}
	for _, entry := range []struct{ prefix, layer string }{
		{"github.com/trogonengine/trogon/authoring/editor/examples/minimal", "examples/minimal"},
		{"github.com/trogonengine/trogon/authoring/agents/cmd/mcp-bridge", "cmd/mcp-bridge"},
		{"github.com/trogonengine/trogon/foundation/core/tools/schemagen", "tools/schemagen"},
		{"github.com/trogonengine/trogon/graphics/render/tools/gpugen", "tools/gpugen"},
		{"github.com/trogonengine/trogon/testing/playtest/experiment", "editor/experiment"},
		{"github.com/trogonengine/trogon/graphics/render/cmd/qualify", "cmd/qualify"},
		{"github.com/trogonengine/trogon/graphics/render/scene/scenerender", "plugins/scenerender"},
		{"github.com/trogonengine/trogon/graphics/render/testscene", "testscene"},
		{"github.com/trogonengine/trogon/graphics/render/scene/shapes", "shapes"},
		// These are libraries beside a plugin and may import it.
		{"github.com/trogonengine/trogon/audio/audio3d", "audio3d"},
		{"github.com/trogonengine/trogon/graphics/render/media/film", "film"},
		// Films are decoded without the renderer; scenes and tools both use them.
		{"github.com/trogonengine/trogon/graphics/render/media/video", "video"},
		{"github.com/trogonengine/trogon/authoring/agents/proposal", "editor/proposal"},
		{"github.com/trogonengine/trogon/authoring/agents/agentapi", "plugins/agentapi"},
		{"github.com/trogonengine/trogon/foundation/core/contracts", "contracts"},
		// The graph runtime sits above the kernel and consumes its contracts.
		{"github.com/trogonengine/trogon/foundation/core/gameplay", "game/gameplay"},
		{"github.com/trogonengine/trogon/graphics/render/window", "plugins/window"},
		{"github.com/trogonengine/trogon/foundation/core/store", "plugins/world"},
		{"github.com/trogonengine/trogon/simulation/navigation", "plugins/nav"},
		{"github.com/trogonengine/trogon/actors/animation", "plugins/anim"},
		{"github.com/trogonengine/trogon/authoring/editor/ui", "plugins/ui"},
		{"github.com/trogonengine/trogon/simulation/physics", "plugins/physics"},
		{"github.com/trogonengine/trogon/content/assets", "plugins/assets"},
		{"github.com/trogonengine/trogon/graphics/render", "plugins/render"},
		{"github.com/trogonengine/trogon/authoring/editor/cmd", "cmd/studio"},
		{"github.com/trogonengine/trogon/authoring/editor", "editor"},
		{"github.com/trogonengine/trogon/foundation/core", "core"},
		{"github.com/trogonengine/trogon/audio/drivers", "plugins/audio/drivers"},
		{"github.com/trogonengine/trogon/audio/mixer", "plugins/audio"},
		{"github.com/trogonengine/trogon/foundation/diagnostics", "plugins/diag"},
		{"github.com/trogonengine/trogon/graphics/effects", "plugins/particles"},
		{"github.com/trogonengine/trogon/presentation/text/fonts", "assets/fonts"},
		{"github.com/trogonengine/trogon/presentation/text", "plugins/text"},

		{"github.com/trogonengine/trogon/authoring/agents", "cmd/agents"},
		{"github.com/trogonengine/trogon/testing/playtest", "editor/playtest"},
	} {
		if under(p, entry.prefix) {
			return modulePath + "/" + entry.layer + strings.TrimPrefix(p, entry.prefix)
		}
	}
	return p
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
		if got := architecturePath("github.com/trogonengine/trogon/foundation/core/" + pkg); got != modulePath+"/"+want {
			t.Errorf("%s mapped to %s, expected %s", pkg, got, want)
		}
	}
}

func TestRenderLayers(t *testing.T) {
	const render = "github.com/trogonengine/trogon/graphics/render/"
	for path, want := range map[string]string{
		"cmd/qualify":       "cmd/qualify",
		"cmd/qualifyextra":  "plugins/render/cmd/qualifyextra",
		"media/film":        "film",
		"scene/scenerender": "plugins/scenerender",
	} {
		if got := architecturePath(render + path); got != modulePath+"/"+want {
			t.Errorf("unexpected layer for %s: %s", path, got)
		}
	}
}

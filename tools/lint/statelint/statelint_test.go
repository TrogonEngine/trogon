package statelint_test

import (
	"testing"

	"github.com/trogonengine/trogon/tools/lint/statelint"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestStateLint(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), statelint.Analyzer,
		"github.com/trogonengine/trogon/plugins/bad",
		"github.com/trogonengine/waterworks/game/session",
		"github.com/trogonengine/trogon/plugins/good",
		"github.com/trogonengine/trogon/game/level",
		"github.com/trogonengine/trogon/foundation/core/kernel",
	)
}

func TestInScope(t *testing.T) {
	for path, want := range map[string]bool{
		"github.com/trogonengine/trogon/foundation/core/store":        true,
		"github.com/trogonengine/trogon/simulation/physics":           true,
		"github.com/trogonengine/trogon/authoring/editor/ui":          true,
		"github.com/trogonengine/trogon/authoring/agents/agentapi":    true,
		"github.com/trogonengine/trogon/authoring/editor/cmd/editor":  false,
		"github.com/trogonengine/trogon/authoring/agents/proposal":    false,
		"github.com/trogonengine/waterworks/game/session":             true,
		"github.com/trogonengine/waterworks/cmd/game":                 false,
		"github.com/trogonengine/waterworks/game/session.test":        false,
		"github.com/trogonengine/waterworks/plugins/audio":            true,
		"github.com/trogonengine/waterworks/gameplay":                 false,
		"github.com/trogonengine/waterworksx/game/session":            false,
		"github.com/trogonengine/trogon/plugins":                      true,
		"github.com/trogonengine/trogon/graphics/render/backend/wgpu": true,
		"github.com/trogonengine/trogon/game":                         true,
		"github.com/trogonengine/trogon/pluginsx":                     false,
		"github.com/trogonengine/trogon/foundation/core":              false,
		"github.com/trogonengine/trogon/cmd/headless":                 false,
		"github.com/trogonengine/trogon/plugins/good.test":            false,
	} {
		if got := statelint.InScope(path); got != want {
			t.Errorf("InScope(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestAllowlist(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), statelint.Analyzer, "github.com/trogonengine/trogon/graphics/render/window", "github.com/trogonengine/trogon/presentation/text/shape")
}

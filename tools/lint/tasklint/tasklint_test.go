package tasklint_test

import (
	"testing"

	"github.com/trogonengine/trogon/tools/lint/tasklint"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestTaskLint(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), tasklint.Analyzer,
		"github.com/trogonengine/trogon/plugins/bad",
		"github.com/trogonengine/waterworks/game/session",
		"github.com/trogonengine/trogon/plugins/allowed",
		"github.com/trogonengine/trogon/foundation/core/pool",
		"github.com/trogonengine/trogon/cmd/tool",
	)
}

func TestInScope(t *testing.T) {
	for path, want := range map[string]bool{
		"github.com/trogonengine/trogon/foundation/core/store":           true,
		"github.com/trogonengine/trogon/foundation/core/tools/schemagen": true,
		"github.com/trogonengine/trogon/foundation/core/contracts/world": true,
		"github.com/trogonengine/trogon/foundation/core/script":          false,
		"github.com/trogonengine/trogon/tools/agents/proposal":           true,
		"github.com/trogonengine/trogon/testing/playtest/experiment":     true,
		"github.com/trogonengine/waterworks/game/session":                true,
		"github.com/trogonengine/waterworks/cmd/game":                    true,
		"github.com/trogonengine/waterworks/game/session.test":           false,
		"github.com/trogonengine/waterworks/core":                        true,
		"github.com/trogonengine/waterworksx/game/session":               false,
		"github.com/trogonengine/trogon/graphics/render":                 true,
		"github.com/trogonengine/trogon/cmd/headless":                    true,
		"github.com/trogonengine/trogon/foundation/core/contracts/gfx":   true,
		"github.com/trogonengine/trogon/graphics/render/tools/gpugen":    true,
		"github.com/trogonengine/trogon/foundation/core":                 false,
		"github.com/trogonengine/trogon/foundation/core/vec":             false,
		"github.com/trogonengine/trogon/corex":                           true,
		"github.com/trogonengine/trogon/plugins/x.test":                  false,
		"example.com/other": false,
	} {
		if got := tasklint.InScope(path); got != want {
			t.Errorf("InScope(%q) = %v, want %v", path, got, want)
		}
	}
}

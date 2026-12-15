package scopelint_test

import (
	"testing"

	"github.com/trogonengine/trogon/tools/lint/scopelint"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestScopeLint(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), scopelint.Analyzer,
		"github.com/trogonengine/core",
		"github.com/trogonengine/trogon/plugins/bad",
		"github.com/trogonengine/waterworks/game/session",
		"github.com/trogonengine/trogon/plugins/good",
		"github.com/trogonengine/trogon/game/level",
		"github.com/trogonengine/trogon/cmd/demo",
	)
}

func TestInScope(t *testing.T) {
	for path, want := range map[string]bool{
		"github.com/trogonengine/core/world":                   true,
		"github.com/trogonengine/agents/agentapi":              true,
		"github.com/trogonengine/editor/cmd/editor":            true,
		"github.com/trogonengine/editor/studio":                true,
		"github.com/trogonengine/editor/ui":                    true,
		"github.com/trogonengine/editor/document":              false,
		"github.com/trogonengine/playtest/experiment":          false,
		"github.com/trogonengine/waterworks/game/session":      true,
		"github.com/trogonengine/waterworks/cmd/game":          true,
		"github.com/trogonengine/waterworks/game/session.test": false,
		"github.com/trogonengine/waterworks/plugins/audio":     true,
		"github.com/trogonengine/waterworks/gameplay":          false,
		"github.com/trogonengine/waterworksx/game/session":     false,
		"github.com/trogonengine/render":                       true,
		"github.com/trogonengine/trogon/game/level":            true,
		"github.com/trogonengine/trogon/cmd/internal/walk":     true,
		"github.com/trogonengine/core":                         false,
		"github.com/trogonengine/core/contracts/world":         false,
		"github.com/trogonengine/trogon/cmdx":                  false,
		"github.com/trogonengine/render.test":                  false,
	} {
		if got := scopelint.InScope(path); got != want {
			t.Errorf("InScope(%q) = %v, want %v", path, got, want)
		}
	}
}

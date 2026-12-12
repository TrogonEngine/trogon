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
		"github.com/trogonengine/core/pool",
		"github.com/trogonengine/trogon/cmd/tool",
	)
}

func TestInScope(t *testing.T) {
	for path, want := range map[string]bool{
		"github.com/trogonengine/core/world":                   true,
		"github.com/trogonengine/core/tools/schemagen":         true,
		"github.com/trogonengine/core/contracts/world":         true,
		"github.com/trogonengine/core/script":                  false,
		"github.com/trogonengine/agents/proposal":              true,
		"github.com/trogonengine/playtest/experiment":          true,
		"github.com/trogonengine/waterworks/game/session":      true,
		"github.com/trogonengine/waterworks/cmd/game":          true,
		"github.com/trogonengine/waterworks/game/session.test": false,
		"github.com/trogonengine/waterworks/core":              true,
		"github.com/trogonengine/waterworksx/game/session":     false,
		"github.com/trogonengine/render":                       true,
		"github.com/trogonengine/trogon/cmd/headless":          true,
		"github.com/trogonengine/core/contracts/gfx":           true,
		"github.com/trogonengine/render/tools/gpugen":          true,
		"github.com/trogonengine/core":                         false,
		"github.com/trogonengine/core/vec":                     false,
		"github.com/trogonengine/trogon/corex":                 true,
		"github.com/trogonengine/trogon/plugins/x.test":        false,
		"example.com/other":                                    false,
	} {
		if got := tasklint.InScope(path); got != want {
			t.Errorf("InScope(%q) = %v, want %v", path, got, want)
		}
	}
}

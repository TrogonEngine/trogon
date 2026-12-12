package quarantinelint_test

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/tools/lint/quarantinelint"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestQuarantineLint(t *testing.T) {
	quarantinelint.Today = func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { quarantinelint.Today = time.Now })
	analysistest.Run(t, analysistest.TestData(), quarantinelint.Analyzer,
		"github.com/trogonengine/trogon/plugins/flaky",
		"github.com/trogonengine/waterworks/game/session",
	)
}

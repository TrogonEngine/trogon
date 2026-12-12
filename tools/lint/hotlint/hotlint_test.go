package hotlint_test

import (
	"testing"

	"github.com/trogonengine/trogon/tools/lint/hotlint"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestHot(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), hotlint.Analyzer, "hot", "cold")
}

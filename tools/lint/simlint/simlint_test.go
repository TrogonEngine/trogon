package simlint_test

import (
	"testing"

	"github.com/trogonengine/trogon/tools/lint/simlint"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestSimPackage(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), simlint.Analyzer, "simpkg", "scripts")
}

func TestFixedUpdateSystems(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), simlint.Analyzer, "sysreg")
}

func TestSimdImport(t *testing.T) {
	t.Setenv("GOEXPERIMENT", "simd")
	analysistest.Run(t, analysistest.TestData(), simlint.Analyzer, "simdpkg")
}

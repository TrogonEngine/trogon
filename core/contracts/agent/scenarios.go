package agent

// The scenario methods (blueprint §10, M5.4).
const (
	MethodTestRun  = "test.run"
	MethodTestSave = "test.save"
)

// scenarioMethods are listed by [Methods].
func scenarioMethods() []MethodInfo {
	return []MethodInfo{
		{MethodTestRun, AccessRead, false, "Run saved scenarios by name, or one inline scenario, as the Go runner does; check_fault also runs each mutation."},
		{MethodTestSave, AccessFiles, true, "Save a scenario to the corpus after it passes and fails under its own mutation; replace overwrites."},
	}
}

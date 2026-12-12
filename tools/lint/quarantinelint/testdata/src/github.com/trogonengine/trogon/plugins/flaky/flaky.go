package flaky

import "testing"

// Helper skips are not in a test file, so they are not checked.
func Helper(t *testing.T) { t.Skip("flaky helper") }

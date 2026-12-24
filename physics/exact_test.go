package physics_test

import (
	"testing"

	"github.com/trogonengine/core/exact/exacttest"
)

// The same step gives the same bits on every processor.
func TestSameOnEveryProcessor(t *testing.T) {
	exacttest.Check(t, []string{".", "./flat", "./ragdoll"})
}

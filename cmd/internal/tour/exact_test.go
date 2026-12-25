package tour_test

import (
	"testing"

	"github.com/trogonengine/trogon/core/exact/exacttest"
)

// The tour ends with the same state hash on every processor.
func TestSameOnEveryProcessor(t *testing.T) {
	// The tree is only drawn.
	exacttest.Check(t, []string{"."}, "github.com/trogonengine/trogon/cmd/internal/tour.tree")
}

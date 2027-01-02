package exact_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// The simulation's part of core gives the same bits on every processor.
func TestSimulation(t *testing.T) {
	exacttest.Check(t, []string{"..", ".", "../vec", "../store", "../gameplay", "../contracts/world", "../contracts/physics"},
		"github.com/trogonengine/trogon/foundation/core/contracts/world.shearResidual") // a report
}

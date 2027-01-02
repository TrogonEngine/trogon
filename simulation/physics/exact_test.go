package physics_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// The same step gives the same bits on every processor.
func TestSameOnEveryProcessor(t *testing.T) {
	exacttest.Check(t, []string{".", "./cloth", "./flat", "./marine", "./ragdoll", "./rigid"},
		// These only draw.
		"github.com/trogonengine/trogon/simulation/physics/marine.Catenary",
		"github.com/trogonengine/trogon/simulation/physics/rigid.Debris.Append",
		"github.com/trogonengine/trogon/simulation/physics/rigid.Fragment.MeshData")
}

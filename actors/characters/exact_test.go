package characters_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// The same cursor gives the same bits on every processor.
func TestSameOnEveryProcessor(t *testing.T) {
	const presence = "github.com/trogonengine/trogon/actors/characters/presence."
	exacttest.Check(t, []string{".", "./getup", "./presence"},
		// These only draw, or refuse a skeleton that is far from right.
		presence+"(*drawer).", presence+"matrix", presence+"inverse", presence+"mulAffine", presence+"size", presence+"checkTransform")
}

package crowd_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// The crowd ends with the same state hash on every processor.
func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }

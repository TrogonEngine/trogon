package map2d

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }

package map2d

import (
	"testing"

	"github.com/trogonengine/trogon/core/exact/exacttest"
)

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }

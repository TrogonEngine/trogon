package worlds_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// The same seed gives the same ground, and the same entities on it, on every
// processor. What only draws the ground may differ.
func TestSameOnEveryProcessor(t *testing.T) {
	const terrain = "github.com/trogonengine/trogon/environment/worlds/terrain."
	exacttest.Check(t, []string{".", "./terrain", "./terrain/internal/land", "github.com/trogonengine/trogon/environment/procedural/..."},
		terrain+"init", terrain+"(*drawer).", terrain+"(*Config).groundTexture", terrain+"spots", terrain+"encode", terrain+"texcoord")
}

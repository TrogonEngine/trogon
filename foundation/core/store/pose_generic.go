//go:build !amd64 || purego || race || msan || asan

package store

import (
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// sameBits distinguishes signed zero and compares NaNs by their bits.
func sameBits(a, b *world.GlobalTransform) bool {
	return sameVec(&a.Position, &b.Position) && sameVec(&a.Scale, &b.Scale) && sameVec(&a.Rotation.V, &b.Rotation.V) &&
		math.Float32bits(a.Rotation.W) == math.Float32bits(b.Rotation.W)
}

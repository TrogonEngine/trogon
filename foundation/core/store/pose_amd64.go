//go:build amd64 && !purego && !race && !msan && !asan

package store

import "github.com/trogonengine/trogon/foundation/core/contracts/world"

// sameBits checks all ten float32 bit patterns, including the signs of
// zeros and the payloads of NaNs. The assembly uses only baseline SSE2.
//
//go:noescape
func sameBits(a, b *world.GlobalTransform) bool

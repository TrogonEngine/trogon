package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// CPU conversion only. Excludes waiting on the device and copying texture data.
func BenchmarkHDR10Decode(b *testing.B) {
	const pixels = 1920 * 1080
	src := make([]uint32, pixels)
	dst := make([]mgl32.Vec4, pixels)
	for i := range src {
		src[i] = uint32(i) * 2654435761
	}
	b.ReportAllocs()
	for b.Loop() {
		for i, v := range src {
			dst[i] = decodeHDR10(v)
		}
	}
}

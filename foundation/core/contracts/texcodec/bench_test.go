package texcodec

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// BenchmarkEncode measures encoder speed on a 256x256 image (the bird
// and the scene, tiled), in megatexels a second.
func BenchmarkEncode(b *testing.B) {
	bird, scene := loadPNG(b, "bird.png"), loadPNG(b, "scene.png")
	const n = 256
	pix := make([]byte, 4*n*n)
	for y := range n {
		for x := range n {
			src := bird
			if (x/128+y/128)%2 == 1 {
				src = scene
			}
			copy(pix[4*(y*n+x):], src.pix[4*((y%128)*128+x%128):][:4])
		}
	}
	for _, f := range []gfx.TextureFormat{gfx.FormatETC2RGB8Unorm, gfx.FormatETC2RGBA8Unorm, gfx.FormatEACRG11Unorm, gfx.FormatASTC4x4Unorm, gfx.FormatASTC6x6Unorm, gfx.FormatASTC8x8Unorm} {
		b.Run(f.String(), func(b *testing.B) {
			b.SetBytes(4 * n * n)
			for b.Loop() {
				if _, err := Encode(f, pix, n, n); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(n*n*b.N)/b.Elapsed().Seconds()/1e6, "Mtexel/s")
		})
	}
}

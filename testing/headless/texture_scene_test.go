//go:build !nullbackend

package headless

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The last panel samples a BC5 normal. Expanding its two channels into an
// RGBA texture must keep the same lighting as the compressed upload.
func TestTextureSceneDecodedNormals(t *testing.T) {
	capture := func(scene string) []byte {
		t.Helper()
		res, err := RenderScene(Options{Backend: gfx.BackendSoftware, Width: 256, Height: 144, Scene: scene})
		if err != nil {
			t.Fatal(err)
		}
		if res.Shutdown != nil {
			t.Fatal(res.Shutdown)
		}
		return res.Image.Pix
	}
	packed := capture("textures")
	decoded := capture("textures-rgba8")
	for i, x := range packed {
		// Interpolation in compressed and expanded texels can round differently.
		if d := int(x) - int(decoded[i]); d < -8 || d > 8 {
			t.Fatalf("pixel (%d, %d) channel %d: packed %d, decoded %d", i/4%256, i/4/256, i%4, x, decoded[i])
		}
	}
}

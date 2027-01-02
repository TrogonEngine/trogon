package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestPanoramaFilter(t *testing.T) {
	const w, h = 64, 32
	for _, xy := range [][3]int{{-1, 7, 7*w + w - 1}, {0, -1, w / 2}, {1, h, (h-1)*w + w/2 + 1}, {w, -2, w + w/2}} {
		if ReferenceIndex(xy[0], xy[1], w, h, true) != xy[2] || ReferenceIndex(xy[0], xy[1], w, h, false) != -1 {
			t.Fatal(xy)
		}
	}
	p := ReferencePreview{width: w, height: h, panorama: true, pixels: make([]previewPixel, w*h)}
	noise := make([]float32, w*h)
	for i := range noise {
		noise[i] = 1
	}
	for _, pair := range [][2]int{{0, w - 1}, {0, w / 2}, {(h - 1) * w, h*w - w/2}} {
		in, out := make([]mgl32.Vec3, w*h), make([]mgl32.Vec3, w*h)
		in[pair[0]][0] = 1
		p.filter(in, out, noise, 1, 1)
		if out[pair[1]][0] <= 0 {
			t.Fatal("disconnected tap", pair)
		}
	}
}

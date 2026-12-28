package virtualtexture

import (
	"image"
	"image/color"
	"testing"
)

func TestProjection(t *testing.T) {
	p, err := NewProjection(-1, -1, 2, 8)
	if err != nil {
		t.Fatal(err)
	}
	for _, y := range []float32{1, 3, 2} {
		p.Write([3][3]float32{{-1, y, -1}, {1, y, -1}, {-1, y, 1}}, func([3]float32) color.NRGBA { return color.NRGBA{R: uint8(y * 60), A: 255} })
	}
	if c, h, ok := p.Sample(-.5, -.5); !ok || h != 3 || c.R != 180 {
		t.Fatal(c, h, ok)
	}
	if _, _, ok := p.Sample(.9, .9); ok {
		t.Fatal("uncovered point")
	}
	if _, err := New(Config{Tile: 4, Pages: 2, Side: 2, Read: p.Read}); err != nil {
		t.Fatal(err)
	}
	tile := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
	if err := p.Read(Page{X: 1}, tile); err != nil || tile.NRGBAAt(-1, 0).R != 180 {
		t.Fatal(err, tile.NRGBAAt(-1, 0))
	}
	p.Clear()
	if _, _, ok := p.Sample(-.5, -.5); ok {
		t.Fatal("stale")
	}
}

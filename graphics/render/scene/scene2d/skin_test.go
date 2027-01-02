package scene2d

import (
	"image"
	"image/color"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
)

func TestWeightedSprite(t *testing.T) {
	v := make([]SkinVertex, 3)
	for i, p := range []mgl32.Vec2{{0, 0}, {8, 0}, {0, 8}} {
		v[i].Weights = [4]float32{1, 1}
		v[i].Bones[1] = 1
		v[i].Local[0], v[i].Local[1] = p, p
		v[i].UV = p.Mul(.125)
	}
	shift := mgl32.Ident3()
	shift[6] = 24
	m, err := Skin(v, []uint32{0, 1, 2}, []mgl32.Mat3{mgl32.Ident3(), shift})
	if err != nil {
		t.Fatal(err)
	}
	scene := Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{{Mesh: m, Rect: Rect{0, 0, 8, 8}, Color: yellow}}}
	if scene.Hit(13, 1) != 0 || scene.Hit(17, 6) != -1 {
		t.Fatal("picking missed the posed triangle")
	}
	img := newStage(t, 32, 16).draw("skin", &scene, nil)
	if img.NRGBAAt(13, 1) != yellow || img.NRGBAAt(17, 6) == yellow {
		t.Fatal("incorrect skinned coverage", img.NRGBAAt(13, 1), img.NRGBAAt(17, 6))
	}
	if _, err := Skin(v, []uint32{0, 1, 2}, []mgl32.Mat3{shift}); err == nil {
		t.Fatal("invalid bone accepted")
	}
}
func TestIsometricDepth(t *testing.T) {
	s := newStage(t, 64, 64)
	m, err := map2d.New(1, 1, 16, map2d.Sheet{Tile: [2]int{16, 16}})
	if err != nil {
		t.Fatal(err)
	}
	m.Grid = map2d.Isometric
	m.Set(0, map2d.Point{}, 0)
	red := color.NRGBA{255, 0, 0, 255}
	sc := Scene{SortY: true, Camera: Camera{Scale: 1}, TileMaps: []TileMap{{Map: m, Y: 32, Texture: s.sheet(tilesOf(16, 16, flat(red)), false), Size: image.Pt(16, 16)}}, Sprites: []Sprite{{Rect: Rect{0, 8, 16, 20}, Color: yellow}}}
	for _, test := range []struct {
		height float32
		want   color.NRGBA
	}{{20, red}, {32, yellow}} {
		sc.Sprites[0].Rect.H = test.height
		if got := s.draw("sort", &sc, nil).NRGBAAt(8, 24); got != test.want {
			t.Fatalf("height %g: %v, want %v", test.height, got, test.want)
		}
	}
}

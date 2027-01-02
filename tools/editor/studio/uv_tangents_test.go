package studio

import "testing"

// The green of a normal map points up an upright picture, whose V runs down.
func TestUVTangentsPointUpThePicture(t *testing.T) {
	at := [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}
	normals := [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}}
	for _, got := range uvTangents(at, normals, [][2]float32{{0, 1}, {1, 1}, {0, 0}}, []uint32{0, 1, 2}) {
		if want := [4]float32{1, 0, 0, 1}; got != want {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}

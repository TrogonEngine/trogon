package cloth

import "testing"

func TestClothContacts(t *testing.T) {
	points := []V{{0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {4, 0, 0}}
	Project(points, []bool{true, false, false, false}, []Link{{0, 3, 1, 1}}, nil, nil, .1, 6)
	if points[0] != (V{}) || points[3][0] != 1 || points[1].Sub(points[2]).Len() < .099 {
		t.Fatal(points)
	}
	points = []V{{0, 0, 0}, {0, .5, 0}, {0, 1.02, 0}}
	Project(points, []bool{true, false, false}, nil, nil, []Capsule{{V{}, V{0, 1, 0}, .15}}, 0, 2)
	if points[0] != (V{}) || points[1][2] > -.149 || points[2][1] < 1.149 {
		t.Fatal(points)
	}
}
func TestRelativeAir(t *testing.T) {
	for _, sign := range []float32{-1, 1} {
		y := Advect(V{}, V{}, V{0, 0, sign}, V{0, 0, 2}, V{}, .1, 1, 0)
		if y[2] < .039 || y[2] > .041 {
			t.Fatal(y)
		}
	}
}

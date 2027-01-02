//go:build !js

package subdiv

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// The fixture only contains OpenSubdiv output. No engine-generated
// geometry is used as a baseline.
func TestOpenSubdiv(t *testing.T) {
	var tests map[string]struct {
		Points, Expected [][3]float64
		Faces            [][]int
		Scheme, Boundary string
		Levels           int
		Smooth           bool
		Creases          [][3]float64
		Corners          [][2]float64
	}
	data, err := os.ReadFile("../../testdata/subdivision.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &tests); err != nil || len(tests) != 11 {
		t.Fatal(err, len(tests))
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			cage := Cage{Vertices: len(test.Points), Faces: test.Faces, Corners: map[int]float64{}, Creases: map[Edge]float64{}}
			for _, c := range test.Corners {
				cage.Corners[int(c[0])] = c[1]
			}
			for _, c := range test.Creases {
				cage.Creases[Pair(int(c[0]), int(c[1]))] = c[2]
			}
			opt := Options{Levels: test.Levels, Scheme: test.Scheme, Boundary: test.Boundary, SmoothTriangles: test.Smooth, MaxTriangles: 4096}
			p, err := Build(t.Context(), cage, opt)
			if err != nil {
				t.Fatal(err)
			}
			var src []float64
			for _, point := range test.Points {
				src = append(src, point[:]...)
			}
			dst := p.Apply(src, 3, false)
			seen := map[int]bool{}
			var peak float64
			for i, face := range p.Faces {
				if p.Hidden[p.Parent[i]] {
					continue
				}
				for _, v := range face {
					if seen[v] {
						continue
					}
					if len(seen) >= len(test.Expected) {
						t.Fatal("unexpected vertex")
					}
					got := [3]float64(dst[3*v:])
					want := test.Expected[len(seen)]
					for j, x := range got {
						e := math.Abs(x - want[j])
						if !(e < 1e-6) {
							t.Fatalf("vertex %d, got %v want %v", len(seen), got, want)
						}
						peak = max(peak, e)
					}
					seen[v] = true
				}
			}
			if len(seen) != len(test.Expected) {
				t.Fatal(len(seen), len(test.Expected))
			}
			t.Logf("%d OpenSubdiv positions, maximum axis error %.8g", len(seen), peak)
		})
	}
}

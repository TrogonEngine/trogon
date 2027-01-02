package primitives

import (
	"math"
	"testing"

	gg "github.com/trogonengine/canvas"
)

func TestFirstPart(t *testing.T) {
	for d, all := range map[string]float64{
		"M0 0 H10 V10 H0 Z": 40, "M0 0 H10 M0 5 H30": 40,
		"M0 0 H10 V10 Z H5": 25 + math.Sqrt(200), "M0 0 H10 V10 Z M3 3 H6 V6 Z": 26 + math.Sqrt(200) + math.Sqrt(18),
		"M0 0 Q5 0 10 0 C20 0 20 0 30 0": 30, "M0 10 A10 10 0 0 0 20 10": 10 * math.Pi,
	} {
		path, err := parsePath(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []float64{.1, .5, .9, 1} {
			if got := firstPart(path, part).Length(.001); math.Abs(got-all*part) > all*.01 {
				t.Errorf("%s: %v of %v is %v", d, part, all, got)
			}
		}
	}
	if firstPart(gg.NewPath(), .5).NumVerbs() != 0 {
		t.Error("nothing has a part")
	}
}

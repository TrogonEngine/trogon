package inspector

import (
	"math"
	"strings"
	"testing"
)

func TestNumber(t *testing.T) {
	for input, want := range map[string]float32{"1,25": 1.25, "2*3": 6, " 1 + 2*3 ": 7, "-(1,5 + .5)/2": -1, "1e-2": .01, "4/2/2": 1} {
		got, err := Number(input, -10, 10, "m")
		if err != nil || got != want {
			t.Fatal(input, got, err)
		}
	}
	for _, bad := range []string{"", "nan", "inf", "1e40", "4/0", "0/0", "1/ (1/0)", "(1+3", "1,2,3", "1 2", "1+", "*", "1\x00", "2**3"} {
		if _, err := Number(bad, -math.MaxFloat32, math.MaxFloat32, "m"); err == nil || !strings.Contains(err.Error(), "m") {
			t.Fatal(bad, err)
		}
	}
	if _, err := Number("-10.01", -10, 10, "m"); err == nil {
		t.Fatal("below range")
	}
}

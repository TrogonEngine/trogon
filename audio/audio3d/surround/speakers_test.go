package surround

import (
	"github.com/trogonengine/trogon/audio/audio3d"
	"math"
	"slices"
	"testing"
)

func makePanner(t *testing.T, l Layout) *Panner {
	t.Helper()
	p, err := New(l)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestSpeakerPositions(t *testing.T) {
	for _, tc := range []struct {
		layout Layout
		order  []string
		angles []float64
	}{
		{Quad, []string{"FL", "FR", "BL", "BR"}, []float64{-45, 45, -135, 135}},
		{Surround51, []string{"FL", "FR", "FC", "LFE", "SL", "SR"}, []float64{-30, 30, 0, 0, -110, 110}},
		{Surround71, []string{"FL", "FR", "FC", "LFE", "BL", "BR", "SL", "SR"}, []float64{-30, 30, 0, 0, -150, 150, -90, 90}},
		{Surround714, []string{"FL", "FR", "FC", "LFE", "BL", "BR", "SL", "SR", "TFL", "TFR", "TBL", "TBR"}, []float64{-30, 30, 0, 0, -150, 150, -90, 90, -45, 45, -135, 135}},
	} {
		p := makePanner(t, tc.layout)
		if p.Channels() != len(tc.order) || p.Channel(-1) != "" || p.Channel(len(tc.order)) != "" {
			t.Fatal("layout")
		}
		for i, label := range tc.order {
			if p.Channel(i) != label {
				t.Fatalf("%d %d got %s want %s", tc.layout, i, p.Channel(i), label)
			}
			if label == "LFE" {
				continue
			}
			p.Reset()
			b := make([]float32, p.Channels())
			c := audio3d.Cue{Gain: 1, Azimuth: tc.angles[i] * radians}
			if i >= 8 {
				c.Elevation = math.Pi / 4
			}
			if err := p.Mix(b, []float32{1}, c); err != nil {
				t.Fatal(err)
			}
			for j, x := range b {
				want := 0.
				if i == j {
					want = 1
				}
				if math.Abs(float64(x)-want) > 1e-6 {
					t.Fatalf("speaker %s into %s level %v", label, p.Channel(j), x)
				}
			}
		}
	}
}
func TestPowerAndWrap(t *testing.T) {
	for layout := Quad; layout <= Surround714; layout++ {
		p := makePanner(t, layout)
		for el := -90; el <= 90; el += 5 {
			for az := -180; az <= 180; az++ {
				g := p.target(audio3d.Cue{Azimuth: float64(az) * radians, Elevation: float64(el) * radians, Gain: .75})
				sum := 0.
				for i, x := range g {
					if x < -1e-12 || (p.Channel(i) == "LFE" && x != 0) || (i >= p.Channels() && x != 0) {
						t.Fatal(layout, el, az, i, x)
					}
					sum += x * x
				}
				if math.Abs(sum-.75*.75) > 1e-12 {
					t.Fatal(layout, el, az, g, sum)
				}
			}
		}
		a := p.target(audio3d.Cue{Azimuth: -math.Pi, Gain: 1})
		b := p.target(audio3d.Cue{Azimuth: math.Pi, Gain: 1})
		if a != b {
			t.Fatal("rear wrap", a, b)
		}
	}
}
func TestZenithAndChange(t *testing.T) {
	p := makePanner(t, Surround714)
	var b [24]float32
	if err := p.Mix(b[:], []float32{1, 1}, audio3d.Cue{Elevation: math.Pi / 2, Azimuth: 2, Gain: 1}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b[:12], []float32{0, 0, 0, 0, 0, 0, 0, 0, .5, .5, .5, .5}) {
		t.Fatal(b)
	}
	if err := p.Mix(b[:], []float32{1, 1}, audio3d.Cue{Gain: 1}); err != nil {
		t.Fatal(err)
	}
	if b[2] != .5 || b[14] != 1 || b[8] != .75 || b[20] != .5 {
		t.Fatal(b)
	}
}
func TestInvalidAndAllocations(t *testing.T) {
	if _, err := New(42); err != ErrLayout {
		t.Fatal(err)
	}
	p := makePanner(t, Surround714)
	b := [12]float32{1, 2}
	if p.Mix(b[:], nil, audio3d.Cue{}) != audio3d.ErrBuffer || p.Mix(b[:], []float32{1}, audio3d.Cue{Gain: -1}) != audio3d.ErrCue || p.Mix(nil, nil, audio3d.Cue{}) != nil || b[0] != 1 {
		t.Fatal("invalid block")
	}
	var x [480]float32
	var y [480 * 12]float32
	if n := testing.AllocsPerRun(100, func() { _ = p.Mix(y[:], x[:], audio3d.Cue{Gain: .3, Elevation: .5}) }); n != 0 {
		t.Fatal(n)
	}
}

package film

import (
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestReadout(t *testing.T) {
	s, p := scene()
	for _, job := range []Job{{Readout: .1}, {Readout: math.NaN()}, {BandRows: -1}, {BandRows: 49}} {
		if err := s.Run(t.Context(), nil, p, t.TempDir(), job); err == nil || !strings.Contains(err.Error(), "rolling shutter") {
			t.Fatal(err)
		}
	}
	for y := range 48 {
		j := Job{Readout: .5 / s.FPS}
		a := j.scanDelay(s.FPS, y, 1, 48)
		j.Readout *= -1
		b := j.scanDelay(s.FPS, 47-y, 1, 48)
		if math.Abs(a-b) > 1e-8 || math.Abs(a-(float64(y)+.5)/96) > 1e-8 {
			t.Fatal(y, a, b)
		}
	}
}

// The rows that are read last in the frame before a cut do not show the shot
// after it.
func TestReadoutStopsAtCut(t *testing.T) {
	s, p := scene()
	s.Lens.Shutter = float32(1 / s.FPS)
	s.Tracks = []Track{
		{Kind: Camera, Keys: []Key{{0, mgl32.Vec4{}, false}, {2, mgl32.Vec4{50}, true}, {3, mgl32.Vec4{90}, true}}},
		{Kind: Actor, Keys: []Key{{0, mgl32.Vec4{0, 0, -4}, false}, {4, mgl32.Vec4{4, 0, -4}, false}}},
	}
	for _, readout := range []float64{1 / s.FPS, -1 / s.FPS} {
		job := Job{Readout: readout, Subframes: 4}
		for frame, eye := range []float32{0, 0, 50, 90, 90} {
			late := 0
			for y := range 48 {
				delay := job.scanDelay(s.FPS, y, 1, 48)
				for j, sample := range job.shutter(s) {
					at := s.exposure(frame, float64(frame)+delay+sample.offset)
					q, _, err := s.Sample(p, at)
					if err != nil {
						t.Fatal(err)
					}
					if got := q.Views[0].View.Inv().Col(3)[0]; mgl32.Abs(got-eye) > .01 {
						t.Fatalf("readout %g, frame %d, row %d: the camera is at %g, want %g", readout, frame, y, got, eye)
					}
					want := float64(frame) + delay + (float64(j)+.5)/4*min(1, float64(s.Lens.Shutter)*s.FPS)
					if at >= float64(frame+1) {
						late++
					}
					if cut := frame == 1 || frame == 2; at != want && !(cut && at < float64(frame+1) && want >= float64(frame+1)) {
						t.Fatalf("readout %g, frame %d, row %d: sampled at %g, want %g", readout, frame, y, at, want)
					}
				}
			}
			if cut := frame == 1 || frame == 2; cut != (late == 0) {
				t.Errorf("readout %g, frame %d: %d samples in the next frame", readout, frame, late)
			}
		}
	}
}

func TestExposureAcrossRetimedCut(t *testing.T) {
	s, p := scene()
	s.Tracks = []Track{
		{Kind: Camera, Keys: []Key{{Frame: 0}, {Frame: 2, Value: mgl32.Vec4{50}, Cut: true}}},
		{Kind: Retime, Keys: []Key{{Frame: 0}, {Frame: 1, Value: mgl32.Vec4{4}}, {Frame: 2}, {Frame: 3, Value: mgl32.Vec4{4}, Cut: true}}},
	}
	for _, tc := range []struct {
		frame         int
		at, want, eye float64
	}{
		{0, .25, .25, 0}, {0, .9, .5, 0}, {0, 2, .5, 0},
		{1, 1.9, 1.5, 50}, {1, .1, .5, 50}, {2, 1.2, 1.5, 0},
		{2, 3.1, 3, 0}, {3, 2.5, 3, 50},
	} {
		at := s.exposure(tc.frame, tc.at)
		q, _, err := s.Sample(p, at)
		if err != nil {
			t.Fatal(err)
		}
		eye := q.Views[0].View.Inv().Col(3)[0]
		if math.Abs(at-tc.want) > 1e-6 || math.Abs(float64(eye)-tc.eye) > .01 {
			t.Errorf("frame %d sampled %g at %g with camera %g, want time near %g with camera %g", tc.frame, tc.at, at, eye, tc.want, tc.eye)
		}
	}
}

func checkRollingShutter(t *testing.T, s Sequence, r *render.Renderer, p *gfx.FramePacket) {
	t.Helper()
	s.Tracks = []Track{
		{Kind: Camera, Keys: []Key{{0, mgl32.Vec4{-1}, false}, {1, mgl32.Vec4{1}, false}}},
		{Kind: Actor, Keys: []Key{{0, mgl32.Vec4{0, 0, -4}, false}}},
	}
	// The camera translates parallel to a post. Measure silhouette
	// centres on two sensor rows, independently of lighting and noise.
	skew := func(duration float64) float64 {
		job := Job{Samples: 1, Subframes: 1, Bounces: 1, BandRows: 5, Readout: duration / s.FPS}
		f, _, err := s.capture(t.Context(), r, p, job, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		center := func(y int) float64 {
			var sum, n int
			for x, p := range f.Pixels[y*f.Width : (y+1)*f.Width] {
				if p.Object > 0 {
					sum += x
					n++
				}
			}
			if n == 0 {
				t.Fatal("missing silhouette", y)
			}
			return float64(sum) / float64(n)
		}
		return center(30) - center(17)
	}
	global, down, up := skew(0), skew(.5), skew(-.5)
	t.Log("rolling shutter pixel skew", global, down, up)
	if global != 0 || down >= -1 || up <= 1 || math.Abs(up+down) > 1 {
		t.Fatal("incorrect scan timing")
	}
}

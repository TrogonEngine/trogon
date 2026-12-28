package film

import (
	"fmt"
	"math"
)

type shutterSample struct {
	offset, weight float64
}

// Keep a sample on the same side of each cut as the frame boundary.
// A cut key belongs to the following shot.
func (t Track) clipAtCut(frame, at float64) float64 {
	for _, key := range t.Keys {
		if !key.Cut {
			continue
		}
		cut := float64(key.Frame)
		if frame < cut && cut <= at {
			at = math.Nextafter(cut, frame)
		} else if at < cut && cut <= frame {
			at = cut
		}
	}
	return at
}

func (s Sequence) clipCamera(frame, at float64) float64 {
	for _, t := range s.Tracks {
		if t.Kind.camera() {
			at = t.clipAtCut(frame, at)
		}
	}
	return at
}

// exposure returns the output time for a weighted shutter sample including
// its scan delay. Camera keys are in source time, retime keys in output time.
func (s Sequence) exposure(i int, at float64) float64 {
	frame := float64(i)
	at = max(0, at)
	for _, t := range s.Tracks {
		if t.Kind != Retime {
			continue
		}
		at = t.clipAtCut(frame, at)
		// Retime can reverse at any integer key. Walk one interval at a
		// time so a sample cannot cross a cut and return to the same shot.
		for frame != at {
			end := min(frame+1, max(frame-1, at))
			a, _ := t.sample(frame)
			b, _ := t.sample(end)
			start, finish := float64(a[0]), float64(b[0])
			limit := s.clipCamera(start, finish)
			if limit != finish {
				// Invert just this part of the curve. Sample the same
				// float32 values as Sequence.Sample near the boundary.
				for range 60 {
					mid := (frame + end) / 2
					if mid == frame || mid == end {
						break
					}
					v, _ := t.sample(mid)
					if float64(v[0]) >= min(start, limit) && float64(v[0]) <= max(start, limit) {
						frame = mid
					} else {
						end = mid
					}
				}
				return frame
			}
			frame = end
		}
		return at
	}
	return s.clipCamera(frame, at)
}

func (job Job) validateShutter() error {
	if !(math.Abs(job.ShutterPhase) <= 1) {
		return fmt.Errorf("film: shutter phase must be within one exposure")
	}
	if len(job.ShutterResponse) == 0 {
		return nil
	}
	var total float64
	for _, w := range job.ShutterResponse {
		if !(w >= 0) {
			return fmt.Errorf("film: invalid shutter sensitivity")
		}
		total += w
	}
	if len(job.ShutterResponse) < 2 || !(total > 0 && !math.IsInf(total, 0)) {
		return fmt.Errorf("film: shutter response needs at least two finite values with positive total weight")
	}
	return nil
}

// Integrate the piecewise linear response and its first moment over
// each shutter bin. A short flash between two midpoints is still sampled.
func (job Job) shutter(s Sequence) []shutterSample {
	duration := min(1, float64(s.Lens.Shutter)*s.FPS)
	curve := job.ShutterResponse
	if len(curve) == 0 {
		curve = []float64{1, 1}
	}
	count := float64(job.Subframes)
	segments := float64(len(curve) - 1)
	var peak float64
	for _, v := range curve {
		peak = max(peak, v)
	}
	out := make([]shutterSample, 0, job.Subframes)
	for j := range job.Subframes {
		left, right := float64(j)/count, float64(j+1)/count
		var mass, moment float64
		for k := int(left * segments); k < len(curve)-1 && float64(k)/segments < right; k++ {
			a, b := max(left, float64(k)/segments), min(right, float64(k+1)/segments)
			if b <= a {
				continue
			}
			v, d := curve[k]/peak, (curve[k+1]-curve[k])/peak
			x, y := v+d*(a*segments-float64(k)), v+d*(b*segments-float64(k))
			mass += (b - a) * (x + y) / 2
			moment += (b - a) * ((2*a+b)*x + (a+2*b)*y) / 6
		}
		if mass > 0 {
			out = append(out, shutterSample{(job.ShutterPhase + moment/mass) * duration, mass})
		}
	}
	return out
}

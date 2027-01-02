package usd

import (
	"errors"
	"math"
	"sort"
	"strings"
)

// A repeated stage time describes a jump. Keep the left and right values
// distinct even after the viewer converts stage time to float32 seconds.
func (c *composer) orderKnots(knots []clipKnot) error {
	sort.SliceStable(knots, func(i, j int) bool { return knots[i].stage < knots[j].stage })
	for i, k := range knots {
		if !validClipTime(k.stage) || !validClipTime(k.local) {
			return errors.New("invalid clip knot")
		}
		if i == 0 || k.stage != knots[i-1].stage {
			continue
		}
		if i+1 < len(knots) && knots[i+1].stage == k.stage {
			return errors.New("more than two knots at a clip time")
		}
		left := c.before(k.stage)
		if i > 1 && left <= knots[i-2].stage {
			return errors.New("indistinguishable clip time knots")
		}
		knots[i-1].stage = left
		knots[i].jump = true
	}
	return nil
}

func (c *composer) before(stage float64) float64 {
	start := c.out.Root.Float("startTimeCode", 0)
	fps := rate(c.out.Root)
	t := float32((stage - start) / fps)
	left := start + float64(math.Nextafter32(t, float32(math.Inf(-1))))*fps
	if !validClipTime(left) || left >= stage {
		left = math.Nextafter(stage, math.Inf(-1))
	}
	return left
}

func (s *clipSet) local(t float64) float64 {
	k := s.knots
	if len(k) == 0 {
		return (t - s.anchor.time.offset) / s.anchor.time.scale
	}
	i := sort.Search(len(k), func(i int) bool { return k[i].stage >= t })
	if i == len(k) {
		return k[i-1].local
	}
	if i == 0 || k[i].stage == t {
		return k[i].local
	}
	a, b := k[i-1], k[i]
	return a.local + (b.local-a.local)*((t-a.stage)/(b.stage-a.stage))
}

// A clip contributes its activation sample, time-mapping knots and every
// source key inside a linear segment. Mixing happens between the resulting
// stage samples, even when adjacent samples came from different files.
func (c *composer) clipSamples(s *clipSet, src, key string, manifest Value) ([]Sample, error) {
	if err := c.spend(len(s.active)); err != nil {
		return nil, err
	}
	var out []Sample
	for i, part := range s.active {
		first, last := math.Inf(-1), math.Inf(1)
		if i > 0 {
			first = part.start
		}
		if i+1 < len(s.active) {
			last = s.active[i+1].start
		}
		var v Value
		if p := part.layer.Paths[src]; p != nil {
			v = p.Fields[key]
		}
		if len(out) >= 400000 {
			return nil, errors.New("excessive clip samples")
		}
		if len(v.Samples) == 0 {
			if manifest.HasDefault {
				out = append(out, manifest.sample(part.start))
			} else if !s.interpolate {
				out = append(out, Sample{Time: part.start, Blocked: true})
			}
			continue
		}
		if err := c.spend(len(v.Samples) + len(s.knots)); err != nil {
			return nil, err
		}
		// Retain exact source keys instead of round-tripping via an inverse
		// mapping, which can put a held array on the wrong side of a knot.
		keys := map[float64]float64{part.start: s.local(part.start)}
		if len(s.knots) == 0 {
			for _, sample := range v.Samples {
				t := s.anchor.time.stage(sample.Time)
				if t >= first && t < last {
					keys[t] = sample.Time
				}
			}
		} else {
			for j, b := range s.knots {
				if b.stage >= first && b.stage < last {
					keys[b.stage] = b.local
				}
				if j == 0 || b.jump || b.stage <= first {
					continue
				}
				a := s.knots[j-1]
				if a.stage >= last || b.local == a.local {
					continue
				}
				lo, hi := min(a.local, b.local), max(a.local, b.local)
				begin := sort.Search(len(v.Samples), func(k int) bool { return v.Samples[k].Time > lo })
				end := sort.Search(len(v.Samples), func(k int) bool { return v.Samples[k].Time >= hi })
				if err := c.spend(end - begin); err != nil {
					return nil, err
				}
				for _, sample := range v.Samples[begin:end] {
					t := a.stage + (b.stage-a.stage)*((sample.Time-a.local)/(b.local-a.local))
					if t >= first && t < last {
						keys[t] = sample.Time
					}
				}
			}
		}
		if len(out)+len(keys) > 400000 {
			return nil, errors.New("excessive clip samples")
		}
		for stage, t := range keys {
			if !validClipTime(stage) {
				return nil, errors.New("invalid stage time for clip sample")
			}
			sample, err := c.clipValue(v, t)
			if err != nil {
				return nil, err
			}
			sample.Time = stage
			out = append(out, sample)
		}
	}
	// A value block starts and ends with a step, even for attributes
	// whose ordinary keys use linear interpolation.
	sort.Slice(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	for i, n := 1, len(out); i < n; i++ {
		if out[i].Blocked == out[i-1].Blocked {
			continue
		}
		if t := c.before(out[i].Time); t > out[i-1].Time {
			if len(out) >= 400000 {
				return nil, errors.New("excessive clip sample blocks")
			}
			guard := out[i-1]
			guard.Time = t
			out = append(out, guard)
		}
	}
	return out, nil
}

func (c *composer) clipValue(v Value, t float64) (Sample, error) {
	s := v.Samples
	i := sort.Search(len(s), func(i int) bool { return s[i].Time >= t })
	if i == len(s) {
		return s[i-1], nil
	}
	if i == 0 || s[i].Time == t {
		return s[i], nil
	}
	a, b := s[i-1], s[i]
	if a.Blocked || b.Blocked || len(a.Numbers) == 0 || len(a.Numbers) != len(b.Numbers) {
		return a, nil
	}
	typ := strings.TrimSuffix(v.Type, "[]")
	if strings.HasPrefix(typ, "int") || strings.HasPrefix(typ, "uint") || typ == "bool" || typ == "uchar" {
		return a, nil
	}
	c.clipNumbers -= len(a.Numbers)
	if c.clipNumbers < 0 {
		return Sample{}, errors.New("clip interpolation budget exceeded")
	}
	f := (t - a.Time) / (b.Time - a.Time)
	values := make([]float64, len(a.Numbers))
	if strings.HasPrefix(typ, "quat") {
		if len(values)%4 != 0 {
			return Sample{}, errors.New("invalid clip quaternion array")
		}
		for j := 0; j < len(values); j += 4 {
			if err := clipSlerp(values[j:j+4], a.Numbers[j:j+4], b.Numbers[j:j+4], f); err != nil {
				return Sample{}, err
			}
		}
	} else {
		for j, x := range a.Numbers {
			values[j] = (1-f)*x + f*b.Numbers[j]
		}
	}
	return Sample{Numbers: values}, nil
}

func clipSlerp(dst, a, b []float64, t float64) error {
	var dot, aa, bb float64
	for i := range dst {
		aa += a[i] * a[i]
		bb += b[i] * b[i]
		dot += a[i] * b[i]
	}
	if aa == 0 || bb == 0 {
		return errors.New("zero clip quaternion")
	}
	sign := 1.0
	if dot < 0 {
		dot, sign = -dot, -1
	}
	angle := math.Acos(min(1, dot/math.Sqrt(aa*bb)))
	x, y := 1-t, t
	if angle > 1e-8 {
		x = math.Sin(x*angle) / math.Sin(angle)
		y = math.Sin(y*angle) / math.Sin(angle)
	}
	for i := range dst {
		dst[i] = x*a[i]/math.Sqrt(aa) + sign*y*b[i]/math.Sqrt(bb)
	}
	return nil
}

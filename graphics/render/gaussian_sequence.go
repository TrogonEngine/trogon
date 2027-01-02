package render

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// GaussianKey identifies the same points in any order. IDs are also
// Billboard.MotionID values and must be unique within the frame.
type GaussianKey struct {
	Seconds float64
	IDs     []uint64
	Cloud   []Gaussian
}

// GaussianSequence owns an immutable copy of keyed Gaussians, sorted
// into the first key's identity order. Sampling has no playback cursor.
type GaussianSequence struct {
	times  []float64
	ids    []uint64
	keys   [][]Gaussian
	period float64
}

// NewGaussianSequence accepts strictly increasing keys starting at zero.
// Zero period clamps playback. A period beyond the final key interpolates
// back to the first. A point can appear or disappear using zero opacity.
func NewGaussianSequence(keys []GaussianKey, period float64) (*GaussianSequence, error) {
	if len(keys) < 2 || keys[0].Seconds != 0 || len(keys[0].IDs) == 0 || math.IsNaN(period) || math.IsInf(period, 0) ||
		period < 0 || period > 0 && period <= keys[len(keys)-1].Seconds {
		return nil, fmt.Errorf("render: invalid Gaussian animation times or empty sequence")
	}
	s := &GaussianSequence{period: period, ids: slices.Clone(keys[0].IDs)}
	order := make(map[uint64]int, len(s.ids))
	for i, id := range s.ids {
		order[id] = i
	}
	seen := make([]bool, len(s.ids))
	for i, key := range keys {
		if math.IsNaN(key.Seconds) || math.IsInf(key.Seconds, 0) || i > 0 && key.Seconds <= s.times[i-1] || len(key.IDs) != len(s.ids) || len(key.Cloud) != len(s.ids) {
			return nil, fmt.Errorf("render: invalid Gaussian key %d", i)
		}
		clear(seen)
		frame := make([]Gaussian, len(s.ids))
		for j, id := range key.IDs {
			k, ok := order[id]
			if id == 0 || !ok || seen[k] {
				return nil, fmt.Errorf("render: invalid or repeated Gaussian ID %d at key %d", id, i)
			}
			seen[k] = true
			g := key.Cloud[j]
			if _, err := g.billboard(); err != nil {
				return nil, fmt.Errorf("render: key %d, Gaussian %d: %w", i, id, err)
			}
			if i > 0 {
				base := s.keys[0][k]
				if len(base.SH) != len(g.SH) || (base.Material == nil) != (g.Material == nil) {
					return nil, fmt.Errorf("render: Gaussian %d changed attributes at key %d", id, i)
				}
			}
			if len(g.SH) > 0 {
				if err := validateSH(g.SH); err != nil {
					return nil, err
				}
				g.SH = slices.Clone(g.SH)
			}
			if g.Rotation == (mgl32.Quat{}) {
				g.Rotation = mgl32.QuatIdent()
			}
			g.Rotation = g.Rotation.Normalize()
			if g.Material != nil {
				m := *g.Material
				m.Normal = m.Normal.Normalize()
				g.Material = &m
			}
			frame[k] = g
		}
		s.times = append(s.times, key.Seconds)
		s.keys = append(s.keys, frame)
	}
	return s, nil
}

func (s *GaussianSequence) segment(seconds float64) (int, int, float32) {
	if s.period > 0 {
		seconds = math.Mod(seconds, s.period)
		if seconds < 0 {
			seconds += s.period
		}
	}
	j := sort.Search(len(s.times), func(i int) bool { return s.times[i] > seconds })
	if j == 0 {
		return 0, 0, 0
	}
	i := j - 1
	end := s.period
	if j < len(s.times) {
		end = s.times[j]
	} else if s.period == 0 {
		return i, i, 0
	} else {
		j = 0
	}
	return i, j, float32((seconds - s.times[i]) / (end - s.times[i]))
}

// Interpolate principal variances in the rotating local frame. This
// keeps covariance positive without inflating a rotating thin ribbon.
func interpolateSplat(a, b Gaussian, t float32, bands *[16]mgl32.Vec3, surface *gfx.GaussianMaterial) Gaussian {
	if t == 0 {
		return a
	}
	if t == 1 {
		return b
	}
	u := 1 - t
	g := Gaussian{
		Position: a.Position.Mul(u).Add(b.Position.Mul(t)),
		Color:    a.Color.Mul(u).Add(b.Color.Mul(t)),
		Rotation: mgl32.QuatSlerp(a.Rotation, b.Rotation, t),
	}
	for k := range 3 {
		x, y := float64(a.Scale[k]), float64(b.Scale[k])
		g.Scale[k] = float32(math.Sqrt(x*x*(1-float64(t)) + y*y*float64(t)))
	}
	g.SH = bands[:len(a.SH)]
	for i := range g.SH {
		g.SH[i] = a.SH[i].Mul(u).Add(b.SH[i].Mul(t))
	}
	if a.Material != nil {
		x, y := a.Material, b.Material
		n := x.Normal.Mul(u).Add(y.Normal.Mul(t))
		if x.Normal.Dot(y.Normal) < -.9999 {
			// Antipodal normals need an explicit axis at the midpoint.
			tangent := x.Normal.Cross(mgl32.Vec3{1, 0, 0})
			if tangent.LenSqr() < 1e-6 {
				tangent = x.Normal.Cross(mgl32.Vec3{0, 1, 0})
			}
			n = n.Add(tangent.Normalize().Mul(4 * t * u))
		}
		surface.Normal = n.Normalize()
		surface.Diffuse = x.Diffuse.Mul(u).Add(y.Diffuse.Mul(t))
		surface.Roughness = u*x.Roughness + t*y.Roughness
		g.Material = surface
	}
	return g
}

// Append samples the sequence at an absolute time, in seconds. Looping,
// reverse playback and random-access scrubbing use the same interpolation.
func (s *GaussianSequence) Append(p *gfx.FramePacket, seconds float64) error {
	if p == nil || s == nil || len(s.times) < 2 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return fmt.Errorf("render: invalid Gaussian playback time or target")
	}
	a, b, t := s.segment(seconds)
	start, sh, mats := len(p.Billboards), len(p.GaussianSH), len(p.GaussianMaterials)
	p.Billboards = slices.Grow(p.Billboards, len(s.ids))
	var bands [16]mgl32.Vec3
	var surface gfx.GaussianMaterial
	for i, id := range s.ids {
		g := interpolateSplat(s.keys[a][i], s.keys[b][i], t, &bands, &surface)
		if g.Color[3] <= 0 {
			continue
		}
		if err := AppendGaussians(p, []Gaussian{g}); err != nil {
			p.Billboards, p.GaussianSH, p.GaussianMaterials = p.Billboards[:start], p.GaussianSH[:sh], p.GaussianMaterials[:mats]
			return err
		}
		q := &p.Billboards[len(p.Billboards)-1]
		q.MotionID = id
		q.Seconds = float32(max(-math.MaxFloat32, min(math.MaxFloat32, seconds)))
	}
	return nil
}

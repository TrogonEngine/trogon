package dynamicgi

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Each record describes one convex region in local coordinates. Cloud
// decks use a slab (kind 3) and optional coarse weather coverage.
type probeMedium struct {
	inverse                              mgl32.Mat4
	source                               mgl32.Vec3
	density, edge, falloff, scale, limit float32
	kind                                 uint32
	weather                              *weather.CloudMap
	version                              uint64
	repeat                               bool
}

func probeMedia(dst []probeMedium, p *gfx.FramePacket, sky skyLighting, sun gfx.DirectionalLight) []probeMedium {
	if len(p.FogVolumes) == 0 && p.Environment.Clouds.Density <= 0 && p.Environment.CloudCover.Map == nil && p.Environment.UpperCloudCover.Map == nil {
		return dst
	}
	// Single isotropic scatter from both hemispheres plus the directional
	// source. Sun intensity follows the diffuse convention in world.direct.
	light := sky.radiance(mgl32.Vec3{0, 1, 0}).Add(sky.radiance(mgl32.Vec3{0, -1, 0})).Mul(.5).Add(sun.Color.Mul(.25))
	for i := range p.FogVolumes {
		if len(dst) >= weather.MaxFogVolumes {
			break
		}
		f := &p.FogVolumes[i]
		if f.Density <= 0 || !f.Valid() {
			continue
		}
		scale := f.Transform.Col(1).Vec3().Len()
		if f.Transform.Det() == 0 {
			continue
		}
		l := light
		for j := range p.Lights {
			lamp := &p.Lights[j]
			if lamp.Volumetric <= 0 {
				continue
			}
			d2 := lamp.Position.Sub(f.Transform.Col(3).Vec3()).LenSqr()
			if d2 < reach2(lamp) {
				l = l.Add(lamp.Color.Mul(lamp.Volumetric * lamp.Intensity * .25 / max(.01, d2)))
			}
		}
		dst = append(dst, probeMedium{inverse: f.Transform.Inv(), kind: uint32(f.Shape), density: f.Density, source: product(f.Color, l), edge: f.Edge, falloff: f.Falloff, scale: scale, limit: 1e6})
	}
	for _, cover := range [...]weather.CloudCover{p.Environment.CloudCover, p.Environment.UpperCloudCover} {
		if cover.Map == nil || cover.Validate() != nil {
			continue
		}
		c := cover.Resolved()
		center := c.Center.Add(c.Offset)
		inv := mgl32.Scale3D(1/c.Size[0], 1/c.Thickness, 1/c.Size[1]).Mul4(mgl32.Translate3D(-center[0], -c.Base-.5*c.Thickness, -center[1]))
		dst = append(dst, probeMedium{inverse: inv, source: light, density: c.Density, kind: 3, limit: c.Distance, weather: c.Map, version: c.Map.Version, repeat: c.Repeat})
	}
	c := p.Environment.Clouds
	if c.Thickness > 0 && c.Density > 0 && c.Coverage > 0 && finite(c.Thickness+c.Density+c.Coverage+c.BaseHeight+c.Distance) {
		inv := mgl32.Scale3D(1, 1/c.Thickness, 1).Mul4(mgl32.Translate3D(0, -c.BaseHeight-.5*c.Thickness, 0))
		limit := c.Distance
		if limit <= 0 {
			limit = 60000
		}
		dst = append(dst, probeMedium{inverse: inv, source: light, density: c.Density * min(1, c.Coverage), kind: 3, limit: limit, repeat: true})
	}
	return dst
}

func (m *probeMedium) optical(o, d mgl32.Vec3, limit float32) float32 {
	a := m.inverse.Mul4x1(o.Vec4(1)).Vec3()
	b := m.inverse.Mul4x1(d.Vec4(0)).Vec3()
	lo, hi := float32(0), min(m.limit, limit)
	for j, x := range a {
		if m.kind == 3 && m.repeat && j != 1 {
			continue
		}
		if abs(b[j]) < 1e-10 {
			if abs(x) > .5 {
				return 0
			}
			continue
		}
		t, u := (-.5-x)/b[j], (.5-x)/b[j]
		lo, hi = max(lo, min(t, u)), min(hi, max(t, u))
	}
	if hi <= lo {
		return 0
	}
	if m.kind == 1 || m.kind == 2 {
		q, v := a, b
		if m.kind == 2 {
			q[1], v[1] = 0, 0
		}
		aa, bb, cc := v.Dot(v), q.Dot(v), q.Dot(q)-.25
		if aa < 1e-20 {
			if cc > 0 {
				return 0
			}
		} else {
			disc := bb*bb - aa*cc
			if disc <= 0 {
				return 0
			}
			root := float32(math.Sqrt(float64(disc)))
			lo, hi = max(lo, (-bb-root)/aa), min(hi, (-bb+root)/aa)
		}
	}
	if hi <= lo {
		return 0
	}
	mid := a.Add(b.Mul((lo + hi) * .5))
	tau := (hi - lo) * m.density
	if w := m.weather; w != nil {
		coord := func(x float32, n int) int {
			u := x + .5
			if m.repeat {
				u -= float32(math.Floor(float64(u)))
			}
			return min(n-1, max(0, int(u*float32(n))))
		}
		idx := coord(mid[0], w.Width) + w.Width*coord(mid[2], w.Height)
		tau *= float32(w.Texels[4*idx]) / 255
	}
	if m.falloff > 0 {
		tau *= float32(math.Exp(float64(-m.falloff * max(0, mid[1]+.5) * m.scale)))
	}
	if m.edge > 0 {
		tau *= min(1, (hi-lo)*.5/m.edge)
	}
	return tau
}

// Sum optical depth so overlapping volumes are independent of packet
// order. Mix their source functions by extinction along the segment.
func (w *world) mediumSegment(o, d mgl32.Vec3, limit float32) (mgl32.Vec3, float32) {
	var sum mgl32.Vec3
	var depth float32
	for i := range w.media {
		m := &w.media[i]
		tau := min(80, m.optical(o, d, limit))
		depth += tau
		sum = sum.Add(m.source.Mul(tau))
	}
	if depth <= 0 {
		return mgl32.Vec3{}, 1
	}
	tr := float32(math.Exp(float64(-depth)))
	return sum.Mul((1 - tr) / depth), tr
}

const mediumWords = 24

func mediumSize(ms []probeMedium) int {
	n := 4 * mediumWords * len(ms)
	for i := range ms {
		if m := ms[i].weather; m != nil {
			n += len(m.Texels)
		}
	}
	return n
}

func (c *compute) appendMedia(ms []probeMedium) {
	offset := len(c.scratch)/4 + len(ms)*mediumWords
	for i := range ms {
		m := &ms[i]
		for j := range 3 {
			for _, x := range m.inverse.Row(j) {
				c.word(math.Float32bits(x))
			}
		}
		c.row(m.source, math.Float32bits(m.density))
		c.row(mgl32.Vec3{m.edge, m.falloff, m.scale}, math.Float32bits(m.limit))
		kind := m.kind
		if m.repeat {
			kind |= 4
		}
		c.word(kind)
		if w := m.weather; w != nil {
			c.word(uint32(offset))
			c.word(uint32(w.Width))
			c.word(uint32(w.Height))
			offset += len(w.Texels) / 4
		} else {
			c.word(0)
			c.word(0)
			c.word(0)
		}
	}
	for i := range ms {
		if w := ms[i].weather; w != nil {
			c.scratch = append(c.scratch, w.Texels...)
		}
	}
}

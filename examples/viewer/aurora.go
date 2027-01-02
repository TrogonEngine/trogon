package main

import (
	"math"
	"math/rand/v2"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

// Aurora uses every point and line topology, with no triangle geometry.
// The horizon is made of independent contours, so orbiting reveals the relief.
func aurora() *object {
	root := scene3d.Group("Aurora ridge")
	add := func(name string, mode scene3d.Primitive, positions []v, colors []scene3d.Color, idx []uint32, size float32) {
		g, err := scene3d.NewPrimitive(mode, positions, colors, idx)
		if err != nil {
			panic(err)
		}
		m := scene3d.Paint(0xffffff)
		m.Unlit = true
		if mode == scene3d.PointList {
			m.PointSize = size
		} else {
			m.LineWidth = size
		}
		part(root, name, g, m, v{})
	}
	mix := func(a, b scene3d.Color, t float64) scene3d.Color {
		w := float32(min(1, max(0, t)))
		return a.Mul(1 - w).Add(b.Mul(w))
	}
	palette := []scene3d.Color{scene3d.RGB(0x123266), scene3d.RGB(0x295bd4), scene3d.RGB(0x18c8f4), scene3d.RGB(0x63ffdc), scene3d.RGB(0xffdb9c), scene3d.RGB(0xff7a53)}
	var pos, lights []v
	var colors, glints []scene3d.Color
	var pairs []uint32
	rng := rand.New(rand.NewPCG(61, 922))
	bell := func(t float64) float64 { return math.Exp(-t * t) }
	for j := range 61 {
		z := float64(j)/20 - 1.5
		start := len(pos)
		for i := range 221 {
			x := float64(i)/44 - 2.5
			h := 1.34*bell((x+1.11+.42*math.Sin(2.6*z))/.68)*bell((z+.42)/.82) +
				1.12*bell((x-1.04-.35*math.Sin(3*z))/.73)*bell((z+.23)/.73) +
				.52*bell((x-.32*math.Cos(2.1*z))/.9)*bell((z-.67)/.59)
			h += (.13+.15*h)*math.Sin(5*z+1.9*x+.47*math.Sin(5*x)) + .055*math.Cos(8.7*x-3*z) + .028*math.Sin(17*x+z)
			p := v{float32(x), float32(h - .64), float32(z)}
			t := min(4.999, max(0, (h+.18)*2.8+.45*math.Sin(x+z)))
			c := mix(palette[int(t)], palette[int(t)+1], t-math.Floor(t))
			c = mix(scene3d.RGB(0x102451), c, min(1, 3*(2.53-math.Abs(x)))*(.85+.15*math.Cos(z*15)))
			pos = append(pos, p)
			colors = append(colors, c)
			if i > 0 {
				pairs = append(pairs, uint32(len(pos)-2), uint32(len(pos)-1))
			}
			if rng.Float64() < .07 {
				lights = append(lights, p.Add(v{0, float32(.015 + .23*rng.Float64()), 0}))
				glints = append(glints, mix(c, scene3d.RGB(0xffffff), rng.Float64()*.42))
			}
		}
		if j == 60 {
			add("Front contour", scene3d.LineStrip, pos[start:], colors[start:], nil, 2)
			pairs = pairs[:len(pairs)-440]
			pos, colors = pos[:start], colors[:start]
		}
	}
	add("Mountain contours", scene3d.LineList, pos, colors, pairs, 1.5)
	add("Fireflies", scene3d.PointList, lights, glints, nil, 2.5)
	pos, colors = nil, nil
	for range 550 {
		x, y := rng.Float64()*5-2.5, rng.Float64()*1.77+.06
		if math.Hypot(x-.18, y-1) < .56 {
			continue
		}
		pos = append(pos, v{float32(x), float32(y), float32(-1.6 + rng.Float64()*.9)})
		colors = append(colors, mix(scene3d.RGB(0x172e5a), scene3d.RGB(0xd4fbff), math.Pow(rng.Float64(), 4)))
	}
	add("Stars", scene3d.PointList, pos, colors, nil, 1.6)
	pos, colors = nil, nil
	for i := range 31 {
		y := float64(i-15) / 31
		d := float32(math.Sqrt(.25 - y*y))
		c := mix(scene3d.RGB(0xff545c), scene3d.RGB(0xffed9c), y+.5)
		for _, x := range []float32{-d, d} {
			pos = append(pos, v{x + .18, 1 + float32(y), -1.53})
			colors = append(colors, c)
		}
	}
	add("Sun", scene3d.LineList, pos, colors, nil, 2.0)
	for j, r := range []float32{.55, .63, .78} {
		pos, colors = nil, nil
		for i := range 144 {
			s, c := math.Sincos(2 * math.Pi * float64(i) / 144)
			pos = append(pos, v{.18 + r*float32(c), 1 + r*float32(s), -1.53})
			colors = append(colors, mix(scene3d.RGB(0x142147), scene3d.RGB(0xff9061), (.53+.47*s)*math.Pow(.25, float64(j+1))))
		}
		add("Halo", scene3d.LineLoop, pos, colors, nil, 1)
	}
	return root
}

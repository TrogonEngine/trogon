package land

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

// BrushBudget bounds rasterization work across all enabled strokes.
const BrushBudget int64 = 4 << 20

func segmentSteps(b, c procedural.Point) int32 {
	return 2 * max(1, b.X-c.X, c.X-b.X, b.Z-c.Z, c.Z-b.Z)
}

// StrokeCost counts the brush samples visited for a validated stroke.
func StrokeCost(s worlds.Stroke) int64 {
	n := int64(1)
	for i := 1; i < len(s.Points); i++ {
		n += int64(segmentSteps(s.Points[i-1], s.Points[i]))
	}
	width := int64(2*s.Radius + 1)
	return n * width * width
}

// Compile the layer stack once. Sampling a shared patch border must not
// depend on edit order within a single brush stroke or worker scheduling.
func (l *Land) sculpt(strokes []worlds.Stroke) error {
	l.paint = make(map[procedural.Cell]worlds.PaintedSample)
	planted := map[procedural.Cell]string{}
	var order []procedural.Cell
	budget := BrushBudget
	sites := procedural.Context{Seed: l.Spec.Seed}
	for i, s := range strokes {
		if s.Disabled {
			continue
		}
		if s.Radius < 1 || s.Radius > 128 || len(s.Points) < 1 || len(s.Points) > 4096 || s.Biome > worlds.Path || s.Mode > worlds.Plant || s.Mode == worlds.Plant && (s.Spacing < 1 || s.Spacing > 256) {
			return fmt.Errorf("invalid terrain stroke %d", i)
		}
		if s.Mask&^worlds.AllBiomes != 0 || s.Density < 0 || s.Density > 100 || (s.Mode != worlds.Plant && s.Density != 0) {
			return fmt.Errorf("invalid biome mask or planting density on terrain stroke %d", i)
		}
		for _, c := range s.Points {
			if c.X <= -Limit || c.X >= Limit || c.Z <= -Limit || c.Z >= Limit || c.Y < -1000000 || c.Y > 1000000 {
				return fmt.Errorf("terrain stroke %d outside limits", i)
			}
		}
		budget -= StrokeCost(s)
		if budget < 0 {
			return fmt.Errorf("terrain brush exceeds work budget")
		}
		// Rasterize centreline splines with integer Catmull-Rom interpolation.
		// Only the nearest centre sample influences each point of a stroke.
		type hit struct{ dist, height int32 }
		hits := map[procedural.Cell]hit{}
		var cells []procedural.Cell
		radius := s.Radius
		dab := func(p procedural.Point) error {
			for dz := -radius; dz <= radius; dz++ {
				for dx := -radius; dx <= radius; dx++ {
					dist := dx*dx + dz*dz
					if dist > radius*radius {
						continue
					}
					c := procedural.Cell{X: p.X + dx, Z: p.Z + dz}
					if c.X <= -Limit || c.X >= Limit || c.Z <= -Limit || c.Z >= Limit {
						return fmt.Errorf("terrain stroke %d exceeds terrain bounds", i)
					}
					h, ok := hits[c]
					if !ok {
						cells = append(cells, c)
					}
					if !ok || dist < h.dist {
						hits[c] = hit{dist, p.Y}
					}
				}
			}
			return nil
		}
		if err := dab(s.Points[0]); err != nil {
			return err
		}
		for j := 1; j < len(s.Points); j++ {
			a, b, c, d := s.Points[max(0, j-2)], s.Points[j-1], s.Points[j], s.Points[min(j+1, len(s.Points)-1)]
			n := segmentSteps(b, c)
			for k := int32(1); k <= n; k++ {
				t := int64(k) * 65536 / int64(n)
				spline := func(a, b, c, d int32) int32 {
					v := int64(-a + 3*b - 3*c + d)
					v = int64(2*a-5*b+4*c-d) + v*t/65536
					v = int64(-a+c) + v*t/65536
					return b + int32(v*t/131072)
				}
				if err := dab(procedural.Point{X: spline(a.X, b.X, c.X, d.X), Y: spline(a.Y, b.Y, c.Y, d.Y), Z: spline(a.Z, b.Z, c.Z, d.Z)}); err != nil {
					return err
				}
			}
		}
		for _, c := range cells {
			// A previous stroke can paint a mask. Each cell is visited only
			// once per stroke, so this is the surface just before this layer.
			var h int32
			var b worlds.Biome
			if s.Mode != worlds.Plant || s.Mask != 0 {
				h, b = l.sample(c.X, c.Z)
				if s.Mask != 0 && s.Mask&b.Mask() == 0 {
					continue
				}
			}
			if _, blocked := l.cuts.samples[c]; blocked {
				return fmt.Errorf("terrain stroke %d crosses a passage", i)
			}
			v := hits[c]
			if s.Mode == worlds.Plant {
				if c.X%s.Spacing == 0 && c.Z%s.Spacing == 0 {
					// Absolute sites keep their rank across changes to brush
					// radius, point order, patch boundaries and density.
					if s.Density > 0 && s.Density < 100 && sites.RandomAt(c.X, c.Z, 0)%100 >= uint64(s.Density) {
						continue
					}
					if _, ok := planted[c]; !ok {
						order = append(order, c)
					}
					planted[c] = s.Asset
				}
				continue
			}
			w := min(int64(1024), int64(radius*radius-v.dist)*2048/int64(radius*radius))
			switch s.Mode {
			case worlds.Sculpt:
				height := int64(h) + int64(v.height)*w/1024
				if height < -1000000 || height > 1000000 {
					return fmt.Errorf("sculpt outside height range")
				}
				h = int32(height)
			case worlds.RoadSpline, worlds.RiverSpline:
				target := v.height
				if s.Mode == worlds.RiverSpline {
					target = min(target, -1)
				}
				h += int32(int64(target-h) * w / 1024)
				if w >= 512 {
					b = worlds.Path
					if s.Mode == worlds.RiverSpline {
						b = worlds.Water
						h = min(-1, h)
					}
					if _, ok := planted[c]; !ok {
						order = append(order, c)
					}
					planted[c] = ""
				}
			case worlds.PaintBiome:
				b = s.Biome
			}
			l.paint[c] = worlds.PaintedSample{HeightCM: h, Biome: b}
		}
	}
	// A planted site replaces a generated prop at that sample. A cleared
	// site remains clear on reload. Keep placement order deterministic.
	props := slices.Clone(l.props)
	l.props = props[:0]
	for _, p := range props {
		c := procedural.Cell{X: p.X, Z: p.Z}
		if _, replaced := planted[c]; replaced {
			continue
		}
		if sample, ok := l.paint[c]; ok {
			p.Y = sample.HeightCM
		}
		l.props = append(l.props, p)
	}
	for _, c := range order {
		if name := planted[c]; name != "" {
			y, _ := l.sample(c.X, c.Z)
			l.props = append(l.props, procedural.Instance{Asset: name, Point: procedural.Point{X: c.X, Y: y, Z: c.Z}})
		}
	}
	l.terrain = l.terrain.Painted(l.paint)
	if l.Network != nil {
		l.Network = l.Network.Painted(l.paint, l.props)
	}
	return nil
}

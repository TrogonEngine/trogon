package scene3d

import (
	"errors"
	"sort"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

// Resolve the interpolation interval once for an entire attribute array.
type usdVectors struct {
	lo, hi []float64
	alpha  float32
}

func usdVectorsAt(v usd.Value, t float64) usdVectors {
	l, h, u := usdTuple(v, t, 0, len(v.Numbers))
	return usdVectors{l, h, u}
}
func (v usdVectors) at(i int) Vec3 {
	if v.alpha == 0 {
		return usdVec(v.lo[i*3:])
	}
	if v.alpha == 1 {
		return usdVec(v.hi[i*3:])
	}
	return usdVec(v.lo[i*3:]).Mul(1 - v.alpha).Add(usdVec(v.hi[i*3:]).Mul(v.alpha))
}

func (v usdVectors) scalar(i int) float32 {
	return float32(v.lo[i] + (v.hi[i]-v.lo[i])*float64(v.alpha))
}

func (d *usdReader) cacheTargets(part *usdPart, b *usdBuilder, p *usd.Prim, c usdPointCache) error {
	if len(c.times) < 2 {
		return nil
	}
	g := part.g
	n := len(part.points)
	frames := len(c.times) - 1
	if n > (2000000-d.skeletons.deltas)/frames {
		return errors.New("too many USD point deltas")
	}
	d.skeletons.deltas += n * frames
	if len(g.indices) > (24000000-d.sampleCorners)/frames {
		return errors.New("USD cache corner budget exceeded")
	}
	d.sampleCorners += len(g.indices) * frames
	var values [6]usd.Value
	var animated [6]bool
	for i, key := range c.keys {
		values[i] = p.Fields[key]
		animated[i] = len(values[i].Samples) > 1
	}
	extra := animated[2] || animated[3] || animated[4] || animated[5]
	if extra {
		g.attributes = make([]attributeMorph, frames)
	}
	part.times = c.times
	// A cache can also change normals alone. Recompute smooth normals for
	// meshes with no authored normals and update tangents for textured meshes.
	smooth := len(values[1].Numbers) == 0
	withNormals := animated[1] || smooth && g.primitive == TriangleList
	withTangents := g.primitive == TriangleList && len(b.textures) > 0
	g.authoredTangents = withTangents
	vertices := make([]uint32, n)
	rows := make([][6]int, n)
	for key, i := range b.lookup {
		vertices[i] = i
		rows[i] = key
	}
	positions := make([]Vec3, n)
	normals := make([]Vec3, n)
	uv := b.textures
	if animated[2] {
		uv = make([]Vec2, n)
	}
	if len(uv) == 0 {
		uv = make([]Vec2, n)
	}
	for k, time := range c.times[1:] {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		var sample [6]usdVectors
		for j, v := range values {
			sample[j] = usdVectorsAt(v, time)
		}
		var attr attributeMorph
		for set := range 2 {
			if animated[set+2] {
				attr.uv[set] = make([][2]float32, n)
			}
		}
		if animated[4] || animated[5] {
			attr.color = make([][4]float32, n)
		}
		target := gfx.MorphTarget{Vertices: vertices, Position: make([][3]float32, n)}
		if withNormals {
			target.Normal = make([][3]float32, n)
		}
		if withTangents {
			target.Tangent = make([][3]float32, n)
		}
		for i, id := range part.points {
			if i%4096 == 0 && d.ctx.Err() != nil {
				return d.ctx.Err()
			}
			positions[i] = sample[0].at(int(id))
			delta := positions[i].Sub(b.positions[i])
			if !finite(delta[0]) || !finite(delta[1]) || !finite(delta[2]) {
				return errors.New("invalid USD point delta")
			}
			target.Position[i] = delta
			if !smooth {
				normals[i] = sample[1].at(rows[i][1])
				if !finite(normals[i].LenSqr()) {
					return errors.New("invalid USD normal sample")
				}
			}
			for set, deltas := range attr.uv {
				if deltas == nil {
					continue
				}
				v := sample[set+2]
				j := 2 * rows[i][set+2]
				coord := Vec2{v.scalar(j), 1 - v.scalar(j+1)}
				if set == 0 {
					uv[i] = coord
					deltas[i] = coord.Sub(b.textures[i])
				} else {
					deltas[i] = coord.Sub(b.uv1[i])
				}
			}
			if attr.color != nil {
				base := Vec4(b.colors[i])
				color := base
				if animated[4] {
					color = sample[4].at(rows[i][4]).Vec4(base[3])
				}
				if animated[5] {
					color[3] = sample[5].scalar(rows[i][5])
					part.translucent = part.translucent || color[3] < 1
				}
				attr.color[i] = color.Sub(base)
			}
		}
		if withNormals || withTangents {
			var tan, bitan []Vec3
			if g.primitive == TriangleList {
				if smooth {
					clear(normals)
				}
				tan, bitan = generateBasis(positions, normals, uv, g.indices, smooth)
			}
			for i, v := range normals {
				base := g.vertices[i*stride:]
				if withTangents {
					var t Vec3
					v, t, _ = orthogonalBasis(v, tan[i], bitan[i])
					if !finite(t.LenSqr()) {
						return errors.New("invalid USD cache tangent")
					}
					target.Tangent[i] = t.Sub(Vec3(base[8:11]))
				} else {
					v = unit(v, Vec3{0, 1, 0})
				}
				if withNormals {
					if !finite(v.LenSqr()) {
						return errors.New("invalid USD cache normal")
					}
					target.Normal[i] = v.Sub(Vec3(base[3:6]))
				}
			}
		}
		if extra {
			dst := gfx.MorphAttributes{UV: attr.uv, Color: attr.color}
			if err := dst.Validate(gfx.MeshPosNormalUVTangentUV1Color, n); err != nil {
				return err
			}
			g.attributes[k] = attr
		}
		g.morphs = append(g.morphs, target)
	}
	return nil
}

// A point cache is represented by one rest mesh and a bank of deltas.
// Sample i>0 uses target i-1. Between samples only its two neighbours
// contribute, regardless of how many frames the file stores.
func usdFrameWeights(dst []float32, times []float64, t float64) {
	if len(times) < 2 || t <= times[0] {
		return
	}
	i := sort.SearchFloat64s(times, t)
	if i == len(times) {
		dst[len(times)-2] = 1
		return
	}
	u := float32((t - times[i-1]) / (times[i] - times[i-1]))
	if i > 1 {
		dst[i-2] = 1 - u
	}
	dst[i-1] = u
}

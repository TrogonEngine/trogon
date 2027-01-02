package terrain

import (
	"cmp"
	"fmt"
	"image/color"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Round products before adding so paint samples and coverage agree across
// targets that differ in their use of fused multiply-add.
func product(a, b float32) float32       { return float32(a * b) }
func groundDot(a, b mgl32.Vec2) float32  { return product(a[0], b[0]) + product(a[1], b[1]) }
func groundLerp(a, b, f float32) float32 { return a + product(b-a, f) }

// GroundLayer describes dry and saturated responses and an optional
// inclusive height window in metres. Zero width disables the window.
type GroundLayer struct {
	Color                                                       mgl32.Vec3
	Roughness, Relief, MinHeight, MaxHeight, MinSlope, Moisture float32
}

// Paint lays a feathered capsule between two XZ positions in metres.
// Points make footprints, segments make ruts. Order is significant.
type Paint struct {
	From, To        mgl32.Vec2
	Radius, Opacity float32
	Layer           int
}
type Ground struct {
	Layers  []GroundLayer
	Strokes []Paint
	// Density is 4, 8, 16 or 32 texels per metre. Zero selects 8.
	Density int32
}

func (g Ground) check() error {
	if len(g.Layers) == 0 && len(g.Strokes) == 0 {
		return nil
	}
	if len(g.Layers) < int(worlds.Path)+1 || len(g.Layers) > 256 || g.Density != 0 && g.Density != 4 && g.Density != 8 && g.Density != 16 && g.Density != 32 {
		return fmt.Errorf("terrain: invalid ground layers or density")
	}
	for _, l := range g.Layers {
		if !(l.Roughness >= 0 && l.Roughness <= 1 && l.Relief >= 0 && l.Relief <= 1 && l.MinSlope >= 0 && l.MinSlope <= 1 && l.Moisture >= 0 && l.Moisture <= 1 && l.MaxHeight >= l.MinHeight) {
			return fmt.Errorf("terrain: invalid layer")
		}
		for _, c := range l.Color {
			if !(c >= 0 && c <= 1) {
				return fmt.Errorf("terrain: invalid layer colour")
			}
		}
	}
	for _, s := range g.Strokes {
		if s.Layer < 0 || s.Layer >= len(g.Layers) || !(s.Radius > 0 && s.Opacity >= 0 && s.Opacity <= 1 && groundDot(s.From, s.From) < 1e20 && groundDot(s.To, s.To) < 1e20) {
			return fmt.Errorf("terrain: invalid paint stroke")
		}
	}
	return nil
}

// CoastalGround supplies sand, grass, leaf litter, rock, path, mud,
// scree and snow. Extra layers select by moisture, slope or altitude.
func CoastalGround() Ground {
	return Ground{Density: 8, Layers: []GroundLayer{
		{Color: mgl32.Vec3{.31, .22, .14}, Roughness: .59, Relief: .14},
		{Color: mgl32.Vec3{.09, .19, .034}, Roughness: .86, Relief: .37},
		{Color: mgl32.Vec3{.063, .079, .014}, Roughness: .77, Relief: .53},
		{Color: mgl32.Vec3{.19, .17, .15}, Roughness: .71, Relief: .64},
		{Color: mgl32.Vec3{.26, .16, .086}, Roughness: .83, Relief: .29},
		{Color: mgl32.Vec3{.095, .053, .026}, Roughness: .22, Relief: .16, Moisture: .73},
		{Color: mgl32.Vec3{.28, .26, .245}, Roughness: .68, Relief: .84, MinSlope: .48},
		{Color: mgl32.Vec3{.85, .91, .96}, Roughness: .58, Relief: .13, MinHeight: 1650, MaxHeight: 10000},
	}}
}

func (g Ground) density() int32 {
	if g.Density == 0 {
		return 8
	}
	return g.Density
}
func (g Ground) maps(p *worlds.Patch, cell procedural.Cell, size int32, seed uint64) [3]*gfx.TextureData {
	d := g.density()
	n := int(d * (size + 2))
	var maps [3]*gfx.TextureData
	for i, label := range []string{"ground colour", "ground height/roughness", "ground normal"} {
		maps[i] = &gfx.TextureData{Label: label, Format: gfx.FormatRGBA8Unorm, Width: uint32(n), Height: uint32(n)}
	}
	maps[0].Format = gfx.FormatRGBA8UnormSRGB
	type sample struct {
		color         mgl32.Vec3
		height, rough float32
		normal        mgl32.Vec3
		noise, wet    float32
	}
	data := make([]sample, n*n)
	saturate := func(v float32) float32 { return max(0, min(1, v)) }
	mix := func(a *sample, l GroundLayer, w float32) {
		for k := range 3 {
			a.color[k] = groundLerp(a.color[k], l.Color[k], w)
		}
		a.rough = groundLerp(a.rough, l.Roughness, w)
		a.height = groundLerp(a.height, l.Relief, w)
	}
	for j := range n {
		for i := range n {
			xi, zi := int32(i), int32(j)
			x, z := cell.X*size+xi/d-1, cell.Z*size+zi/d-1
			u, v := (float32(xi%d)+.5)/float32(d), (float32(zi%d)+.5)/float32(d)
			h0, b0 := p.At(x, z)
			h1, b1 := p.At(x+1, z)
			h2, b2 := p.At(x, z+1)
			h3, b3 := p.At(x+1, z+1)
			dx := groundLerp(float32(h1-h0), float32(h3-h2), v)
			dz := groundLerp(float32(h2-h0), float32(h3-h1), u)
			slope := product(float32(math.Sqrt(float64(product(dx, dx)+product(dz, dz)))), .01)
			start := groundLerp(float32(h0), float32(h1), u)
			end := groundLerp(float32(h2), float32(h3), u)
			altitude := product(groundLerp(start, end, v), .01)
			tx, tz := x*d+xi%d, z*d+zi%d
			noise := spots(seed, tx, tz)
			wet := saturate(.79 - product(altitude, .2) + product(.14, noise))
			a := sample{noise: noise, wet: wet}
			mix(&a, g.Layers[b0], 1)
			mix(&a, g.Layers[b1], u)
			lo := a
			mix(&a, g.Layers[b2], 1)
			mix(&a, g.Layers[b3], u)
			mix(&a, GroundLayer{Color: lo.color, Relief: lo.height, Roughness: lo.rough}, 1-v)
			for _, l := range g.Layers[int(worlds.Path)+1:] {
				if l.MinSlope == 0 && l.Moisture == 0 && l.MaxHeight == l.MinHeight {
					continue
				}
				w := float32(1)
				if l.MinSlope > 0 {
					w *= saturate(6 * (slope - l.MinSlope))
				}
				if l.Moisture > 0 {
					w *= saturate(8 * (wet - l.Moisture))
				}
				if l.MaxHeight > l.MinHeight {
					w *= saturate(min(altitude-l.MinHeight, l.MaxHeight-altitude))
				}
				mix(&a, l, saturate(w+product(noise*w*(1-w), l.Relief)))
			}
			data[j*n+i] = a
		}
	}
	// Each stroke visits only the texels it can reach, so tracks cost what
	// they cover. The metre more allows for the rounding of far positions.
	reach := func(a, b, radius float32, first int32) (lo, hi int) {
		texel := func(at float64) int {
			return int(max(0, min(float64(n), float64((at-float64(first))*float64(d)))))
		}
		pad := float64(radius) + 1
		return texel(float64(min(a, b)) - pad), texel(float64(max(a, b)) + pad)
	}
	x0, z0 := cell.X*size-1, cell.Z*size-1
	for _, s := range g.Strokes {
		ab := s.To.Sub(s.From)
		i0, i1 := reach(s.From[0], s.To[0], s.Radius, x0)
		j0, j1 := reach(s.From[1], s.To[1], s.Radius, z0)
		for j := j0; j < j1; j++ {
			for i := i0; i < i1; i++ {
				xi, zi := int32(i), int32(j)
				r := mgl32.Vec2{float32(x0+xi/d) + (float32(xi%d)+.5)/float32(d), float32(z0+zi/d) + (float32(zi%d)+.5)/float32(d)}.Sub(s.From)
				t := saturate(groundDot(r, ab) / max(1e-8, groundDot(ab, ab)))
				for k := range r {
					r[k] -= product(ab[k], t)
				}
				dist := float32(math.Sqrt(float64(groundDot(r, r))))
				mix(&data[j*n+i], g.Layers[s.Layer], s.Opacity*saturate((1-dist/s.Radius)*4))
			}
		}
	}
	for i := range data {
		a := &data[i]
		a.color = a.color.Mul((1 + product(.34, a.noise)) * (1 - product(.28, a.wet)))
		a.height = saturate(.47 + product(a.height, a.noise))
		a.rough = saturate(product(a.rough, 1-product(.46, a.wet)) + product(.07, a.noise))
	}
	for y := range n {
		for x := range n {
			a := &data[y*n+x]
			dx := data[y*n+max(0, x-1)].height - data[y*n+min(n-1, x+1)].height
			dz := data[min(n-1, y+1)*n+x].height - data[max(0, y-1)*n+x].height
			a.normal = mgl32.Vec3{dx, dz, 1}.Mul(1 / float32(math.Sqrt(float64(product(dx, dx)+product(dz, dz)+1))))
		}
	}
	b := func(v float32) byte { return byte(product(saturate(v), 255) + .5) }
	for level := 0; level < mipLevels; level++ {
		for _, tex := range maps {
			tex.Mips = append(tex.Mips, make([]byte, 4*n*n))
		}
		for i, a := range data[:n*n] {
			k := 4 * i
			for j := range 3 {
				maps[0].Mips[level][k+j] = srgb[int(product(saturate(a.color[j]), 4095)+.5)]
				maps[2].Mips[level][k+j] = b(.5 + product(.5, a.normal[j]))
			}
			maps[1].Mips[level][k] = b(a.height)
			maps[1].Mips[level][k+1] = b(a.rough)
			for _, tex := range maps {
				tex.Mips[level][k+3] = 255
			}
		}
		for y := range n / 2 {
			for x := range n / 2 {
				var avg sample
				for _, off := range [4]int{0, 1, n, n + 1} {
					a := data[2*(y*n+x)+off]
					for k := range 3 {
						avg.color[k] += product(a.color[k], .25)
						avg.normal[k] += product(a.normal[k], .25)
					}
					avg.height += product(a.height, .25)
					avg.rough += product(a.rough, .25)

				}
				data[y*(n/2)+x] = avg
			}
		}
		n /= 2
	}
	return maps
}

// PaintGround queues strokes for the next available terrain job. Strokes
// persist across tile eviction and can be saved with GroundStrokes.
func (p *Plugin) PaintGround(strokes ...Paint) error {
	g := p.cfg.Ground
	g.Strokes = strokes
	if err := g.check(); err != nil {
		return err
	}
	d := &p.draw
	d.paintMu.Lock()
	d.tracks = append(d.tracks, strokes...)
	d.paintMu.Unlock()
	return nil
}

// GroundStrokes includes the configured strokes. Restore the returned list
// as Ground.Strokes before creating a new plugin.
func (p *Plugin) GroundStrokes() []Paint {
	d := &p.draw
	d.paintMu.Lock()
	defer d.paintMu.Unlock()
	return slices.Concat(p.cfg.Ground.Strokes, d.tracks)
}

func (s Paint) touches(c procedural.Cell, size int32) bool {
	pad := s.Radius + 2
	x, z := float32(c.X*size), float32(c.Z*size)
	return min(s.From[0], s.To[0]) <= x+float32(size)+pad && max(s.From[0], s.To[0]) >= x-pad && min(s.From[1], s.To[1]) <= z+float32(size)+pad && max(s.From[1], s.To[1]) >= z-pad
}
func (d *drawer) pendingPaint() bool {
	d.paintMu.Lock()
	defer d.paintMu.Unlock()
	return d.applied < len(d.tracks)
}

// paintTiles lists the patches that new tracks touch. Their old material
// remains visible until its replacement uploads. A patch without one gets
// the tracks when it is first painted.
func (d *drawer) paintTiles() {
	if d.job != nil {
		return
	}
	d.paintMu.Lock()
	defer d.paintMu.Unlock()
	if d.applied == len(d.tracks) {
		return
	}
	from := len(d.stale)
	for _, t := range d.tiles {
		if !t.painted || slices.Contains(d.stale[:from], t) {
			continue
		}
		for _, s := range d.tracks[d.applied:] {
			if s.touches(t.cell, d.land.Spec.Size) {
				d.stale = append(d.stale, t)
				break
			}
		}
	}
	slices.SortFunc(d.stale[from:], func(a, b *tile) int {
		return cmp.Or(cmp.Compare(d.away(a.cell), d.away(b.cell)), cmp.Compare(a.cell.Z, b.cell.Z), cmp.Compare(a.cell.X, b.cell.X))
	})
	d.applied = len(d.tracks)
}

// BlendGround tints a static prop near the terrain using linear vertex
// colours. The return value owns the new vertex buffer. Geometry, UVs and
// the source mesh stay unchanged. The mesh should have vertices at the base
// and above the depth of the blend.
func (m *Map) BlendGround(src gfx.MeshData, model mgl32.Mat4, depth float32) (gfx.MeshData, error) {
	g := m.cfg.Ground
	if len(g.Layers) == 0 {
		return gfx.MeshData{}, fmt.Errorf("terrain: no ground layers")
	}
	return blendSurface(src, model, depth, func(x, z float32) (mgl32.Vec3, float32, bool) {
		h, ok := m.Height(x, z)
		b, found := m.Biome(x, z)
		if !ok || !found || int(b) >= len(g.Layers) {
			return mgl32.Vec3{}, 0, false
		}
		return g.Layers[b].Color, h, true
	}, true)
}

// Only 256 channel values can reach BlendProjected. Decode each one
// once, just as the texture encoder tabulates the opposite direction.
var linearSRGB = func() (t [256]float32) {
	for i := range t {
		x := float64(i) / 255
		if x <= .04045 {
			t[i] = float32(x / 12.92)
		} else {
			t[i] = float32(math.Pow((x+.055)/1.055, 2.4))
		}
	}
	return t
}()

// BlendProjected tints the base of a static mesh using a projected sRGB
// surface and its elevation. Pass a virtualtexture.Projection's Sample.
// Uncovered vertices retain their original colours.
func BlendProjected(src gfx.MeshData, model mgl32.Mat4, depth float32, sample func(x, z float32) (color.NRGBA, float32, bool)) (gfx.MeshData, error) {
	if sample == nil {
		return gfx.MeshData{}, fmt.Errorf("terrain: missing projection")
	}
	return blendSurface(src, model, depth, func(x, z float32) (mgl32.Vec3, float32, bool) {
		c, y, ok := sample(x, z)
		return mgl32.Vec3{linearSRGB[c.R], linearSRGB[c.G], linearSRGB[c.B]}, y, ok
	}, false)
}

func blendSurface(src gfx.MeshData, model mgl32.Mat4, depth float32, sample func(x, z float32) (mgl32.Vec3, float32, bool), requireGround bool) (gfx.MeshData, error) {
	if !(depth > 0 && depth < 1e4) || src.Format != gfx.MeshPosNormalUVTangent && src.Format != gfx.MeshPosNormalUVTangentUV1Color || len(src.Vertices)%src.Format.Floats() != 0 {
		return gfx.MeshData{}, fmt.Errorf("terrain: expected a textured mesh and positive blend depth")
	}
	stride := src.Format.Floats()
	out := src
	out.Format = gfx.MeshPosNormalUVTangentUV1Color
	out.Vertices = make([]float32, 0, len(src.Vertices)/stride*gfx.MeshExtraVertexFloats)
	for i := 0; i < len(src.Vertices); i += stride {
		v := src.Vertices[i : i+stride]
		var pt mgl32.Vec3
		for j := range 3 {
			pt[j] = product(model[j], v[0]) + product(model[4+j], v[1]) + product(model[8+j], v[2]) + model[12+j]
		}
		rgb, h, ok := sample(pt[0], pt[2])
		if !ok && requireGround {
			return gfx.MeshData{}, fmt.Errorf("terrain: ground unavailable at vertex %d", i/stride)
		}
		out.Vertices = append(out.Vertices, v...)
		if stride == gfx.MeshFullVertexFloats {
			out.Vertices = append(out.Vertices, v[6], v[7], 1, 1, 1, 1)
		}
		if !ok {
			continue
		}
		c := out.Vertices[len(out.Vertices)-4:]
		f := min(1, max(0, 1-(pt[1]-h)/depth))
		f = f * f * (3 - 2*f)
		for k, x := range rgb {
			c[k] = groundLerp(c[k], x, f)
		}
	}
	return out, nil
}

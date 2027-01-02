package scene2d

import (
	"cmp"
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Four header vectors followed by the trees' records of two vectors: two for
// each light, one for each box and edge.
const (
	lightSize      = 64
	particleStride = 128
	particlePrefix = ShaderName + "/"
)

// disc is the built-in particle shader, the 3D renderer's: a soft disc, an
// even card, or the look's texture.
const disc = "#include \"particle_disc.wgsl\"\n"

// Lighting lights a 2D scene in 3D: the sprites lie in a plane and the
// lights stand in front of it, at a height Z towards the viewer. Positions
// are world units with Y down, as in the [Scene].
type Lighting struct {
	Occluders []Polygon
	// Ambient is the linear RGB light that comes from everywhere.
	Ambient mgl32.Vec3
	// Sun is the light from far away. Its Direction is where the light
	// travels: Z is negative towards the scene. With an Angle above 0 its
	// shadows are soft.
	Sun gfx.DirectionalLight
	// Lights are point, spot, rectangle, disc and tube lights. A Direction of
	// zero points into the scene. Raised sprites and walls block only those
	// with Shadows set. A light's intensity falls with the square of the
	// distance in metres. A Radius above 0 is the size of a point or spot
	// light, which softens its shadows with the distance from what casts them;
	// the light stops rising that near to it.
	Lights []gfx.Light
	// Unit is how many world units a metre is. Zero means 1.
	Unit float32
}

// Effects places the billboards and lights of a packet in the 2D scene. The
// packet is only a carrier here: fill it with a particle system's Append and
// do not publish it.
type Effects struct {
	Packet *gfx.FramePacket
	// X and Y are where the packet's origin is, in world units, and Unit how
	// many of them a metre is; zero means the Lighting's. The packet's Y
	// points up and its Z towards the viewer.
	X, Y, Unit float32
	// Layer puts the effect over the sprites of that layer and below.
	Layer int32
}

// particle is a billboard in pixels.
type particle struct {
	x, y, z         float32
	right, up       mgl32.Vec2 // half axes
	axis            mgl32.Vec2 // the direction of right
	color, params   mgl32.Vec4
	life, shade     mgl32.Vec4
	look            look
	layer, sublayer int32
	effect          int
	emitter         uint32
}

type look struct {
	shader string // program
	lit    bool
	blend  gfx.ParticleBlend
	extra  uint32 // its texture and atlas, in Pass.extras; 0: none
}

// run is a draw: quads, particles of a look, or the tiles of p.draws[first].
type run struct {
	particles, tiles bool
	look             look
	first, count     int
}

func (q *particle) append(b []byte, w, h float32, x *lookExtra) []byte {
	sx, sy := 2/w, -2/h
	return appendFloats(b, q.x*sx-1, q.y*sy+1, q.right[0]*sx, q.right[1]*sy, q.up[0]*sx, q.up[1]*sy,
		q.axis[0], q.axis[1], q.z,
		q.color[0], q.color[1], q.color[2], q.color[3], q.params[0], q.params[1], q.params[2], q.params[3],
		q.life[0], q.life[1], q.life[2], q.life[3], q.shade[0], q.shade[1], q.shade[2], q.shade[3],
		x.grid[0], x.grid[1], x.grid[2], x.grid[3], x.flags, q.right.Len(), q.up.Len())
}

// Show draws a scene from the next frame on: its sprites, lit by l and by the
// lights of the effects, and the effects' particles. A nil l is darkness for
// whatever takes light. Call it each frame, after the camera is set.
func (p *Pass) Show(s *Scene, l *Lighting, fx ...Effects) {
	p.replaceShown()
	p.quads = s.Quads(p.quads)
	p.placeTiles(s)
	p.extras = append(p.extras, lookExtra{grid: [4]float32{1, 1, 1, 0}})
	if l == nil {
		l = &Lighting{}
	}
	p.setLight(s, l, fx)
	for i := range fx {
		p.place(s.Camera, l, i, &fx[i])
	}

	slices.SortStableFunc(p.particles, func(a, b particle) int {
		return cmp.Or(cmp.Compare(a.layer, b.layer), cmp.Compare(a.effect, b.effect),
			cmp.Compare(a.sublayer, b.sublayer), cmp.Compare(a.emitter, b.emitter), cmp.Compare(a.z, b.z))
	})
	p.order(p.particles)
	p.dropTextures()
	appendFloats(p.light[:lightSize-16], s.Grade.ExposureEV, s.Grade.Contrast, s.Grade.Saturation, max(0, tan(l.Sun.Angle/2)))
	p.compareShown()
}

func orOne(v float32) float32 {
	if v == 0 {
		return 1
	}
	return v
}

func (e *Effects) unit(l *Lighting) float32 { return orOne(cmp.Or(e.Unit, l.Unit)) }

// The three arrays share a stackless bounding tree layout. Interior
// records have a negative fourth component giving the subtree length.
// Small scenes consist entirely of leaves and require no sorting.
type lightItem struct {
	a, b        mgl32.Vec4
	lo, hi      mgl32.Vec2
	axis, shape mgl32.Vec4 // of a light, whose range a[3] is above 0
}

// The kinds of lamp in light2d.wgsl. A two-sided area light has lampTwoSided
// added, and a lamp without shadows a negative code.
const (
	lampPoint float32 = iota + 1
	lampSpot
	lampRect
	lampDisc
	lampTube
	lampTwoSided float32 = 3
)

// lamp is how a light sends out its light, in pixels.
type lamp struct {
	code  float32
	axis  mgl32.Vec3 // where it points
	data  mgl32.Vec4 // the cone's cosine and slope, or half the width along its axis, then half the height
	reach float32    // from its position to its farthest part
}

func lampShape(g *gfx.Light, px float32) lamp {
	l := lamp{code: lampPoint, axis: mgl32.Vec3{0, 0, -1}}
	if g.Direction.LenSqr() > 1e-12 {
		l.axis = g.Direction.Normalize()
	}
	switch g.Type {
	case gfx.LightSpot:
		// The defaults of a 3D spot: 36 and 45 degrees, at most 90.
		outer := g.Outer
		if outer <= 0 {
			outer = math.Pi / 4
		}
		outer = min(outer, math.Pi/2)
		inner := g.Inner
		if inner < 0 || inner >= outer || inner == 0 && g.Outer <= 0 {
			inner = .8 * outer
		}
		low := max(0, cos(outer))
		l.code, l.data = lampSpot, mgl32.Vec4{low, 1 / max(cos(inner)-low, 1e-4), 0, 0}
		return l
	case gfx.LightRect:
		l.code = lampRect
	case gfx.LightDisc:
		l.code = lampDisc
	case gfx.LightTube:
		l.code = lampTube
	default:
		return l
	}
	side := g.Up.Cross(l.axis)
	if side.LenSqr() < 1e-10 {
		up := mgl32.Vec3{0, 1, 0}
		if abs(l.axis[1]) > .99 {
			up = mgl32.Vec3{0, 0, 1}
		}
		side = up.Cross(l.axis)
	}
	w, h := max(g.Width, 0)*px*.5, max(g.Height, 0)*px*.5
	if g.Type == gfx.LightDisc {
		h = w
	}
	if g.TwoSided && g.Type != gfx.LightTube {
		l.code += lampTwoSided
	}
	// The width's axis also tells the height's, so it cannot be zero.
	l.data = side.Normalize().Mul(max(w, 1e-3)).Vec4(h)
	l.reach = w + h
	return l
}

func appendLightTree(dst []byte, items []lightItem) []byte {
	if len(items) <= 16 {
		for _, v := range items {
			dst = appendFloats(dst, v.a[:]...)
			dst = appendFloats(dst, v.b[:]...)
			if v.a[3] > 0 {
				dst = appendFloats(dst, v.axis[:]...)
				dst = appendFloats(dst, v.shape[:]...)
			}
		}
		return dst
	}
	lo, hi := items[0].lo, items[0].hi
	for _, v := range items[1:] {
		for axis := range 2 {
			lo[axis] = min(lo[axis], v.lo[axis])
			hi[axis] = max(hi[axis], v.hi[axis])
		}
	}
	axis := 0
	if hi[1]-lo[1] > hi[0]-lo[0] {
		axis = 1
	}
	slices.SortFunc(items, func(a, b lightItem) int { return cmp.Compare(a.lo[axis]+a.hi[axis], b.lo[axis]+b.hi[axis]) })
	at := len(dst)
	dst = appendFloats(dst, lo[0], lo[1], 0, 0, hi[0], hi[1], 0, 0)
	mid := len(items) / 2
	dst = appendLightTree(dst, items[:mid])
	dst = appendLightTree(dst, items[mid:])
	appendFloats(dst[:at+12], -float32((len(dst)-at)/32))
	return dst
}

func (p *Pass) setLight(s *Scene, l *Lighting, fx []Effects) {
	cam := s.Camera
	items := p.lightItems[:0]
	clear(p.light[:])
	head := p.light[:48]
	add := func(g *gfx.Light, at mgl32.Vec3, unit float32) {
		if !(g.Range > 0 && g.Intensity > 0 && unit*cam.Scale > 0) {
			return
		}
		px := unit * cam.Scale
		c := g.Color.Mul(g.Intensity * px * px)
		x, y, r := cam.OffsetX+at[0]*cam.Scale, cam.OffsetY+at[1]*cam.Scale, g.Range*px
		shape := lampShape(g, px)
		// The falloff stops at 20 cm, as in 3D. A soft light has minus the
		// square of its size there. An area light has a size of its own.
		least := .04 * px * px
		if g.Radius > 0 && shape.code < lampRect {
			least = -(g.Radius * px) * (g.Radius * px)
		}
		code := shape.code
		if !g.Shadows {
			code = -code
		}
		extent := r + shape.reach
		items = append(items, lightItem{a: mgl32.Vec4{x, y, at[2] * cam.Scale, r}, b: c.Vec4(least), lo: mgl32.Vec2{x - extent, y - extent}, hi: mgl32.Vec2{x + extent, y + extent}, axis: shape.axis.Vec4(code), shape: shape.data})
	}
	for i := range l.Lights {
		// A light's Range is in metres and its Position in world units.
		add(&l.Lights[i], l.Lights[i].Position, orOne(l.Unit))
	}
	for i := range fx {
		unit := fx[i].unit(l)
		for j := range fx[i].Packet.Lights {
			g := fx[i].Packet.Lights[j]
			// A light in the scene's plane would graze it: lift it half a metre.
			at := mgl32.Vec3{fx[i].X + g.Position[0]*unit, fx[i].Y - g.Position[1]*unit, (g.Position[2] + .5) * unit}
			g.Direction[1] *= -1
			g.Up[1] *= -1
			add(&g, at, unit)
		}
	}

	b := appendLightTree(p.records[:0], items)
	lights := len(b) / 32
	items = items[:0]
	items, p.edgeItems = p.casters(items, p.edgeItems[:0], s)
	for _, q := range p.quads {
		if q.Height <= 0 {
			continue
		}
		r := q.Rect
		lo, hi := mgl32.Vec2{float32(r.Min.X), float32(r.Min.Y)}, mgl32.Vec2{float32(r.Max.X), float32(r.Max.Y)}
		box := boxItem(lo, hi, q.Height)
		if a := q.Art.Angle; a != 0 {
			// The shader turns it. Only its bounds in the tree grow.
			box.b[3] = a
			mid, half := lo.Add(hi).Mul(.5), hi.Sub(lo).Mul(.5)
			c, s := abs(cos(a)), abs(sin(a))
			reach := mgl32.Vec2{half[0]*c + half[1]*s, half[0]*s + half[1]*c}
			box.lo, box.hi = mid.Sub(reach), mid.Add(reach)
		}
		items = append(items, box)
	}
	b = appendLightTree(b, items)
	boxes := len(b)/32 - lights
	items = append(items[:0], p.edgeItems...)

	for _, poly := range l.Occluders {
		if len(poly.Points) < 3 || poly.Height <= 0 {
			continue
		}
		for i, v := range poly.Points {
			w := poly.Points[(i+1)%len(poly.Points)]
			start := mgl32.Vec2{cam.OffsetX + v[0]*cam.Scale, cam.OffsetY + v[1]*cam.Scale}
			items = append(items, edgeItem(start, start.Add(w.Sub(v).Mul(cam.Scale)), poly.Height*cam.Scale))
		}
	}
	p.lightItems = items[:0]
	p.records = appendLightTree(b, items)
	edges := len(p.records)/32 - lights - boxes
	toward := l.Sun.Direction.Mul(-1)
	if n := toward.Len(); n > 0 {
		toward = toward.Mul(1 / n)
	}
	c := l.Sun.Color
	appendFloats(head[:0], l.Ambient[0], l.Ambient[1], l.Ambient[2], float32(lights),
		toward[0], toward[1], toward[2], float32(boxes), c[0], c[1], c[2], float32(edges))
}

// boxItem is a box from the plane up to high, and edgeItem a wall.
func boxItem(lo, hi mgl32.Vec2, high float32) lightItem {
	return lightItem{a: lo.Vec4(0, 0), b: hi.Vec4(high, 0), lo: lo, hi: hi}
}

func edgeItem(a, b mgl32.Vec2, high float32) lightItem {
	return lightItem{a: a.Vec4(high, 0), b: b.Sub(a).Vec4(0, 0),
		lo: mgl32.Vec2{min(a[0], b[0]), min(a[1], b[1])}, hi: mgl32.Vec2{max(a[0], b[0]), max(a[1], b[1])}}
}

// place converts an effect's billboards to pixels.
func (p *Pass) place(cam Camera, l *Lighting, effect int, e *Effects) {
	unit := e.unit(l)
	px := unit * cam.Scale
	p.lookExtras = p.lookExtras[:0]
	for i := range e.Packet.Looks {
		p.lookExtras = append(p.lookExtras, p.extra(&e.Packet.Looks[i]))
	}
	for i := range e.Packet.Billboards {
		b := &e.Packet.Billboards[i]
		var g gfx.ParticleLook
		if b.Look > 0 && int(b.Look) <= len(e.Packet.Looks) {
			g = e.Packet.Looks[b.Look-1]
		}
		if g.Blend == gfx.ParticleUnseen {
			continue // hot air takes a scene with depth
		}
		q := particle{
			x: cam.OffsetX + (e.X+b.Position[0]*unit)*cam.Scale, y: cam.OffsetY + (e.Y-b.Position[1]*unit)*cam.Scale, z: b.Position[2] * px,
			color: b.Color, params: g.Params, life: mgl32.Vec4{b.Age, b.Seconds, b.Seed, 0},
			shade: mgl32.Vec4{g.Light, g.Scatter, g.Round, 0}, layer: e.Layer, sublayer: b.Layer, effect: effect, emitter: b.Emitter,
			look: look{shader: p.program(g.Shader), lit: g.Light > 0, blend: g.Blend},
		}
		if g.Blend == gfx.ParticleAdditive {
			q.shade[3] = 1
		}
		if b.Look > 0 && int(b.Look) <= len(p.lookExtras) {
			q.look.extra = p.lookExtras[b.Look-1]
		}
		// Axes with Y up, then flipped to pixels.
		right, up := mgl32.Vec2{cos(b.Spin), sin(b.Spin)}, mgl32.Vec2{-sin(b.Spin), cos(b.Spin)}
		switch {
		case b.Right != (mgl32.Vec3{}):
			right, up, q.life[3] = b.Right.Vec2(), b.Up.Vec2(), 1
		case b.Up != (mgl32.Vec3{}):
			up = b.Up.Vec2()
			right = mgl32.Vec2{1, 0}
			if n := up.Len(); n > 1e-4 {
				right = mgl32.Vec2{up[1] / n, -up[0] / n}
			}
		}
		q.right = mgl32.Vec2{right[0], -right[1]}.Mul(b.HalfSize[0] * px)
		q.up = mgl32.Vec2{up[0], -up[1]}.Mul(b.HalfSize[1] * px)
		q.axis = mgl32.Vec2{1, 0}
		if n := right.Len(); n > 1e-4 {
			q.axis = mgl32.Vec2{right[0] / n, -right[1] / n}
		}
		p.particles = append(p.particles, q)
	}
}

// order merges the sorted tile draws, quads and particles into draws. On
// one layer the tiles come first unless a quad's feet sort behind the
// next map row. Particles always follow that layer's sprites.
func (p *Pass) order(particles []particle) {
	p.runs = p.runs[:0]
	i, d := 0, 0 // the next quad and tile draw
	// quads draws those up to until, one run for each texture and normal map.
	quads := func(until int) {
		for i < until {
			a := p.quads[i].Art
			if a.Texture != 0 {
				p.texture(a.Texture)
			}
			if a.Normal != 0 {
				p.texture(a.Normal)
			}
			end := i + 1
			for end < until && p.quads[end].Art.Texture == a.Texture && p.quads[end].Art.Normal == a.Normal {
				end++
			}
			p.runs = append(p.runs, run{first: i, count: end - i})
			i = end
		}
	}
	// upTo draws the tiles and quads of the layers up to l.
	upTo := func(l int32) {
		for {
			tile := d < len(p.draws) && p.draws[d].scene <= l
			n := i
			for n < len(p.quads) && p.quads[n].Layer <= l {
				if d < len(p.draws) {
					q, row := &p.quads[n], &p.draws[d]
					if q.Layer > row.scene || q.Layer == row.scene && (row.row == 0 || q.Rect.Max.Y >= row.bottom) {
						break
					}
				}
				n++
			}
			if n > i {
				quads(n)
				continue
			}
			if !tile {
				return
			}
			p.runs = append(p.runs, run{tiles: true, first: d, count: 1})
			d++
		}
	}
	for j := range particles {
		q := &particles[j]
		upTo(q.layer)
		if k := len(p.runs) - 1; k >= 0 && p.runs[k].particles && p.runs[k].look == q.look {
			p.runs[k].count++
		} else {
			p.runs = append(p.runs, run{particles: true, look: q.look, first: j, count: 1})
		}
	}
	upTo(math.MaxInt32)
}

// shader is a registered particle shader.
type shader struct {
	program string
	ok      bool // it has compiled once
}

func particleKey(l look, out gfx.TextureFormat) gfx.PipelineKey {
	k := Key(out)
	k.Shader = l.shader
	if l.lit {
		k.Features |= 2
	}
	switch l.blend {
	case gfx.ParticleAdditive:
		k.Blend = gfx.BlendAdditive
	case gfx.ParticlePremultiplied:
		k.Blend = gfx.BlendPremultiplied
	}
	return k
}

func (s *shader) keys(out gfx.TextureFormat) []gfx.PipelineKey {
	var keys []gfx.PipelineKey
	for i := range 6 {
		keys = append(keys, particleKey(look{shader: s.program, lit: i&1 != 0, blend: gfx.ParticleBlend(i / 2)}, out))
	}
	return keys
}

// program returns the program of a particle shader. One that was never
// added, or never compiled, draws as the built-in disc.
func (p *Pass) program(id gfx.ParticleShader) string {
	if s := p.shaders[id]; s.ok {
		return s.program
	}
	return particlePrefix
}

var _ gfx.ParticleShaders = (*Pass)(nil)

// AddParticleShader implements [gfx.ParticleShaders] for the effects of
// [Pass.Show]. It takes the same shaders as the 3D renderer.
func (p *Pass) AddParticleShader(name, wgsl string) error {
	if name == "" {
		return errors.New("scene2d: particle shader has no name")
	}
	return p.register(name, wgsl)
}

func (p *Pass) register(name, wgsl string) error {
	text := wgsl + "\n#include \"particle.wgsl\"\n" + lightWGSL + particleWGSL
	id := gfx.ParticleShaderOf(name)
	s, known := p.shaders[id]
	if known {
		if err := p.r.ReloadShader(s.program, text); err != nil {
			return err
		}
	} else {
		s.program = particlePrefix + name
		if err := p.r.RegisterShader(&gfx.ShaderProgram{
			Name: s.program, WGSL: text, Features: []string{"LINEAR_OUT", "LIT"},
			VertexEntry: "vs_main", FragmentEntry: "fs_main", BindGroupLayouts: []gfx.BindGroupLayoutID{p.layout, p.looks},
			VertexLayouts: [][]gfx.VertexBufferLayout{{{Stride: particleStride, Instance: true, Attributes: []gfx.VertexAttribute{
				{Format: gfx.VertexFloat32x4, Location: 0},
				{Format: gfx.VertexFloat32x2, Offset: 16, Location: 1},
				{Format: gfx.VertexFloat32x3, Offset: 24, Location: 2},
				{Format: gfx.VertexFloat32x4, Offset: 36, Location: 3},
				{Format: gfx.VertexFloat32x4, Offset: 52, Location: 4},
				{Format: gfx.VertexFloat32x4, Offset: 68, Location: 5},
				{Format: gfx.VertexFloat32x4, Offset: 84, Location: 6},
				{Format: gfx.VertexFloat32x4, Offset: 100, Location: 7},
				{Format: gfx.VertexFloat32x3, Offset: 116, Location: 8},
			}}}},
		}); err != nil {
			return err
		}
		p.shaders[id] = s
	}
	// Compile it for the formats in use, or for an offscreen view, to report
	// the author's mistakes here and not in a frame.
	outputs := p.outputs
	if len(outputs) == 0 {
		outputs = []gfx.TextureFormat{gfx.FormatRGBA8Unorm}
	}
	for _, f := range outputs {
		if err := p.r.Pipelines().Prewarm(s.keys(f)...); err != nil {
			return err
		}
	}
	s.ok = true
	p.shaders[id] = s
	p.edits++
	return nil
}

func abs(v float32) float32 { return max(v, -v) }
func tan(v float32) float32 { return float32(math.Tan(float64(v))) }
func cos(v float32) float32 { return float32(math.Cos(float64(v))) }
func sin(v float32) float32 { return float32(math.Sin(float64(v))) }

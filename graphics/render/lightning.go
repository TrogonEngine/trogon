package render

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render/internal/skydata"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// The channel and cloud flashes share the packet's timing. Each local
// flash gets its own shadow request, independent of the celestial lights.

const (
	boltShader                = "god3.bolt"
	passBolts   gfx.PassOrder = 258 // over the clouds, under the fog
	boltStride                = 48
	boltTrunk                 = 128 // pieces, a power of two
	boltForks                 = 9
	defaultBolt               = .35
	boltGlare                 = 45 // of the channel, in the unit of its light
)

type strikeState struct {
	armed bool // there are some, if only to come
	lit   int  // the first of these shine
	list  [weather.MaxStrikes]struct {
		at    mgl32.Vec3
		light mgl32.Vec3
	}
	lights []gfx.Light // packet lights followed by the flashes

	bolts [weather.MaxStrikes]boltShape
	data  []byte
	buf   gfx.BufferID
	count int
}

type boltShape struct {
	from, to mgl32.Vec3
	seed     uint32
	pieces   []boltPiece
}

type boltPiece struct {
	a, b mgl32.Vec3
	// reach is where on the way down it begins, 0 to 1, and thick its
	// share of the width: 1 in the trunk.
	reach, thick float32
}

func boltKey() gfx.PipelineKey {
	return gfx.PipelineKey{Shader: boltShader, Topology: gfx.TriangleList, Cull: gfx.CullNone, Blend: gfx.BlendAdditive, Depth: gfx.ReverseZDepth(false), ColorFormat: hdrFormat}
}

func boltLayout() []gfx.VertexBufferLayout {
	return []gfx.VertexBufferLayout{{Stride: boltStride, Instance: true, Attributes: []gfx.VertexAttribute{
		{Format: gfx.VertexFloat32x4}, {Format: gfx.VertexFloat32x4, Offset: 16, Location: 1}, {Format: gfx.VertexFloat32x4, Offset: 32, Location: 2}}}}
}

func (s *strikeState) free(r *Renderer) {
	r.Defer(s.buf.Resource())
	*s = strikeState{}
}

// beginStrikes puts the light of the packet's strikes into the packet.
func (r *Renderer) beginStrikes(p *gfx.FramePacket) (restore func()) {
	s := &r.strikes
	s.armed, s.lit, s.count = false, 0, 0
	restore = func() {}
	if !r.builtins || len(p.Strikes) == 0 {
		return restore
	}
	var eye mgl32.Vec3
	if len(p.Views) > 0 {
		eye = p.Views[0].View.Inv().Col(3).Vec3()
	}
	var glow float32
	for i := range p.Strikes[:min(len(p.Strikes), weather.MaxStrikes)] {
		k := &p.Strikes[i]
		if !k.Valid() || k.Done() {
			continue
		}
		s.armed = true
		b := k.Brightness()
		if b <= 0 {
			continue
		}
		power, color := k.Power, k.Color
		if power == 0 {
			power = 4
		}
		if color == (mgl32.Vec3{}) {
			color = mgl32.Vec3{.78, .82, 1}
		}
		light := color.Mul(power * b)
		at, open := k.From.Mul(.45).Add(k.To.Mul(.55)), float32(1)
		in := k.From
		if k.NoBolt {
			at, in, open = k.From.Add(k.To).Mul(.5), k.From.Add(k.To).Mul(.5), .3
		}
		s.list[s.lit].at, s.list[s.lit].light = in, light
		s.lit++
		// Preserve the old near-field cap at the camera. A distant
		// source uses one focused shadow map over the visible region.
		d := eye.Sub(at)
		d2 := d.LenSqr()
		l := gfx.Light{Type: gfx.LightPoint, Position: at, Color: light, Intensity: open * 1e6 * max(d2, 1) / (d2 + 1e5),
			Range: 16000, ShadowNear: .02 * d.Len(), Radius: .25, Shadows: true, Volumetric: 1}
		if d2 > 300*300 || d2 > 0 && r.shadowSlots() < 6 {
			l.Type, l.Direction = gfx.LightSpot, d.Normalize()
			l.Inner = min(1.15, max(.38, 180/d.Len()))
			l.Outer = l.Inner + .19
		}
		if s.lit == 1 {
			s.lights = append(s.lights[:0], p.Lights...)
		}
		s.lights = append(s.lights, l)
		glow += luminance(light)
	}
	if s.lit > 0 {
		given := p.Lights
		p.Lights = s.lights
		restore = func() { p.Lights = given }
	}
	if r.clouds.on {
		// In steps: a capture of the sky for each small change is not
		// worth its time.
		r.clouds.stamp.flash = int(math.Ceil(float64(glow)))
	}
	return restore
}

// flashes are the strikes in the form of the shaders.
func (s *strikeState) flashes() (info mgl32.Vec4, out [2 * weather.MaxStrikes]mgl32.Vec4) {
	for i := range s.lit {
		out[2*i], out[2*i+1] = s.list[i].at.Vec4(0), s.list[i].light.Mul(2.5).Vec4(0)
	}
	return mgl32.Vec4{float32(s.lit)}, out
}

func boltRand(seed, i uint32) float32 { return skydata.Noise(i, seed, 77, 5) }

// shape makes the tree of a strike: a line bent at its middle over and over,
// with branches that leave it downward.
func (b *boltShape) shape(from, to mgl32.Vec3, seed uint32) {
	if b.pieces != nil && b.from == from && b.to == to && b.seed == seed {
		return
	}
	b.from, b.to, b.seed, b.pieces = from, to, seed, b.pieces[:0]
	n := uint32(0)
	rand := func() float32 { n++; return boltRand(seed, n) }
	whole := to.Sub(from).Len()
	path := func(from, to mgl32.Vec3, count int, bend float32) []mgl32.Vec3 {
		pts := make([]mgl32.Vec3, count+1)
		pts[0], pts[count] = from, to
		off := to.Sub(from).Len() * bend
		for step := count; step > 1; step /= 2 {
			for i := step / 2; i < count; i += step {
				mid := pts[i-step/2].Add(pts[i+step/2]).Mul(.5)
				pts[i] = mid.Add(mgl32.Vec3{2*rand() - 1, .6 * (2*rand() - 1), 2*rand() - 1}.Mul(off))
			}
			off *= .6
		}
		return pts
	}
	var grow func(pts []mgl32.Vec3, reach, span, thick float32, forks int)
	grow = func(pts []mgl32.Vec3, reach, span, thick float32, forks int) {
		n := len(pts) - 1
		for i := range n {
			f := float32(i) / float32(n)
			t := thick
			if thick < 1 {
				t *= 1 - .8*f // branches thin out
			}
			b.pieces = append(b.pieces, boltPiece{pts[i], pts[i+1], reach + span*f, t})
		}
		for range forks {
			at := 1 + int(rand()*float32(n)*.8)
			f := float32(at) / float32(n)
			dir := pts[min(at+n/16, n)].Sub(pts[at-1])
			if dir.Len() == 0 {
				continue
			}
			length := whole * thick * (.10 + .26*rand()) * (1 - .6*f)
			side := mgl32.Vec3{2*rand() - 1, -.35 * rand(), 2*rand() - 1}
			end := pts[at].Add(dir.Normalize().Add(side.Mul(.85)).Mul(length))
			grow(path(pts[at], end, 16, .16), reach+span*f, .3*span, thick*.45, int(thick*3*rand()))
		}
	}
	grow(path(from, to, boltTrunk, .11), 0, 1, 1, 4+int(rand()*(boltForks-3)))
}

// prepareStrikes uploads the pieces of the bolts.
func (r *Renderer) prepareStrikes(p *gfx.FramePacket) error {
	s := &r.strikes
	s.count = 0
	if !s.armed {
		return nil
	}
	if _, _, failed := r.optional(r.sceneKey(boltKey(), false)); failed {
		return errBuiltinFailed
	}
	s.data = s.data[:0]
	for i := range p.Strikes[:min(len(p.Strikes), weather.MaxStrikes)] {
		k := &p.Strikes[i]
		if k.NoBolt || !k.Valid() || k.Done() || k.Age < 0 {
			continue
		}
		shape := &s.bolts[i]
		shape.shape(k.From, k.To, k.Seed)
		color, width := k.Color, k.Width
		if color == (mgl32.Vec3{}) {
			color = mgl32.Vec3{.78, .82, 1}
		}
		if width == 0 {
			width = defaultBolt
		}
		// The leader is a faint tree that grows. The strokes light its trunk.
		bright, reach := k.Brightness(), float32(2)
		if k.Age < weather.StrikeLeader {
			bright, reach = .03, k.Age/weather.StrikeLeader
			if k.Soft {
				bright = 0
			}
		}
		if bright <= 0 {
			continue
		}
		for _, piece := range shape.pieces {
			if piece.reach > reach {
				continue
			}
			light := color.Mul(boltGlare * bright * min(1, piece.thick*1.3))
			at := len(s.data)
			s.data = append(s.data, make([]byte, boltStride)...)
			putFloats(s.data[at:], []float32{piece.a[0], piece.a[1], piece.a[2], .5 * width * max(piece.thick, .12),
				piece.b[0], piece.b[1], piece.b[2], 0, light[0], light[1], light[2], 0})
		}
	}
	s.count = len(s.data) / boltStride
	if s.count == 0 {
		return nil
	}
	const most = weather.MaxStrikes * 2048 * boltStride
	if len(s.data) > most {
		s.data, s.count = s.data[:most], most/boltStride
	}
	if s.buf == 0 {
		var err error
		if s.buf, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "bolts", Size: most, Usage: gfx.BufferVertex | gfx.BufferCopyDst, Tag: gfx.MemInstance}); err != nil {
			return fmt.Errorf("render: lightning: %w", err)
		}
	}
	return r.dev.WriteBuffer(s.buf, 0, s.data)
}

type boltPass struct{ r *Renderer }

func (boltPass) Name() string     { return "lightning" }
func (boltPass) OwnTargets() bool { return true }

func (p boltPass) Encode(ctx *gfx.PassContext) error {
	r := p.r
	if r.strikes.count == 0 {
		return nil
	}
	pipe, ok, failed := r.optional(r.sceneKey(boltKey(), false))
	if failed {
		return errBuiltinFailed
	}
	if !ok {
		r.stats.SkippedDraws++
		return nil
	}
	c := ctx.Cmds
	c.BeginPass(r.viewPass(ctx))
	c.SetPipeline(pipe)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetVertexBuffer(0, r.strikes.buf, 0)
	c.Draw(6, uint32(r.strikes.count), 0, 0)
	c.EndPass()
	ctx.ColorLoad, ctx.DepthLoad = gfx.LoadKeep, gfx.LoadKeep
	return nil
}

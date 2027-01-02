package render

import (
	"hash/maphash"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A mirror's or lens's own surroundings, in radii of its bounding sphere.
// Farther away its light is spread out, or on the axis of the beam.
const causticNear = 8

// causticAxis is the straight way of a light over a caster, as wide as the
// caster: the points from origin+d*from to origin+d*to. It has plain numbers
// because many objects are tested against many of them.
type causticAxis struct {
	x, y, z    float32
	dx, dy, dz float32
	from, to   float32
	radius     float32
}

func (a *causticAxis) touches(s *mgl32.Vec4) bool {
	x, y, z := s[0]-a.x, s[1]-a.y, s[2]-a.z
	k := max(a.from, min(a.to, x*a.dx+y*a.dy+z*a.dz))
	x, y, z = x-k*a.dx, y-k*a.dy, z-k*a.dz
	r := a.radius + s[3]
	return x*x+y*y+z*z <= r*r
}

// causticAxes lists where the picked lights shine at the picked casters, and
// on through those of glass. The sky and glowing meshes shine from all sides
// and add none.
func (c *causticPipelines) causticAxes(p *gfx.FramePacket) {
	c.axes = c.axes[:0]
	for _, o := range c.casters {
		s := o.sphere
		near := causticAxis{x: s[0], y: s[1], z: s[2], radius: causticNear * s[3]}
		c.axes = append(c.axes, near)
		for _, l := range c.lamps {
			if l.index == causticMesh || l.index == causticSky {
				continue
			}
			const far = 1e6
			a, d := near, p.Sun.Direction
			a.from, a.to, a.radius = -far, far, s[3]
			if l.index >= 0 {
				light := &p.Lights[l.index]
				d = s.Vec3().Sub(light.Position)
				a.from = -d.Len()
				a.to = max(0, light.Range+a.from)
			}
			if d.LenSqr() == 0 {
				continue
			}
			d = d.Normalize()
			a.dx, a.dy, a.dz = d[0], d[1], d[2]
			if !o.glass {
				a.to = 0
			}
			c.axes = append(c.axes, a)
		}
	}
}

// causticWay remembers for a view which objects the photons can meet: the
// casters, what stands in the light's way to them and what is close to them.
type causticWay struct {
	axes    []causticAxis
	objects []causticThing
	hash    uint64
}

type causticThing struct {
	sphere mgl32.Vec4
	near   bool
}

// changed reports whether one of these objects moved, changed its look or
// pose, came or left. The sum of their hashes does not depend on the order
// of the packet. Plants in the wind count as still, because the history
// averages their swaying.
func (w *causticWay) changed(r *Renderer, p *gfx.FramePacket) bool {
	c, s := &r.caustics, &r.rt
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
		c.hash.SetSeed(c.seed)
	}
	c.causticAxes(p)
	if !slices.Equal(w.axes, c.axes) {
		// The history is short anyway while a light or a caster moves. All
		// objects are tested again once they rest.
		w.axes = append(w.axes[:0], c.axes...)
		w.objects = w.objects[:0]
		w.hash = 0
		return true
	}
	// Only what moved needs the test again.
	fresh := len(w.objects) != len(p.Instances)
	if fresh {
		w.objects = slices.Grow(w.objects[:0], len(p.Instances))[:len(p.Instances)]
	}
	var sum uint64
	for _, i := range s.instOrder {
		o := &w.objects[i]
		if sphere := &r.spheres[i]; fresh || o.sphere != *sphere {
			o.sphere, o.near = *sphere, false
			for k := range w.axes {
				if w.axes[k].touches(sphere) {
					o.near = true
					break
				}
			}
		}
		if o.near {
			sum += r.hashObject(p, i)
		}
	}
	was := w.hash
	w.hash = sum
	return sum != was
}

func (r *Renderer) hashObject(p *gfx.FramePacket, i int32) uint64 {
	c, in := &r.caustics, &p.Instances[i]
	h := &c.hash
	h.Reset()
	c.look = appendFloats(c.look[:0], in.Transform[:]...)
	c.look = appendFloats(c.look, in.Color[:]...)
	_, _ = h.Write(c.look)
	maphash.WriteComparable(h, in.Mesh)
	maphash.WriteComparable(h, in.Material)
	maphash.WriteComparable(h, uint64(in.Submesh)<<8|uint64(in.Channels))
	if stream := r.rt.streams[in.Mesh]; stream != nil {
		maphash.WriteComparable(h, stream.revision)
	}
	r.hashPose(h, p, in)
	return h.Sum64()
}

func (r *Renderer) hashPose(h *maphash.Hash, p *gfx.FramePacket, in *gfx.Instance) {
	if k := uint64(in.Palette); k != 0 {
		if a := &r.animation; a.gpu && k <= uint64(len(p.Palettes)) {
			pose := a.rayPose(in.Palette)
			maphash.WriteComparable(h, pose)
		} else if k <= uint64(len(p.Palettes)) {
			pal := p.Palettes[k-1]
			for j := uint64(pal.First); j < min(uint64(pal.First)+uint64(pal.Count), uint64(len(p.Joints))); j++ {
				maphash.WriteComparable(h, p.Joints[j])
			}
		}
	}
	for j := uint64(in.Morphs.First); j < min(uint64(in.Morphs.First)+uint64(in.Morphs.Count), uint64(len(p.Morphs))); j++ {
		maphash.WriteComparable(h, p.Morphs[j])
	}
	if k := uint64(in.Play); k != 0 && k <= uint64(len(p.Plays)) {
		play := p.Plays[k-1]
		maphash.WriteComparable(h, play)
		if play.Speed != 0 || play.NextSpeed != 0 {
			maphash.WriteComparable(h, p.PlaySeconds)
		}
	}
}

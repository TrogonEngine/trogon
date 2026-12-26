package gfx

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// MaxCapsules is the most [Capsule]s a frame draws: some fifty characters.
// Those past it are left out and counted in [CapsuleStats].
const MaxCapsules = 1024

// Capsule takes ambient light from the surfaces around it: a soft shadow
// that grounds a character where no light has a shadow map. It is not drawn
// itself, and what lies inside it is left alone. Fill them in by hand, or
// from a skinned mesh with [FitCapsules] and [FramePacket.AddCapsules].
type Capsule struct {
	A, B   mgl32.Vec3 // centres of its round ends, in packet coordinates
	Radius float32
	// Strength is from 0 to 1; 0 is 1.
	Strength float32
	// Light is the way most of the ambient light travels, such as down and
	// away from a window. The capsule throws a soft shadow along it. Its
	// length, from 0 to 1, is the share of the ambient light that comes from
	// there. Zero is light from all round: only contact darkens.
	Light mgl32.Vec3
	// Angle is the half-angle in radians of the cone Light comes from: a
	// wider one makes a softer shadow. 0 is 0.5.
	Angle float32
}

// CapsuleStats count the capsules of the last frame's views.
type CapsuleStats struct {
	Drawn    int // summed over views
	Overflow int // left out because the packet had more than [MaxCapsules]
}

// JointCapsule is a [Capsule] fixed to a joint of a skinned mesh, in the
// space of the mesh's vertices.
type JointCapsule struct {
	A, B   mgl32.Vec3
	Radius float32
	Joint  uint16
}

// CapsuleJoint retains the rest shape when the renderer evaluates the pose
// after packet assembly. Index identifies the corresponding world capsule.
type CapsuleJoint struct {
	Index     int
	Palette   uint32
	Transform mgl32.Mat4
	Rest      JointCapsule
}

// Place returns the world capsule for the combined model and joint transform.
func (c JointCapsule) Place(m mgl32.Mat4, look Capsule) Capsule {
	look.A, look.B = mgl32.TransformCoordinate(c.A, m), mgl32.TransformCoordinate(c.B, m)
	look.Radius = c.Radius * float32(math.Cbrt(math.Abs(float64(m.Mat3().Det()))))
	return look
}

// AddCapsules places caps where palette and transform put the mesh they
// were made for: those of its [Instance]. Palette 0 leaves them in the rest
// pose. The other fields come from look. A capsule whose joint the palette
// lacks is left out.
func (p *FramePacket) AddCapsules(caps []JointCapsule, palette uint32, transform mgl32.Mat4, look Capsule) {
	var joints []mgl32.Mat4
	if palette != 0 {
		if uint64(palette) > uint64(len(p.Palettes)) {
			return
		}
		pal := p.Palettes[palette-1]
		if uint64(pal.First)+uint64(pal.Count) > uint64(len(p.Joints)) {
			return
		}
		joints = p.Joints[pal.First:][:pal.Count]
	}
	for _, c := range caps {
		m := transform
		if palette != 0 {
			if int(c.Joint) >= len(joints) {
				continue
			}
			p.CapsuleJoints = append(p.CapsuleJoints, CapsuleJoint{len(p.Capsules), palette, transform, c})
			m = transform.Mul4(joints[c.Joint])
		}
		p.Capsules = append(p.Capsules, c.Place(m, look))
	}
}

// FitCapsules makes one capsule for each joint that moves a good part of
// the mesh, around the vertices that follow it more than any other joint.
// Fingers and other parts much thinner than the body get none. A mesh
// without Skin gets one capsule, on joint 0. Do it once, while loading.
func FitCapsules(m *MeshData) []JointCapsule {
	stride := m.Format.Floats()
	n := len(m.Vertices) / stride
	if n == 0 || len(m.Skin) != 0 && len(m.Skin) != n {
		return nil
	}
	parts := make([]capsuleFit, 1)
	joint := func(i int) int {
		if len(m.Skin) == 0 {
			return 0
		}
		best := 0
		for k, w := range m.Skin[i].Weights {
			if w > m.Skin[i].Weights[best] {
				best = k
			}
		}
		return int(m.Skin[i].Joints[best])
	}
	at := func(i int) mgl32.Vec3 { return mgl32.Vec3(m.Vertices[i*stride:][:3]) }
	for i := range n {
		j := joint(i)
		for len(parts) <= j {
			parts = append(parts, capsuleFit{})
		}
		f := &parts[j]
		f.n++
		f.centre = f.centre.Add(at(i))
	}
	for j := range parts {
		if parts[j].n > 0 {
			parts[j].centre = parts[j].centre.Mul(1 / float32(parts[j].n))
		}
	}
	for i := range n {
		parts[joint(i)].spread(at(i))
	}
	for j := range parts {
		parts[j].align()
	}
	for i := range n {
		parts[joint(i)].reach(at(i))
	}
	var thickest float32
	for j := range parts {
		thickest = max(thickest, parts[j].radius())
	}
	var out []JointCapsule
	for j := range parts {
		f, r := &parts[j], parts[j].radius()
		// Fewer than four points hold no volume.
		if f.n < 4 || !(r > thickest/6) || !(r < math.MaxFloat32) {
			continue
		}
		// The round ends reach as far as the vertices do.
		lo, hi := f.lo+r, f.hi-r
		if lo > hi {
			lo = (lo + hi) / 2
			hi = lo
		}
		out = append(out, JointCapsule{A: f.centre.Add(f.axis.Mul(lo)), B: f.centre.Add(f.axis.Mul(hi)), Radius: r, Joint: uint16(j)})
	}
	return out
}

// capsuleFit gathers what one capsule needs from its vertices.
type capsuleFit struct {
	n            int
	centre, axis mgl32.Vec3
	cov          [6]float32 // xx yy zz xy xz yz
	lo, hi, off  float32    // extent along axis, sum of the distances from it
}

func (f *capsuleFit) spread(p mgl32.Vec3) {
	d := p.Sub(f.centre)
	for i, v := range [6]float32{d[0] * d[0], d[1] * d[1], d[2] * d[2], d[0] * d[1], d[0] * d[2], d[1] * d[2]} {
		f.cov[i] += v
	}
}

// align finds the direction the vertices spread most in, by repeated
// multiplication with their covariance.
func (f *capsuleFit) align() {
	c := &f.cov
	f.axis = mgl32.Vec3{c[0], c[3], c[4]}
	if c[1] > c[0] && c[1] >= c[2] {
		f.axis = mgl32.Vec3{c[3], c[1], c[5]}
	} else if c[2] > c[0] {
		f.axis = mgl32.Vec3{c[4], c[5], c[2]}
	}
	for range 24 {
		l := f.axis.Len()
		if !(l > 0) {
			f.axis = mgl32.Vec3{0, 1, 0}
			return
		}
		a := f.axis.Mul(1 / l)
		f.axis = mgl32.Vec3{c[0]*a[0] + c[3]*a[1] + c[4]*a[2], c[3]*a[0] + c[1]*a[1] + c[5]*a[2], c[4]*a[0] + c[5]*a[1] + c[2]*a[2]}
	}
	if l := f.axis.Len(); l > 0 {
		f.axis = f.axis.Mul(1 / l)
	} else {
		f.axis = mgl32.Vec3{0, 1, 0}
	}
}

func (f *capsuleFit) reach(p mgl32.Vec3) {
	d := p.Sub(f.centre)
	along := d.Dot(f.axis)
	f.lo, f.hi = min(f.lo, along), max(f.hi, along)
	f.off += d.Sub(f.axis.Mul(along)).Len()
}

// radius is the mean distance from the axis, but no more than half the length.
func (f *capsuleFit) radius() float32 {
	if f.n == 0 {
		return 0
	}
	return min(f.off/float32(f.n), (f.hi-f.lo)/2)
}

// CapsuleShadow grounds the gfx.mesh_instance of the same entity with soft
// shadows from ambient light, by [Capsule]s fitted to the mesh and moved
// with its joints. It is meant for characters, on every quality setting.
//
//god3:component name=gfx.capsule_shadow id=21 version=1
type CapsuleShadow struct {
	Strength float32 `god3:"id=1,name=strength,class=authored,min=0,max=1"`
	// Scale widens or narrows the fitted capsules.
	Scale float32 `god3:"id=2,name=scale,class=authored,min=0,max=4"`
	// Light and Angle are those of [Capsule].
	Light mgl32.Vec3 `god3:"id=3,name=light,class=authored,min=-1,max=1"`
	Angle float32    `god3:"id=4,name=angle,class=authored,min=0,max=1.5707964,unit=rad"`
}

// DefaultCapsuleShadow is a new CapsuleShadow: half of the ambient light
// from above.
func DefaultCapsuleShadow() CapsuleShadow {
	return CapsuleShadow{Strength: 1, Scale: 1, Light: mgl32.Vec3{0, -0.5, 0}, Angle: 0.5}
}

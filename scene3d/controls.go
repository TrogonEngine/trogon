package scene3d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

var spriteQuad = func() *Geometry {
	g, _ := Triangles([]Vec3{{-.5, -.5, 0}, {.5, -.5, 0}, {.5, .5, 0}, {-.5, .5, 0}}, nil, []Vec2{{0, 1}, {1, 1}, {1, 0}, {0, 0}}, []uint32{0, 1, 2, 0, 2, 3})
	return g
}()

// Sprite creates a camera-facing quad with world-space dimensions.
func Sprite(width, height float32, m *Material) *Object {
	o := Mesh(spriteQuad, m)
	o.Billboard, o.CastShadow = true, false
	o.Scale = Vec3{width, height, 1}
	return o
}

// Points creates independently pickable square markers with shared geometry.
func Points(positions []Vec3, size float32, m *Material) *Object {
	root := Group("Points")
	for _, p := range positions {
		o := Sprite(size, size, m)
		o.Position = p
		root.Add(o)
	}
	return root
}

// Fly translates in camera-local right, up and forward axes and then
// rotates around the eye. Angular increments are radians.
func (c *Camera) Fly(move Vec3, yaw, pitch, roll float32) {
	f, r, u := c.basis()
	dist := max(.001, c.Target.Sub(c.Position).Len())
	c.Position = c.Position.Add(r.Mul(move[0])).Add(u.Mul(move[1])).Add(f.Mul(move[2]))
	q := mgl32.QuatRotate(yaw, u).Mul(mgl32.QuatRotate(pitch, r)).Mul(mgl32.QuatRotate(roll, f))
	c.Up = q.Rotate(u)
	c.Target = c.Position.Add(q.Rotate(f).Mul(dist))
}

// FirstPerson moves on the horizontal plane and constrains pitch to keep
// the camera upright. The third component is forward distance.
func (c *Camera) FirstPerson(move Vec3, yaw, pitch float32) {
	f, _, _ := c.basis()
	plane := unit(Vec3{f[0], 0, f[2]}, Vec3{0, 0, -1})
	offset := plane.Mul(move[2]).Add(plane.Cross(Vec3{0, 1, 0}).Mul(move[0]))
	offset[1] = move[1]
	c.Position = c.Position.Add(offset)
	c.Target = c.Target.Add(offset)
	c.Up = Vec3{}
	angle := float32(math.Asin(float64(max(-1, min(1, f[1])))))
	c.Fly(Vec3{}, yaw, max(-1.56, min(1.56, angle+pitch))-angle, 0)
	c.Up = Vec3{}
}

// Trackball rotates around the target without an up-axis constraint.
// Coordinates on the virtual sphere range from -1 to 1.
func (c *Camera) Trackball(from, to Vec2) {
	f, r, u := c.basis()
	ball := func(p Vec2) Vec3 {
		z := float32(math.Sqrt(float64(max(0, 1-p.LenSqr()))))
		return r.Mul(p[0]).Add(u.Mul(p[1])).Sub(f.Mul(z)).Normalize()
	}
	q := mgl32.QuatBetweenVectors(ball(to), ball(from))
	c.Up = q.Rotate(u)
	c.Position = c.Target.Add(q.Rotate(c.Position.Sub(c.Target)))
}

// Drag describes a pointer grab at a world point on a camera-facing plane.
type Drag struct {
	part                 *Object
	point, normal, start Vec3
	inverse              Mat4
}

func (c *Camera) BeginDrag(hit Hit) *Drag {
	if hit.Object == nil {
		return nil
	}
	f, _, _ := c.basis()
	o := hit.Object
	parent := o.parentMatrix().Mul4(o.matrix)
	if parent.Det() == 0 {
		return nil
	}
	return &Drag{o, hit.Point, f, o.Position, parent.Inv()}
}

// Move updates the grabbed object. Optional axis constrains motion in world space.
func (d *Drag) Move(c *Camera, x, y, aspect float32, axis Vec3) bool {
	if d == nil {
		return false
	}
	o, dir := c.Ray(x, y, aspect)
	cosine := dir.Dot(d.normal)
	if math.Abs(float64(cosine)) < 1e-6 {
		return false
	}
	t := d.point.Sub(o).Dot(d.normal) / cosine
	if t < 0 {
		return false
	}
	delta := o.Add(dir.Mul(t)).Sub(d.point)
	if axis.LenSqr() > 0 {
		axis = axis.Normalize()
		delta = axis.Mul(delta.Dot(axis))
	}
	d.part.Position = d.start.Add(d.inverse.Mul4x1(delta.Vec4(0)).Vec3())
	return true
}

func (d *Drag) Cancel() {
	if d != nil {
		d.part.Position = d.start
	}
}

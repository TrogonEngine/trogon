package scene3d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Camera uses a vertical field of view in degrees, Y up and world units.
type Camera struct {
	Position, Target Vec3
	FOV, Near        float32
}

func (c *Camera) fov() float32 { return mgl32.DegToRad(max(1, min(179, c.FOV))) }
func (c *Camera) basis() (forward, right, up Vec3) {
	forward = unit(c.Target.Sub(c.Position), Vec3{0, 0, -1})
	right = unit(forward.Cross(Vec3{0, 1, 0}), Vec3{1, 0, 0})
	return forward, right, right.Cross(forward)
}
func (c *Camera) view() Mat4 {
	f, _, up := c.basis()
	return mgl32.LookAtV(c.Position, c.Position.Add(f), up)
}

// Fit frames a visible subtree from the current viewing direction.
func (c *Camera) Fit(o *Object, aspect float32) bool {
	lo, hi, ok := o.Bounds()
	if !ok || aspect <= 0 {
		return false
	}
	forward, _, _ := c.basis()
	c.Target = lo.Add(hi).Mul(.5)
	r := max(.001, hi.Sub(lo).Len()*.5)
	half := math.Atan(math.Tan(float64(c.fov())*.5) * float64(min(1, aspect)))
	c.Position = c.Target.Sub(forward.Mul(1.05 * r / float32(math.Sin(half))))
	c.Near = r * .002
	return true
}

// Orbit changes the azimuth and elevation in radians.
func (c *Camera) Orbit(yaw, pitch float32) {
	v := c.Position.Sub(c.Target)
	r := v.Len()
	if r == 0 {
		return
	}
	a := math.Atan2(float64(v[0]), float64(v[2])) + float64(yaw)
	p := math.Asin(float64(max(-1, min(1, v[1]/r)))) + float64(pitch)
	sy, cy := math.Sincos(a)
	sp, cp := math.Sincos(max(-1.565, min(1.565, p)))
	c.Position = c.Target.Add(Vec3{float32(sy * cp), float32(sp), float32(cy * cp)}.Mul(r))
}

// Zoom multiplies the distance to the orbit target.
func (c *Camera) Zoom(factor float32) {
	if factor <= 0 {
		return
	}
	f, _, _ := c.basis()
	r := c.Target.Sub(c.Position).Len()
	c.Position = c.Target.Sub(f.Mul(max(2*c.Near, min(1e7, r*factor))))
}

// Pan moves by screen fractions of the viewport height, positive right and down.
func (c *Camera) Pan(dx, dy float32) {
	_, right, up := c.basis()
	height := 2 * c.Target.Sub(c.Position).Len() * float32(math.Tan(float64(c.fov())*.5))
	shift := right.Mul(-dx * height).Add(up.Mul(dy * height))
	c.Position = c.Position.Add(shift)
	c.Target = c.Target.Add(shift)
}

// Pick tests triangles at normalized device coordinates (-1 to 1, Y up).
// It returns the nearest leaf and world distance. Alpha textures aren't sampled.
func (s *Scene) Pick(x, y, aspect float32) (*Object, float32) {
	c := &s.Camera
	f, r, u := c.basis()
	scale := float32(math.Tan(float64(c.fov()) * .5))
	ray := f.Add(r.Mul(x * aspect * scale)).Add(u.Mul(y * scale)).Normalize()
	var hit *Object
	var best float32
	s.walk(mgl32.Ident4(), true, func(d drawItem) {
		g := d.object.Geometry
		lo, hi := g.box(d.transform)
		if !rayBox(c.Position, ray, lo, hi, best) {
			return
		}
		mirrored := d.transform.Det() < 0
		pos := func(i uint32) Vec3 { return d.transform.Mul4x1(g.point(i).Vec4(1)).Vec3() }
		for i := 0; i < len(g.indices); i += 3 {
			a := pos(g.indices[i])
			e1, e2 := pos(g.indices[i+1]).Sub(a), pos(g.indices[i+2]).Sub(a)
			h := ray.Cross(e2)
			det := e1.Dot(h)
			if det == 0 || !d.mat.DoubleSided && (det < 0) != mirrored {
				continue
			}
			v := c.Position.Sub(a)
			b := v.Dot(h) / det
			if b < 0 || b > 1 {
				continue
			}
			q := v.Cross(e1)
			t := ray.Dot(q) / det
			if t < 0 || b+t > 1 {
				continue
			}
			dist := e2.Dot(q) / det
			if dist > 0 && dist*ray.Dot(f) >= c.Near && (hit == nil || dist < best) {
				hit, best = d.object, dist
			}
		}
	})
	return hit, best
}

func rayBox(origin, dir, lo, hi Vec3, best float32) bool {
	near, far := float32(0), best
	if far == 0 {
		far = math.MaxFloat32
	}
	for i := range 3 {
		if dir[i] == 0 {
			if origin[i] < lo[i] || origin[i] > hi[i] {
				return false
			}
			continue
		}
		a, b := (lo[i]-origin[i])/dir[i], (hi[i]-origin[i])/dir[i]
		near = max(near, min(a, b))
		far = min(far, max(a, b))
		if near > far {
			return false
		}
	}
	return true
}

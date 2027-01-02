package scene3d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Camera uses a vertical field of view in degrees, Y up and world units.
type Camera struct {
	Position, Target Vec3
	Up               Vec3
	FOV, Near, Far   float32
	// A positive Aspect overrides the viewport ratio for projection and picking.
	Aspect      float32
	OrthoHeight float32
}

func (c *Camera) fov() float32 { return mgl32.DegToRad(max(.001, min(179.999, c.FOV))) }
func (c *Camera) basis() (forward, right, up Vec3) {
	forward = unit(c.Target.Sub(c.Position), Vec3{0, 0, -1})
	right = unit(forward.Cross(unit(c.Up, Vec3{0, 1, 0})), perpendicular(forward))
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
	if c.OrthoHeight > 0 {
		c.OrthoHeight = 2.1 * r / min(1, aspect)
	}
	return true
}

// Orbit changes the azimuth and elevation in radians.
func (c *Camera) Orbit(yaw, pitch float32) {
	c.Up = Vec3{}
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
	if c.OrthoHeight > 0 {
		c.OrthoHeight = max(.0001, min(1e7, c.OrthoHeight*factor))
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
	if c.OrthoHeight > 0 {
		height = c.OrthoHeight
	}
	shift := right.Mul(-dx * height).Add(up.Mul(dy * height))
	c.Position = c.Position.Add(shift)
	c.Target = c.Target.Add(shift)
}

// Pick tests visible geometry at normalized device coordinates (-1 to 1, Y up).
// It returns the nearest leaf and world distance. Alpha textures aren't sampled.
func (s *Scene) Pick(x, y, aspect float32) (*Object, float32) {
	h, _ := s.Raycast(x, y, aspect)
	return h.Object, h.Distance
}

// Hit describes one intersected primitive. Face is the zero-based triangle,
// segment or point index. For lines Point lies on the centerline and the
// first two Barycentric components weight the segment endpoints. Indices lists the source vertices
// in that order, padded with zeroes. DistanceToRay measures the perpendicular
// gap to a point or line in world units. Triangle hits have zero gap.
type Hit struct {
	Object                     *Object
	Distance                   float32
	Point, Normal, Barycentric Vec3
	UV, UV1                    Vec2
	HasUV1                     bool
	Indices                    [3]uint32
	DistanceToRay              float32
	Face                       int
	Primitive                  Primitive
}

// Ray maps normalized viewport coordinates to a world ray.
func (c *Camera) Ray(x, y, aspect float32) (origin, dir Vec3) {
	f, r, u := c.basis()
	if c.Aspect > 0 {
		aspect = c.Aspect
	}
	if c.OrthoHeight > 0 {
		half := c.OrthoHeight * .5
		return c.Position.Add(r.Mul(x * aspect * half)).Add(u.Mul(y * half)), f
	}
	scale := float32(math.Tan(float64(c.fov()) * .5))
	return c.Position, f.Add(r.Mul(x * aspect * scale)).Add(u.Mul(y * scale)).Normalize()
}

// Raycast uses the last frame height (720 before the first frame).
func (s *Scene) Raycast(x, y, aspect float32) (Hit, bool) {
	var dst [1]Hit
	hits := (Raycaster{Limit: 1}).Intersect(s, x, y, aspect, dst[:0])
	return dst[0], len(hits) > 0
}

// RaycastViewport picks at normalized device coordinates using the given
// framebuffer dimensions for pixel-sized points and lines.
func (s *Scene) RaycastViewport(x, y float32, width, height int) (Hit, bool) {
	var dst [1]Hit
	hits := (Raycaster{Limit: 1}).IntersectViewport(s, x, y, width, height, dst[:0])
	return dst[0], len(hits) > 0
}

// RaycastRay picks along a world-space ray, independent of the active camera.
// Direction need not be normalized. Points and lines use a 90 degree cone
// projected onto a square with the last rendered viewport's pixel height.
func (s *Scene) RaycastRay(origin, direction Vec3) (Hit, bool) {
	var dst [1]Hit
	hits := (Raycaster{Limit: 1}).IntersectRay(s, origin, direction, dst[:0])
	return dst[0], len(hits) > 0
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

package scene3d

import (
	"errors"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// RenderTexture is a live camera feed for Material.View. Its storage
// is released when the last material using the feed leaves the scene.
type RenderTexture struct {
	Camera        *Camera
	width, height int
}

func NewRenderTexture(camera *Camera, width, height int) (*RenderTexture, error) {
	if camera == nil || width < 1 || height < 1 || width > 4096 || height > 4096 {
		return nil, errors.New("scene3d: invalid render texture")
	}
	return &RenderTexture{camera, width, height}, nil
}

// LOD substitutes Geometry once a rigid mesh origin is at least Distance
// units from the camera. Keep the levels ordered from near to far.
type LOD struct {
	Distance float32
	Geometry *Geometry
}

func (s *Scene) drawables(fn func(drawItem)) {
	s.walk(mgl32.Ident4(), true, func(d drawItem) {
		if d.object.Billboard {
			f, r, u := s.Camera.basis()
			for i, axis := range []Vec3{r, u, f.Mul(-1)} {
				column := axis.Mul(d.transform.Col(i).Vec3().Len())
				copy(d.transform[4*i:4*i+3], column[:])
			}
		}
		if len(d.object.Levels) > 0 && !d.object.deformable() {
			dist2 := d.transform.Col(3).Vec3().Sub(s.Camera.Position).LenSqr()
			for _, l := range d.object.Levels {
				if l.Distance*l.Distance > dist2 {
					break
				}
				if l.Geometry != nil {
					d.geometry = l.Geometry
				}
			}
		}
		if d.geometry.primitive != TriangleList {
			if s.primitiveSurfaces == nil {
				s.primitiveSurfaces = make(cache[primitiveKey, *Material])
			}
			key := primitiveKey{d.mat, d.geometry.primitive == PointList}
			d.mat, _ = s.primitiveSurfaces.get(key, primitiveKey.surface)
			d.shadows = false
		}
		fn(d)
	})
	_ = s.primitiveSurfaces.sweep(func(*Material) error { return nil })
}

func (c *Camera) projection(aspect float32, reverse bool) Mat4 {
	if c.Aspect > 0 {
		aspect = c.Aspect
	}
	near := max(.000001, c.Near)
	if c.OrthoHeight > 0 {
		near = max(0, c.Near)
	}
	far := max(near*1e5, c.Position.Sub(c.Target).Len()*20)
	if c.Far > near {
		far = c.Far
	}
	if c.OrthoHeight > 0 {
		h := c.OrthoHeight * .5
		if reverse {
			return Mat4{0: 1 / (h * aspect), 5: 1 / h, 10: 1 / (far - near), 14: far / (far - near), 15: 1}
		}
		return mgl32.Ortho(-h*aspect, h*aspect, -h, h, near, far)
	}
	if reverse {
		m := gfx.PerspectiveReverseZ(c.fov(), aspect, near)
		if c.Far > near {
			m[10] = near / (far - near)
			m[14] = m[10] * far
		}
		return m
	}
	return mgl32.Perspective(c.fov(), aspect, near, far)
}

// clipVolume holds the inward planes of a conventional OpenGL frustum.
type clipVolume [6]mgl32.Vec4

func frustum(m Mat4) clipVolume {
	var planes clipVolume
	for i := range 3 {
		planes[2*i] = m.Row(3).Add(m.Row(i))
		planes[2*i+1] = m.Row(3).Sub(m.Row(i))
	}
	return planes
}

func (planes clipVolume) contains(lo, hi Vec3) bool {
	for _, p := range planes {
		far := lo
		for i := range 3 {
			if p[i] > 0 {
				far[i] = hi[i]
			}
		}
		if p.Dot(far.Vec4(1)) < 0 {
			return false
		}
	}
	return true
}

// Light uses Trogon's world-space positions, linear color and inverse-square
// intensity. Spot cone half-angles are radians. Rectangles face Direction.
type Light = gfx.Light

const (
	LightPoint = gfx.LightPoint
	LightSpot  = gfx.LightSpot
	LightRect  = gfx.LightRect
)

func (s *Scene) PointLight(pos Vec3, hex uint32, intensity, distance float32) *Light {
	l := &Light{Position: pos, Color: RGB(hex).Vec3(), Intensity: intensity, Range: distance}
	s.Lights = append(s.Lights, l)
	return l
}
func (s *Scene) SpotLight(pos, dir Vec3, hex uint32, intensity, distance, inner, outer float32) *Light {
	l := s.PointLight(pos, hex, intensity, distance)
	l.Type, l.Direction, l.Inner, l.Outer = LightSpot, unit(dir, Vec3{0, -1, 0}), inner, outer
	return l
}
func (s *Scene) AreaLight(pos, dir Vec3, hex uint32, intensity, distance, width, height float32) *Light {
	l := s.PointLight(pos, hex, intensity, distance)
	l.Type, l.Direction, l.Width, l.Height = LightRect, unit(dir, Vec3{0, -1, 0}), width, height
	return l
}

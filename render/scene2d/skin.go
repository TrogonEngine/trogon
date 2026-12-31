package scene2d

import (
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// SkinVertex carries up to four influences. Local is relative to each bone's
// pivot in its bind frame. UV is normalized within the sprite's atlas cell.
type SkinVertex struct {
	UV      mgl32.Vec2
	Bones   [4]int
	Local   [4]mgl32.Vec2
	Weights [4]float32
}

// Skin returns a new triangle mesh, posed relative to the sprite's top left.
// Joint matrices include the bind-to-pose transform for each local point.
func Skin(vertices []SkinVertex, indices []uint32, joints []mgl32.Mat3) (*SpriteMesh, error) {
	if len(indices) == 0 || len(indices)%3 != 0 {
		return nil, fmt.Errorf("expected triangle indices")
	}
	v := make([]mgl32.Vec4, len(vertices))
	for i, a := range vertices {
		var p mgl32.Vec2
		var sum float32
		for k, w := range a.Weights {
			if w == 0 {
				continue
			}
			j := a.Bones[k]
			if !(w > 0) || j < 0 || j >= len(joints) {
				return nil, fmt.Errorf("invalid influence at vertex %d", i)
			}
			q := joints[j].Mul3x1(a.Local[k].Vec3(1))
			p = p.Add(q.Vec2().Mul(w))
			sum += w
		}
		if !(sum > 0) || !finite(sum) || !finite(p[0]) || !finite(p[1]) || !(min(a.UV[0], a.UV[1]) >= 0 && max(a.UV[0], a.UV[1]) <= 1) {
			return nil, fmt.Errorf("invalid skin vertex %d", i)
		}
		v[i] = mgl32.Vec4{p[0] / sum, p[1] / sum, a.UV[0], a.UV[1]}
	}
	m := &SpriteMesh{triangles: make([][3]mgl32.Vec4, len(indices)/3)}
	for i, j := range indices {
		if uint64(j) >= uint64(len(v)) {
			return nil, fmt.Errorf("invalid skin index %d", j)
		}
		m.triangles[i/3][i%3] = v[j]
	}
	return m, nil
}

// SpriteMesh is immutable. Multiple sprites may share a pose.
type SpriteMesh struct{ triangles [][3]mgl32.Vec4 }

func (s *Sprite) triangle(t [3]mgl32.Vec4, c Camera) [3]mgl32.Vec4 {
	sn, cs := math.Sincos(float64(s.Art.Angle))
	w, h := s.Rect.W/2, s.Rect.H/2
	for i, a := range t {
		x, y := a[0]-w, a[1]-h
		t[i][0] = c.OffsetX + (s.Rect.X+w+x*float32(cs)-y*float32(sn))*c.Scale
		t[i][1] = c.OffsetY + (s.Rect.Y+h+x*float32(sn)+y*float32(cs))*c.Scale
	}
	return t
}

func (s *Sprite) contains(c Camera, p image.Point) bool {
	for _, a := range s.Mesh.triangles {
		t := s.triangle(a, c)
		var side [3]float32
		for j, v := range t {
			u := t[(j+1)%3]
			side[j] = (u[0]-v[0])*(float32(p.Y)+.5-v[1]) - (u[1]-v[1])*(float32(p.X)+.5-v[0])
		}
		lo, hi := min(side[0], side[1], side[2]), max(side[0], side[1], side[2])
		if lo >= 0 && hi > 0 || hi <= 0 && lo < 0 {
			return true
		}
	}
	return false
}

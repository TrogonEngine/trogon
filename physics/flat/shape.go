//god3:sim

package flat

import (
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// MaxVertices is the most points a [Polygon] has.
const MaxVertices = 8

const (
	// maxCoord bounds every authored number. Results are only as fine as a
	// float32: keep a world within about 8 km of the origin.
	maxCoord = 1e6
	// minSize is the smallest width and height of a collider.
	minSize = 1e-3
)

type shapeKind uint8

const (
	kindNone shapeKind = iota
	kindCircle
	kindCapsule
	kindBox
	kindPolygon
)

// Shape is a convex shape in its own space: the hull of up to
// [MaxVertices] points, grown by a radius. The zero Shape is invalid. A
// Shape is a value; == compares it.
//
// [Circle], [Capsule] and [Box] do not fail: what uses a shape reports its
// bad dimensions.
type Shape struct {
	kind   shapeKind
	n      uint8
	radius float32
	v      [MaxVertices]mgl32.Vec2
}

// Circle is a circle around the origin. A radius of 0 is a point, which
// queries accept and colliders do not.
func Circle(radius float32) Shape { return Shape{kind: kindCircle, n: 1, radius: radius} }

// Capsule is the segment a-b grown by radius. A radius of 0 is a segment,
// which queries accept and colliders do not.
func Capsule(a, b mgl32.Vec2, radius float32) Shape {
	s := Shape{kind: kindCapsule, n: 2, radius: radius}
	s.v[0], s.v[1] = a, b
	if a == b {
		s.kind, s.n, s.v[1] = kindCircle, 1, mgl32.Vec2{}
	}
	return s
}

// Box is a box around the origin with the given half extents.
func Box(half mgl32.Vec2) Shape {
	x, y := half[0], half[1]
	s := Shape{kind: kindBox, n: 4}
	s.v = [MaxVertices]mgl32.Vec2{{-x, -y}, {x, -y}, {x, y}, {-x, y}}
	return s
}

// Polygon is a convex polygon. Its 3 to [MaxVertices] points run
// counterclockwise with +Y up, and each is a corner.
func Polygon(points ...mgl32.Vec2) (Shape, error) {
	if len(points) < 3 || len(points) > MaxVertices {
		return Shape{}, fmt.Errorf("flat: a polygon has 3 to %d points, not %d", MaxVertices, len(points))
	}
	s := Shape{kind: kindPolygon, n: uint8(len(points))}
	copy(s.v[:], points)
	if err := s.check(); err != nil {
		return Shape{}, err
	}
	return s, nil
}

// Offset returns the shape moved by d in its own space. A character's
// origin is at its feet when its shape is offset up by half its height.
func (s Shape) Offset(d mgl32.Vec2) Shape {
	for i := range s.n {
		s.v[i] = mgl32.Vec2{s.v[i][0] + d[0], s.v[i][1] + d[1]}
	}
	return s
}

// check validates a query's shape.
func (s *Shape) check() error {
	if s.kind == kindNone {
		return errors.New("flat: no shape")
	}
	if !(s.radius >= 0 && s.radius <= maxCoord) {
		return fmt.Errorf("flat: radius %v is not from 0 to %v", s.radius, maxCoord)
	}
	for i := range int(s.n) {
		if !inRange(s.v[i]) {
			return fmt.Errorf("flat: point %d %v is not finite and within %v", i, s.v[i], maxCoord)
		}
	}
	switch s.kind {
	case kindCapsule:
		if length(sub(wide(s.v[1]), wide(s.v[0]))) < minSize/10 {
			return fmt.Errorf("flat: capsule ends %v and %v are the same point", s.v[0], s.v[1])
		}
	case kindBox:
		if w, h := s.v[2][0]-s.v[0][0], s.v[2][1]-s.v[0][1]; !(w >= minSize && h >= minSize) {
			return fmt.Errorf("flat: box is %v by %v, under %v", w, h, minSize)
		}
	case kindPolygon:
		return s.checkPolygon()
	}
	return nil
}

// checkSolid validates a collider's shape: it also has an area.
func (s *Shape) checkSolid() error {
	if err := s.check(); err != nil {
		return err
	}
	if (s.kind == kindCircle || s.kind == kindCapsule) && 2*s.radius < minSize {
		return fmt.Errorf("flat: radius %v is under %v", s.radius, minSize/2)
	}
	return nil
}

// checkPolygon requires every point on the left of every edge. That also
// rejects a star, whose corners all turn left.
func (s *Shape) checkPolygon() error {
	n := int(s.n)
	area := 0.0
	for i := range n {
		a, b := wide(s.v[i]), wide(s.v[(i+1)%n])
		if length(sub(b, a)) < minSize {
			return fmt.Errorf("flat: polygon points %d and %d are under %v apart", i, (i+1)%n, minSize)
		}
		area += cross(sub(a, wide(s.v[0])), sub(b, wide(s.v[0])))
	}
	if area < 0 {
		return errors.New("flat: polygon points run clockwise; list them counterclockwise")
	}
	for i := range n {
		a, b := wide(s.v[i]), wide(s.v[(i+1)%n])
		e, _ := normalize(sub(b, a))
		for j := range n - 2 {
			k := (i + 2 + j) % n
			switch d := cross(e, sub(wide(s.v[k]), a)); {
			case d < -minSize/10:
				return fmt.Errorf("flat: polygon is not convex: point %d is outside the edge from %d to %d", k, i, (i+1)%n)
			case d < minSize/10:
				return fmt.Errorf("flat: polygon is degenerate: points %d, %d and %d are on one line", i, (i+1)%n, k)
			}
		}
	}
	return nil
}

func inRange(v mgl32.Vec2) bool {
	return math.Abs(float64(v[0])) <= maxCoord && math.Abs(float64(v[1])) <= maxCoord
}

// inradius is the radius of the largest circle that fits a box, a circle
// or a capsule.
func (s *Shape) inradius() float64 {
	if s.kind == kindBox {
		return float64(min(s.v[2][0]-s.v[0][0], s.v[2][1]-s.v[0][1])) / 2
	}
	return float64(s.radius)
}

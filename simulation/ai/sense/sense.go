// Package sense gives agents sight and hearing. [Sight] finds which targets a
// watcher sees, when it notices them and where it saw them last. [Hearing]
// tells listeners about sounds. Walls block sight and weaken sounds: both cast
// rays through the physics contract, at most a fixed number in each tick, and
// go on in the next tick where they stopped.
//
// What agents know is plain data that the game owns and saves. The same data
// gives the same result on every processor.
//
//god3:sim
package sense

import (
	"bytes"
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Caster casts a ray. A physics.Space is one.
type Caster interface {
	RayCast(origin, dir mgl32.Vec3, maxDist float32, mask uint32) (physics.Hit, bool)
}

// DefaultRays is how many rays are cast in a tick if a game does not say.
const DefaultRays = 64

type vec struct{ x, y, z float64 }

func between(a, b mgl32.Vec3) vec {
	return vec{float64(b[0]) - float64(a[0]), float64(b[1]) - float64(a[1]), float64(b[2]) - float64(a[2])}
}

func (a vec) dot(b vec) float64 { return float64(a.x*b.x) + float64(a.y*b.y) + float64(a.z*b.z) }

func (a vec) len() float64 { return math.Sqrt(a.dot(a)) }

// open reports whether no wall is between a point and a thing at b. The
// collider of the thing itself is none, nor is what it lies on: rays end a
// hair before or behind the surface of a floor.
func open(space Caster, a, b mgl32.Vec3, far float64, walls uint32, thing uuid.UUID) bool {
	if far == 0 || walls == 0 {
		return true
	}
	d := between(a, b)
	hit, ok := space.RayCast(a, mgl32.Vec3{float32(d.x), float32(d.y), float32(d.z)}, float32(far), walls)
	if !ok || hit.Entity == thing && thing != (uuid.UUID{}) {
		return true
	}
	const skin = .01 // metres
	under := -between(mgl32.Vec3{}, hit.Normal).dot(d) * (1 - float64(hit.Distance)/far)
	return hit.Normal != (mgl32.Vec3{}) && under <= skin
}

// ascending checks the order that decides who gets a ray first.
func ascending(what string, n int, id func(int) uuid.UUID) error {
	for i := 1; i < n; i++ {
		a, b := id(i-1), id(i)
		if bytes.Compare(a[:], b[:]) >= 0 {
			return fmt.Errorf("sense: %s are not in ascending order of ID: %v before %v", what, a, b)
		}
	}
	return nil
}

func positive(v float64) bool { return v >= 0 && v <= math.MaxFloat32 }

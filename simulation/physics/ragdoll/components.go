//god3:sim

package ragdoll

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock ../schema.lock

// The states of a [Ragdoll].
const (
	// Up is the animation's: the joints are where it puts them.
	Up uint8 = iota
	// Falling is asked to fall: the bodies are there after this tick.
	Falling
	// Down is the bodies': the joints and the root follow them.
	Down
	// Called is asked to get up, or to be put somewhere, after this tick.
	Called
	// Rising is the animation's again, blended with the pose it lay in, or
	// for a tick handed over to it (see [Dolls.Rise]).
	Rising
)

// Ragdoll lets its entity, the root of a skeleton, fall as jointed bodies.
// The joints are entities below it, see [Config.Joints]; its scale in the
// world is the same on every axis.
//
// Doll is all there is to author. [Dolls] changes the rest, which says with
// the [Link] of each joint where a fall is: gameplay reads State and Lie.
//
//god3:component name=physics.ragdoll id=120 version=1
type Ragdoll struct {
	// Doll names the description in [Config.Dolls]; empty cannot fall.
	Doll core.Text `god3:"id=1,name=doll,class=authored"`

	State uint8 `god3:"id=2,name=state,class=runtime,max=4,enum=up|falling|down|called|rising"`
	// Lie is how it lay when it was last told to get up.
	Lie Lie `god3:"id=3,name=lie,class=runtime,max=1,enum=back|face"`
	// Ticks is how far the blend of Length ticks has come, and while it is
	// down for how long it has hardly moved.
	Ticks  uint32 `god3:"id=4,name=ticks,class=runtime,unit=ticks"`
	Length uint32 `god3:"id=5,name=length,class=runtime,unit=ticks"`
	// Impulse at Point is the blow that it falls with.
	Impulse mgl32.Vec3 `god3:"id=6,name=impulse,class=runtime,unit=N·s"`
	Point   mgl32.Vec3 `god3:"id=7,name=point,class=runtime,unit=m"`
	// Spot and Heading are where the root goes when it gets up.
	Spot    mgl32.Vec3 `god3:"id=8,name=spot,class=runtime,unit=m"`
	Heading mgl32.Quat `god3:"id=9,name=heading,class=runtime"`
	// Layer and Mask are what its physics.character gets back.
	Layer uint32 `god3:"id=10,name=layer,class=runtime"`
	Mask  uint32 `god3:"id=11,name=mask,class=runtime"`
}

// Link is what a joint of a [Ragdoll] remembers. The plugin adds it.
//
//god3:component name=physics.ragdoll_joint id=121 version=1
type Link struct {
	// At and Turn are where the joint was in the world after the last tick
	// that it was up, and while it is down where it was when it came to rest.
	// Turn is 0 before there was one.
	At   mgl32.Vec3 `god3:"id=1,name=at,class=runtime,unit=m"`
	Turn mgl32.Quat `god3:"id=2,name=turn,class=runtime"`
	// FromAt and FromTurn are the local pose that the bodies gave it.
	FromAt   mgl32.Vec3 `god3:"id=3,name=from_at,class=runtime,unit=m"`
	FromTurn mgl32.Quat `god3:"id=4,name=from_turn,class=runtime"`
	// ToAt and ToTurn are the local pose that the animation wrote last.
	ToAt   mgl32.Vec3 `god3:"id=5,name=to_at,class=runtime,unit=m"`
	ToTurn mgl32.Quat `god3:"id=6,name=to_turn,class=runtime"`
}

// Part marks the entities that the plugin makes for a fall: the bodies, and
// what keeps two of them from colliding. They go when it ends.
//
//god3:component name=physics.ragdoll_part id=122 version=1
type Part struct {
	// Root is the entity with the [Ragdoll]: who was hit, when a query hits
	// this entity.
	Root uuid.UUID `god3:"id=1,name=root,class=runtime,ref=entity"`
}

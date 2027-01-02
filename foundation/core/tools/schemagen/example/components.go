// Package example holds sample components for tools/schemagen. Its
// generated code (schema_gen.go) and its own schema.lock are checked in, and
// its tests prove the generator end to end: schema export, the serializer
// with persistence classes, the state hasher, and the lock. The IDs here
// are recorded in this package's lock, not the engine's.
package example

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock schema.lock

// DoorState is where a door is in its cycle.
type DoorState uint8

// The door states.
const (
	DoorClosed DoorState = iota
	DoorOpening
	DoorOpen
)

// Door is a door that opens when its switch is used.
//
//god3:component name=example.door id=1 version=1
type Door struct {
	// Position of the hinge.
	Position mgl32.Vec3 `god3:"id=1,name=position,class=authored,unit=m"`
	Rotation mgl32.Quat `god3:"id=2,name=rotation,class=authored,min=-1,max=1"`
	State    DoorState  `god3:"id=3,name=state,class=runtime,max=2"`
	// Open is how far the door is open, from 0 to 1.
	Open   float32   `god3:"id=4,name=open,class=runtime,min=0,max=1"`
	Locked bool      `god3:"id=5,name=locked,class=authored"`
	Folder uint32    `god3:"id=6,name=folder,class=editor"`
	Swing  float32   `god3:"id=7,name=swing_radius,class=derived,unit=m"`
	Switch uuid.UUID `god3:"id=8,name=switch,class=authored"` // the entity that opens it
}

// Health is hit points.
//
//god3:component name=example.health id=2 version=1
type Health struct {
	Current int16      `god3:"id=1,name=current,class=runtime,min=0"`
	Max     int16      `god3:"id=2,name=max,class=authored,min=1"`
	Regen   float64    `god3:"id=3,name=regen,class=authored,unit=hp/s"`
	Tint    [4]float32 `god3:"id=4,name=tint,class=editor,min=0,max=1"`
}

// Caption is a sign's runtime text.
type Caption core.Text

// Sign is a sign with text on it.
//
//god3:component name=example.sign id=3 version=1
type Sign struct {
	// Label is the text the author wrote.
	Label   core.Text `god3:"id=1,name=label,class=authored"`
	Caption Caption   `god3:"id=2,name=caption,class=runtime"`
}

package worldtest

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// The suite's own components. Their IDs are recorded in this package's
// schema.lock, not the engine's, and sit far above the engine's range so
// they can share a registry with the engine components.
//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock schema.lock

// Body has one field of each persistence class and an entity reference.
//
//god3:component name=worldtest.body id=60001 version=1
type Body struct {
	Position mgl32.Vec3 `god3:"id=1,name=position,class=authored,unit=m"`
	Health   float32    `god3:"id=2,name=health,class=runtime,min=0,max=100"`
	Folder   uint32     `god3:"id=3,name=folder,class=editor"`
	Speed    float32    `god3:"id=4,name=speed,class=derived"`
	Target   uuid.UUID  `god3:"id=5,name=target,class=authored"`
	Count    int32      `god3:"id=6,name=count,class=runtime"`
	Mass     float64    `god3:"id=7,name=mass,class=authored,min=0"`
	Awake    bool       `god3:"id=8,name=awake,class=runtime"`
}

// Marker is a small component with a single authored field. (A component
// without fields would be the natural tag, but tools/schemagen generates
// code for it that go vet rejects.)
//
//god3:component name=worldtest.marker id=60002 version=1
type Marker struct {
	Kind uint8 `god3:"id=1,name=kind,class=authored"`
}

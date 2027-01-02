package world

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock ../../schema.lock

// Transform is an entity's placement relative to its parent, or to the
// world for an entity without one: a translation, a rotation and a
// per-axis scale, applied scale first. A new Transform is the identity.
//
//god3:component name=world.transform id=1 version=1
type Transform struct {
	// Position is the translation in the parent's space.
	Position mgl32.Vec3 `god3:"id=1,name=position,class=authored,unit=m"`
	// Rotation is a unit quaternion, written x, y, z, w.
	Rotation mgl32.Quat `god3:"id=2,name=rotation,class=authored,min=-1,max=1"`
	// Scale is the per-axis scale.
	Scale mgl32.Vec3 `god3:"id=3,name=scale,class=authored"`
}

// Parent links an entity to its parent by stable ID. Files store the
// stable ID; the world plugin resolves it to a handle when the hierarchy
// changes. A parent that does not exist reads as none: the entity is a
// root (blueprint §7, §15.7).
//
//god3:component name=world.parent id=2 version=1
type Parent struct {
	// Entity is the parent's stable ID.
	Entity uuid.UUID `god3:"id=1,name=entity,class=authored,ref=entity"`
}

// GlobalTransform is an entity's placement in world space, recomputed from
// the Transform chain by transform propagation. It is derived data: never
// stored, never hashed, never set by commands. Between a tick's propagation
// and the next it can be behind the Transforms. A resource checkpoint keeps
// it as it is; loading a world brings it up to date.
//
//god3:component name=world.global_transform id=3 version=1
type GlobalTransform struct {
	Position mgl32.Vec3 `god3:"id=1,name=position,class=derived,unit=m"`
	Rotation mgl32.Quat `god3:"id=2,name=rotation,class=derived"`
	Scale    mgl32.Vec3 `god3:"id=3,name=scale,class=derived"`
}

// EditorInfo is editor-only data about an entity: kept in scene files,
// stripped at bake, never in saves or snapshots.
//
//god3:component name=world.editor_info id=4 version=1
type EditorInfo struct {
	// Folder groups entities in the hierarchy panel; 0 is none.
	Folder uint32 `god3:"id=1,name=folder,class=editor"`
	// Label is a colour label index; 0 is none.
	Label  uint8 `god3:"id=2,name=label,class=editor"`
	Locked bool  `god3:"id=3,name=locked,class=editor"`
	Hidden bool  `god3:"id=4,name=hidden,class=editor"`
}

// Name is an entity's display name: what the editor's hierarchy and the
// agent API show for it. It is not unique and nothing in the simulation
// depends on it; an entity without one is unnamed. The text is a
// core.Text handle, so the column stays pointer-free.
//
//god3:component name=world.name id=5 version=1
type Name struct {
	Text core.Text `god3:"id=1,name=text,class=authored"`
}

// SiblingOrder is an optional editor-only fractional key on a child.
// Empty keys preserve the default UUID order.
//
//god3:component name=world.sibling_order id=12 version=1
type SiblingOrder struct {
	Key core.Text `god3:"id=1,name=key,class=editor"`
}

// IdentityTransform returns the identity Transform: no translation, no
// rotation, unit scale.
func IdentityTransform() Transform {
	return Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
}

// IdentityGlobal returns the identity GlobalTransform.
func IdentityGlobal() GlobalTransform {
	return GlobalTransform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
}

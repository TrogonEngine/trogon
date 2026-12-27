package gfx

import "github.com/go-gl/mathgl/mgl32"

// MaxHairVolumes is how many [HairVolume] a frame uses, the nearest to the
// first camera.
const MaxHairVolumes = 16

// HairVolume is a cube in which hair shades itself: the renderer counts how
// much hair light has to pass. It holds a head with all its hair, and moves
// and turns with the head. Strands whose material has a positive
// [MaterialOptics.StrandShadow] use it, and all solid meshes in it shade them.
type HairVolume struct {
	Center   mgl32.Vec3
	Rotation mgl32.Quat // the zero value does not turn
	Radius   float32    // half a side in metres, in (0,20]
}

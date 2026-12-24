package gfx

import "github.com/go-gl/mathgl/mgl32"

// GrassField is the square of ground on which plants remember who walked
// through them. Materials with [WindBend.Push] bend there. The zero value
// has none.
type GrassField struct {
	// Size is the length of a side in metres, at most 1000: 32 m with the
	// default 256 cells makes cells of 12.5 cm.
	Size float32
	// Center is the middle of the square, normally the camera.
	Center mgl32.Vec3
	// Origin is where the packet's coordinates begin in the world.
	Origin [3]float64
	// Seconds is the time of the simulation.
	Seconds float64
	// Swing is how often a freed blade swings to and fro in a second, and 0
	// is 1.7. Damping is how soon it stops: 0 is 0.22, and at 1 it does not
	// swing at all.
	Swing, Damping float32
	// Recovery is the time in seconds in which trodden plants stand up
	// again. 0 is 1.5.
	Recovery float32
	Pushers  []GrassPusher
}

// GrassPusher is something that parts the plants: a leg, a wheel, a rolling
// stone. It works on everything above and below it.
type GrassPusher struct {
	ID     uint64 // the same from frame to frame, so that nothing is skipped
	At     mgl32.Vec3
	Radius float32
	// Strength is 1 when it presses the plants flat. 0 is 1.
	Strength float32
}

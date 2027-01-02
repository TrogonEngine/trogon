package gfx

import (
	"errors"

	"github.com/go-gl/mathgl/mgl32"
)

// TrailField is the square of ground that keeps the tracks of
// [FramePacket.TrailStamps]. Materials with a [TrailSurface] show them.
// Tracks that leave the square are forgotten. The zero value keeps none.
type TrailField struct {
	// Size is the length of a side in metres, at most 1000. The renderer
	// splits it into a fixed number of cells, so a smaller square has finer
	// tracks: 25 m with the default 1024 cells makes cells of 2.4 cm.
	Size float32
	// Center is the middle of the square, normally the camera.
	Center mgl32.Vec3
	// Origin is where the packet's coordinates begin in the world. It keeps
	// the tracks in place when a large world moves its origin.
	Origin [3]float64
	// Seconds is the time of the simulation, by which tracks fill up.
	Seconds float64
	// Fill is how many metres of new snow or dust fall in a second, and
	// Level the share of the relief that the wind takes in a second.
	Fill, Level float32
	// Reset forgets all tracks when it changes.
	Reset uint32
}

// TrailShape is the form of what makes a track.
type TrailShape uint8

const (
	TrailRound TrailShape = iota // a ball, a knee, a lying body
	TrailBox                     // a wheel, a ski, a crate
	TrailFoot                    // the sole of a shoe
)

// TrailStamp is one contact with the ground.
type TrailStamp struct {
	// Serial numbers the stamps from 1 upwards. A renderer uses each number
	// once, so a packet may repeat the stamps of those before it, in case
	// one was not drawn. Stamps that end at a lower number than one before
	// begin a new count, as those of a new level do.
	Serial uint64
	Shape  TrailShape
	// From and To are the ends of the contact's way since the last stamp of
	// the same thing, on the ground as it is without tracks.
	From, To mgl32.Vec3
	// Heading is the angle about Y. At 0 a foot points along -Z.
	Heading float32
	// Half is half the width and half the length. A round shape has the
	// radius Half[0].
	Half mgl32.Vec2
	// Depth is how deep it presses, and Rim how high the ground rises beside
	// it, in metres.
	Depth, Rim float32
	// Wall is how steep the sides stand: about 0.7 in dry sand, 1.5 in mud
	// and 3 in snow. 0 is 3.
	Wall float32
	// Tread is the distance between the lugs of a tyre. 0 is a smooth one.
	Tread float32
}

// TrailSurface shows the tracks of the packet's [TrailField] on a surface
// that lies more or less flat.
type TrailSurface struct {
	// Depth is the thickness of the soft layer in metres: no track is
	// deeper.
	Depth float32 `json:"depth"`
	// Relief moves the surface itself, with its outline and its shadows, on
	// backends with displacement. Without it tracks change the light only.
	Relief bool `json:"relief,omitempty"`
	// Tint multiplies the colour where the layer is pressed down. Zero
	// leaves it.
	Tint mgl32.Vec3 `json:"tint,omitempty"`
	// Roughness replaces that of the material there. Zero leaves it.
	Roughness float32 `json:"roughness,omitempty"`
	// Wetness, from 0 to 1, is the water that gathers at the deepest places.
	Wetness float32 `json:"wetness,omitempty"`
}

func (s *TrailSurface) validate() error {
	if s == nil {
		return nil
	}
	if !(s.Depth >= .001 && s.Depth <= 2) || !inRange(0, 4, s.Tint[:]...) || !inRange(0, 1, s.Roughness, s.Wetness) {
		return errors.New("a track layer needs a depth from 0.001 to 2, a tint up to 4, and a roughness and wetness up to 1")
	}
	return nil
}

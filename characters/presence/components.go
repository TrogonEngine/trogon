package presence

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
)

//go:generate go run github.com/trogonengine/trogon/core/tools/schemagen -lock ../schema.lock

// Character puts a character of the plugin's catalog at an entity with a
// transform, and plays its face and, if its rig has clips, its body.
//
// The runtime fields are all there is to its state. After each tick the
// morph weights and the gaze are those of Script at Cursor, whatever came
// before.
//
//god3:component name=characters.character id=110 version=1
type Character struct {
	// Preset names the preset in [Config.Presets]; empty is nobody yet.
	Preset core.Text `god3:"id=1,name=preset,class=authored"`
	// Script names the performance in [Config.Scripts]; empty is the face of
	// the preset at rest. Another name starts at the beginning.
	Script core.Text `god3:"id=2,name=script,class=authored"`
	// Playing moves the cursor on each tick; off is a pause.
	Playing bool `god3:"id=3,name=playing,class=authored"`
	// Loop starts over at the end of the script instead of staying there.
	Loop bool `god3:"id=4,name=loop,class=authored"`

	// Cursor is how far the script has been played. Set it with Seek.
	Cursor uint64 `god3:"id=5,name=cursor,class=runtime,unit=ticks"`
	// Current is the script that Cursor is of, or empty to take Cursor as
	// it is for the next one.
	Current core.Text `god3:"id=6,name=current,class=runtime"`
	// Eyes and Head are the yaw and pitch of the gaze, as in
	// [characters.Frame]: for whatever moves the joints to apply, see [Turn].
	Eyes mgl32.Vec2 `god3:"id=7,name=eyes,class=runtime,unit=rad"`
	Head mgl32.Vec2 `god3:"id=8,name=head,class=runtime,unit=rad"`
	// Built names the set of parts and joints that was placed, or is 0.
	// While it is right none is placed or removed, so one that gameplay
	// destroys stays gone.
	Built uint64 `god3:"id=9,name=built,class=runtime"`

	// Speed is how fast the character goes, which picks the clips of its
	// rig's gait (see [Rig.Gait]). Gameplay sets it.
	Speed float32 `god3:"id=10,name=speed,class=authored,min=0,unit=m/s"`
	// Motion names a clip of the rig to play over the gait, such as a wave.
	// It fades in, plays once, or again and again if the clip loops, and
	// fades out, at its end or when Motion changes. Another name starts at
	// the beginning; empty is the gait.
	Motion core.Text `god3:"id=11,name=motion,class=authored"`
	// Stride is how far the gait is through its cycle, in 2⁻³² of one.
	Stride uint64 `god3:"id=12,name=stride,class=runtime"`
	// Moved is how far the motion has played, in 16.16 clip ticks of 1/60
	// s, and Moving the motion that it is of. For a clip that loops it goes
	// back by whole loops, and never to where the motion fades in.
	Moved  uint64    `god3:"id=13,name=moved,class=runtime"`
	Moving core.Text `god3:"id=14,name=moving,class=runtime"`
	// Left is the motion before, while it still fades out.
	Left core.Text `god3:"id=15,name=left,class=runtime"`
	// LeftAt is how far Left has played, as Moved.
	LeftAt uint64 `god3:"id=16,name=left_at,class=runtime"`
	// Fading is how much of its fade Left has to go, in the unit of Moved.
	Fading uint64 `god3:"id=17,name=fading,class=runtime"`
}

// DefaultCharacter is a new Character: nobody, ready to play.
func DefaultCharacter() Character { return Character{Playing: true} }

// Play starts a script from the beginning, also one that plays already.
func (c *Character) Play(script core.Text) { c.Script, c.Cursor, c.Current = script, 0, 0 }

// PlayMotion starts a motion from the beginning, also one that plays
// already.
func (c *Character) PlayMotion(clip core.Text) {
	c.leave()
	c.Motion, c.Moved, c.Moving = clip, 0, 0
}

// leave lets the motion that plays fade out from where it is. There is room
// for one, so of two that go the one with more of its fade left stays.
func (c *Character) leave() {
	if c.Moving != 0 && c.Moved > c.Fading {
		c.Left, c.LeftAt, c.Fading = c.Moving, c.Moved, c.Moved
	}
}

// Seek makes the next tick show the script at a cursor, and go on from there
// if the character is playing. Past the end is the end.
func (c *Character) Seek(ticks uint64) { c.Cursor, c.Current = ticks, 0 }

// Piece marks the parts and joints of a character, which are entities of
// their own. The plugin makes and removes them.
//
//god3:component name=characters.piece id=111 version=1
type Piece struct {
	// Character is the entity with the characters.character.
	Character uuid.UUID `god3:"id=1,name=character,class=runtime,ref=entity"`
	// Kind is 0 for a part, 1 for a joint.
	Kind uint8 `god3:"id=2,name=kind,class=runtime,max=1,enum=part|joint"`
	// Name is the part's ID in the catalog, or the joint's name in the rig.
	Name core.Text `god3:"id=3,name=name,class=runtime"`
}

// The kinds of a [Piece].
const (
	PartPiece uint8 = iota
	JointPiece
)

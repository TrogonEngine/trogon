// Package audio defines device-independent playback commands. All positions
// are in metres. Clips are immutable after publication to the audio thread.
package audio

import "uuid"

type Format struct{ Rate, Channels int }

// Device owns one callback stream. Close stops callbacks before returning.
// A failed device signals Lost. Reconfigure replaces the output format
// between callbacks.
type Device interface {
	Start(Format, func([]float32)) error
	Reconfigure(Format) error
	Lost() bool
	Close() error
}
type Bus uint8

const (
	Master Bus = iota
	Music
	SFX
	Voice
	UI
	Buses
)

func (b Bus) String() string {
	switch b {
	case Master:
		return "master"
	case Music:
		return "music"
	case SFX:
		return "sfx"
	case Voice:
		return "voice"
	case UI:
		return "ui"
	}
	return "unknown"
}

// Stream is consumed by one voice. Next must never block or allocate.
// It produces a stereo pair at the device rate, or done after draining.
type Stream interface {
	Next(rate int) (left, right float32, done bool)
}

type Clip struct {
	Stream Stream // mutually exclusive with PCM and loop points
	PCM    []float32
	Format
	LoopStart, LoopEnd int // half-open frame offsets, zero end disables looping
	// Name is what reports call the clip, such as "door_close". Playback
	// does not use it.
	Name string
}
type Pose struct {
	Position [3]float32
	// Velocity is in metres per second, for the Doppler shift of Spatial
	// sounds. A zero Velocity lets the mixer derive one from the Position
	// and Tick of successive commands about the same sound or listener.
	Velocity [3]float32
	Room     uint8
	Yaw      float32
}
type Sound struct {
	// Near is the distance in metres at which a Spatial sound has its full
	// Gain, 1 if it is zero or less. Beyond it the level falls with the
	// distance. Far, if positive, is where nothing is left of the sound.
	Near, Far float32
	Clip      *Clip
	Pose      Pose
	Gain      float32
	Bus       Bus
	Priority  int
	Spatial   bool
	// Entity is what makes the sound, if anything does, for reports that
	// match sounds to the events of a game. Playback does not use it.
	Entity uuid.UUID

	// Speed scales the playback rate and pitch, from 1/16 to 16. Zero means 1
	// and a negative value is invalid. A Stream is asked for a rate scaled by 1/Speed.
	Speed float32
	// Send is the level fed to a room's reverb, 0 to 1. A Spatial sound
	// uses the room of its Pose and any other sound the listener's room.
	Send float32
	// FadeIn and FadeOut are in seconds, up to 60. The zero value keeps
	// the mixer's own short ramp. A fading sound competes for a voice with
	// the level it has at the moment.
	FadeIn, FadeOut float32
	// NoDoppler keeps the pitch of a Spatial sound from following its
	// motion and the listener's, for music or voices placed in the world.
	NoDoppler bool
}

// Doppler sets how motion bends the pitch of Spatial sounds.
type Doppler struct {
	// Factor scales every shift, from 0 to 4: 0 turns Doppler off and 1 is
	// physical. A mixer starts at 1.
	Factor float32
	// TickRate is the number of Command ticks per second, from 1 to 10000,
	// for velocities derived from positions. Zero means 60.
	TickRate float32
}
type Kind uint8

// Each command reads the fields listed beside it, plus Kind and Tick.
const (
	Play       Kind = iota // ID, Sound: takes the ID from a sound that has it, which fades out
	Stop                   // ID, and Sound.FadeOut to override the one given to Play
	Move                   // ID, and Pose, Gain, Speed and Send of Sound
	Listener               // Sound.Pose
	Levels                 // Gains
	Door                   // From, To, Closed
	Pause                  // Paused
	SetChain               // Bus, Chain: replaces every effect of the bus
	SetReverb              // Room, Reverb
	SetDoppler             // Doppler
)

type Command struct {
	Tick     uint64
	Kind     Kind
	ID       uint32
	Sound    Sound
	Gains    [Buses]float32
	From, To uint8
	Closed   bool
	Paused   bool
	Bus      Bus
	Chain    Chain
	Room     uint8
	Reverb   Reverb
	Doppler  Doppler
}
type Output interface{ Submit(Command) bool }

// Package audio defines device-independent playback commands. All positions
// are in metres. Clips are immutable after publication to the audio thread.
package audio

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
}
type Pose struct {
	Position [3]float32
	Room     uint8
	Yaw      float32
}
type Sound struct {
	Near, Far float32 // Reference distance and optional cutoff, in metres.
	Clip      *Clip
	Pose      Pose
	Gain      float32
	Bus       Bus
	Priority  int
	Spatial   bool
}
type Kind uint8

const (
	Play Kind = iota
	Stop
	Move
	Listener
	Levels
	Door
	Pause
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
}
type Output interface{ Submit(Command) bool }

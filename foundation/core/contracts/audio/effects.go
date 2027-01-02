package audio

import "math"

// MaxEffects is the number of inserts on one bus.
const MaxEffects = 4

type EffectKind uint8

const (
	NoEffect EffectKind = iota
	LowPass
	HighPass
	BandPass // unity gain at Frequency
	Peaking
	LowShelf
	HighShelf
	Compressor
	Delay
	Saturator
	Limiter
	EffectKinds
)

// Effect is one insert. The zero value passes the signal through. Each kind
// reads only the fields listed for it; finite values outside a range are
// clamped to it. Frequency also stays below the device's Nyquist limit.
type Effect struct {
	Kind EffectKind
	// SideChain is the bus a Compressor listens to, before that bus's own
	// effects. Master, the zero value, makes it listen to its own input.
	SideChain Bus

	Frequency float32 // filters: cutoff, centre or shelf midpoint, 10 Hz and up
	Q         float32 // filters: 0.1 to 30, zero means 0.7071 (no resonance)
	Gain      float32 // dB, -36 to 36. Peaking, shelves: boost. Compressor: makeup. Saturator: drive, from 0

	Threshold float32 // dBFS, -80 to 0. Compressor: knee centre. Limiter: ceiling
	Ratio     float32 // Compressor: 1 to 100
	Knee      float32 // Compressor: dB, 0 to 40, full width of the soft knee
	Attack    float32 // Compressor: seconds to 63% of the reduction, 0.0001 to 1
	Release   float32 // Compressor, Limiter: seconds to 63% of the recovery, 0.005 to 5

	Time     float32 // Delay: seconds between echoes, up to MaxDelay
	Feedback float32 // Delay: -0.95 to 0.95 of each echo fed to the next
	Damping  float32 // Delay: 0 to 1, high frequencies lost per echo
	Wet      float32 // Delay: 0 to 1, echo level; the dry signal keeps its own
}

// MaxDelay is the longest Delay time, in seconds.
const MaxDelay = 2

// Chain is the insert effects of a bus, run from first to last.
type Chain [MaxEffects]Effect

// Reverb describes the acoustics of one room. Finite values outside a range
// are clamped to it. Zero Wet means the room has no reverb.
type Reverb struct {
	Decay    float32 // RT60 in seconds at low frequencies, 0.1 to 20
	Size     float32 // typical width in metres, 1 to 60
	Damping  float32 // 0 to 1, share of Decay lost at 5 kHz; less in a large room with a short Decay, to spare the lows
	PreDelay float32 // seconds before the reflections, 0 to 0.25
	Wet      float32 // 0 to 4. At 1 steady sound comes back as loud as it was sent
}

// Reverbs to start from.
var (
	SmallRoom = Reverb{Decay: .4, Size: 4, Damping: .5, PreDelay: .002, Wet: .35}
	Hall      = Reverb{Decay: 2.2, Size: 25, Damping: .45, PreDelay: .02, Wet: .4}
	Cave      = Reverb{Decay: 4.5, Size: 40, Damping: .3, PreDelay: .03, Wet: .6}
	Tunnel    = Reverb{Decay: 2.8, Size: 6, Damping: .15, PreDelay: .005, Wet: .6}
	Outdoors  = Reverb{Decay: .9, Size: 60, Damping: .75, PreDelay: .06, Wet: .12}
)

type parameterError string

func (e parameterError) Error() string { return string(e) }

func finite(x float32) bool { return x >= -math.MaxFloat32 && x <= math.MaxFloat32 }

// Validate reports an unknown kind, an unknown side-chain bus or a parameter
// that is not finite. It allocates nothing.
func (e Effect) Validate() error {
	switch {
	case e.Kind >= EffectKinds:
		return parameterError("audio: unknown effect kind")
	case e.SideChain >= Buses:
		return parameterError("audio: unknown side-chain bus")
	case !finite(e.Frequency):
		return parameterError("audio: effect Frequency is not finite")
	case !finite(e.Q):
		return parameterError("audio: effect Q is not finite")
	case !finite(e.Gain):
		return parameterError("audio: effect Gain is not finite")
	case !finite(e.Threshold):
		return parameterError("audio: effect Threshold is not finite")
	case !finite(e.Ratio):
		return parameterError("audio: effect Ratio is not finite")
	case !finite(e.Knee):
		return parameterError("audio: effect Knee is not finite")
	case !finite(e.Attack):
		return parameterError("audio: effect Attack is not finite")
	case !finite(e.Release):
		return parameterError("audio: effect Release is not finite")
	case !finite(e.Time):
		return parameterError("audio: effect Time is not finite")
	case !finite(e.Feedback):
		return parameterError("audio: effect Feedback is not finite")
	case !finite(e.Damping):
		return parameterError("audio: effect Damping is not finite")
	case !finite(e.Wet):
		return parameterError("audio: effect Wet is not finite")
	}
	return nil
}

// Validate returns the error of the first invalid effect.
func (c Chain) Validate() error {
	for _, e := range c {
		if err := e.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Validate reports a parameter that is not finite. It allocates nothing.
func (r Reverb) Validate() error {
	switch {
	case !finite(r.Decay):
		return parameterError("audio: reverb Decay is not finite")
	case !finite(r.Size):
		return parameterError("audio: reverb Size is not finite")
	case !finite(r.Damping):
		return parameterError("audio: reverb Damping is not finite")
	case !finite(r.PreDelay):
		return parameterError("audio: reverb PreDelay is not finite")
	case !finite(r.Wet):
		return parameterError("audio: reverb Wet is not finite")
	}
	return nil
}

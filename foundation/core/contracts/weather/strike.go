package weather

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Strike is a stroke of lightning. The game triggers it by adding it to
// each packet until Done, with its Age. All it does follows from its fields,
// so a replay, another player and a second view see the same.
//
// It draws a branching bolt, lights the clouds around From from inside, and
// lights the scene and its fog alongside the sun and moon. A flash
// requests its own local shadow subject to the view's shadow budget.
type Strike struct {
	// From is in the cloud and To where it hits, the ground or another cloud.
	From, To mgl32.Vec3
	// Seed gives it its shape and its flicker.
	Seed uint32
	// Age is the seconds since the trigger. Before 0 nothing shows, but the
	// renderer gets ready: the first strike of a game comes without a hitch
	// when it is in the packets for a second before.
	Age float32
	// Color is that of its light. 0 is a pale violet.
	Color mgl32.Vec3
	// Power is how much light a surface a kilometre away gets, in the unit
	// of the sun's colour. 0 is 4.
	Power float32
	// Width is the thickness of the glowing channel in metres. 0 is 0.35.
	// Its glare looks some ten times as wide.
	Width float32
	// NoBolt leaves the bolt out: a flash inside the clouds.
	NoBolt bool
	// Soft makes it swell and fade once instead of flickering, for players
	// whom flashes harm.
	Soft bool
}

// MaxStrikes bounds the strikes drawn at once.
const MaxStrikes = 4

// StrikeLeader is how long the bolt grows down from its cloud before the
// first flash, in seconds.
const StrikeLeader = .05

const speedOfSound = 343

func strikeHash(seed, i uint32) float32 {
	h := seed*0x9e3779b9 ^ i*0x85ebca6b
	h ^= h >> 16
	h *= 0x7feb352d
	h ^= h >> 15
	h *= 0x846ca68b
	return float32((h^h>>16)>>8) / (1 << 24)
}

// eachStroke calls f with the time and strength of each return stroke, and
// returns the time of the last.
func (s *Strike) eachStroke(f func(at, strength float32)) float32 {
	at := float32(StrikeLeader)
	f(at, 1)
	for i := range uint32(strikeHash(s.Seed, 1) * 4.99) {
		// Four strokes and gaps of some 60 ms are common.
		at += .035 + .11*strikeHash(s.Seed, 10+i)*strikeHash(s.Seed, 20+i)*2
		f(at, .3+.6*strikeHash(s.Seed, 30+i))
	}
	return at
}

// Brightness is how bright it is at its age, 0 to 1.
func (s *Strike) Brightness() float32 {
	if !(s.Age >= StrikeLeader) {
		return 0
	}
	if s.Soft {
		t := (s.Age - StrikeLeader) / .9
		if t >= 1 {
			return 0
		}
		v := t * (1 - t) * 4 * (1 - .5*t)
		return .5 * v * v
	}
	var sum float32
	last := s.eachStroke(func(at, strength float32) {
		if t := s.Age - at; t >= 0 {
			sum += strength * float32(.75*math.Exp(float64(-t/.035))+.25*math.Exp(float64(-t/.16)))
		}
	})
	// It ends, rather than fade for ever.
	return min(sum, 1) * min(max((last+.8-s.Age)/.3, 0), 1)
}

// Done reports whether nothing is left of it but its thunder.
func (s *Strike) Done() bool {
	if s.Soft {
		return s.Age >= StrikeLeader+.9
	}
	return s.Age >= s.eachStroke(func(float32, float32) {})+.8
}

// Valid reports whether s can be drawn.
func (s *Strike) Valid() bool {
	sum := s.Age + s.Power + s.Width
	for i := range 3 {
		sum += s.From[i] + s.To[i] + s.Color[i]
	}
	return sum-sum == 0 && s.Power >= 0 && s.Width >= 0 && s.From != s.To
}

// Thunder is what a strike sounds like at a place.
type Thunder struct {
	Delay    float32 // seconds from the trigger to its first sound
	Length   float32 // seconds until the sound of its far end has come
	Loudness float32 // 1 close by, 0 where it is no longer heard, some 25 km
}

// Thunder returns when and how a listener hears the strike. Sound takes
// about three seconds for a kilometre.
func (s *Strike) Thunder(ear mgl32.Vec3) Thunder {
	d := s.To.Sub(s.From)
	t := min(max(ear.Sub(s.From).Dot(d)/max(d.LenSqr(), 1e-6), 0), 1)
	near := ear.Sub(s.From.Add(d.Mul(t))).Len()
	far := max(ear.Sub(s.From).Len(), ear.Sub(s.To).Len())
	return Thunder{Delay: StrikeLeader + near/speedOfSound, Length: (far-near)/speedOfSound + .4,
		Loudness: min(1, 300/max(near, 1)) * min(max((25000-near)/5000, 0), 1)}
}

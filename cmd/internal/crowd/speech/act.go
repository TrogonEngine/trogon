package speech

import (
	"math"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
)

// Gesture is what arms and head do at a time of the line. Each group of
// words has a gesture, which is there at its first stress, and every stress
// beats it.
func (l Line) Gesture(at time.Duration) person.Gesture {
	var g person.Gesture
	for i, from := range l.Words {
		to := l.Length()
		if i+1 < len(l.Words) {
			to = l.Words[i+1]
		}
		first := from
		last := from
		for _, b := range l.Beats {
			if b >= from && b < to {
				if first == from {
					first = b
				}
				last = b
			}
		}
		up := ease(at, first-480*time.Millisecond, first-40*time.Millisecond)
		down := ease(at, last+260*time.Millisecond, last+780*time.Millisecond)
		k := min(i, person.NumGestures-1)
		g.Hold[k] = max(g.Hold[k], float32(up*(1-down)))
	}
	sum := float32(0)
	for _, h := range g.Hold {
		sum += h
	}
	for i := range g.Hold { // one goes over into the next
		g.Hold[i] /= max(sum, 1)
	}
	for _, b := range l.Beats {
		d := (at - b).Seconds()
		if d < 0 {
			d /= .09 // quick to come
		} else {
			d /= .16
		}
		g.Pulse = max(g.Pulse, float32(math.Exp(-d*d)))
	}
	return g
}

func ease(at, from, to time.Duration) float64 {
	t := min(max(float64(at-from)/float64(to-from), 0), 1)
	return t * t * (3 - 2*t)
}

// Idle is the face of somebody who only walks: blinks, and a look around now
// and then. The n-th differs from the others. It is made to be looped.
func Idle(n int) characters.Script {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	s := characters.Script{
		Expression: []characters.Track{{Morph: person.Smile, Keys: []characters.Key{{Value: .12 * float64(n%3)}, {At: ms(15000), Value: .12 * float64(n%3)}}}},
		Blink:      characters.Blink{Morph: person.Blink, Close: ms(60), Open: ms(110)},
		Gaze:       characters.Gaze{Eyes: characters.Angles{Yaw: .35, Pitch: .2}, Head: characters.Angles{Yaw: .6, Pitch: .3}},
	}
	for at := 700 + 431*n; at < 14500; at += 2300 + (at*7+n*911)%1900 {
		s.Blink.Starts = append(s.Blink.Starts, ms(at))
	}
	ahead, side := [3]float64{0, -.3, 4}, 1.6+.5*float64(n)
	if n%2 == 1 {
		side = -side
	}
	s.Gaze.Looks = []characters.Look{{Target: ahead}}
	for i, at := range []int{2600 + 700*n, 8100 + 500*n} {
		to := [3]float64{side * float64(1-2*i), 0, 3}
		s.Gaze.Looks = append(s.Gaze.Looks, characters.Look{At: ms(at), Target: ahead}, characters.Look{At: ms(at + 300), Target: to},
			characters.Look{At: ms(at + 1500), Target: to}, characters.Look{At: ms(at + 1900), Target: ahead})
	}
	return s
}

package speech_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/trogonengine/trogon/cmd/internal/crowd/speech"
)

// TestVoiceKeepsTime plays the line on a sound card that takes blocks, while
// a simulation goes on in uneven frames.
func TestVoiceKeepsTime(t *testing.T) {
	ms := func(n float64) time.Duration { return time.Duration(n * float64(time.Millisecond)) }
	dice := rand.New(rand.NewPCG(3, 4))
	for _, c := range []struct {
		name  string
		frame func(n int) time.Duration
		rate  int           // what the card really takes a second, of 48000
		most  time.Duration // off the simulation, while there is sound
		gap   float64       // the most of the line that may be silent
	}{
		{"60 a second", func(int) time.Duration { return ms(16.667) }, 48000, ms(12), 0},
		{"a card that is slow", func(int) time.Duration { return ms(16.667) }, 47700, ms(16), 0},
		{"from 4 to 70 ms", func(int) time.Duration { return ms(4 + 66*dice.Float64()) }, 48000, ms(20), 0},
		{"30 and 144 by turns", func(n int) time.Duration { return []time.Duration{ms(33.3), ms(6.9)}[n/40%2] }, 48100, ms(20), 0},
		{"a hitch of 400 ms", func(n int) time.Duration {
			if n == 100 {
				return ms(400)
			}
			return ms(16.667)
		}, 48000, ms(45), .07},
	} {
		t.Run(c.name, func(t *testing.T) {
			line := speech.Greeting()
			v := speech.NewVoice(line)
			const block = 480
			var frame, sound time.Duration // when the next ones are
			var game, since time.Duration  // where the simulation is, and since when
			var worst time.Duration
			held, blocks, n := 0, 0, 0
			for game < line.Length()-ms(100) {
				if frame <= sound {
					// A frame shows the simulation after all the time before it.
					game, since = frame, frame
					v.Follow(game)
					frame += c.frame(n)
					n++
					continue
				}
				before := v.At()
				for range block {
					if _, _, done := v.Next(48000); done {
						t.Fatalf("done at %v of %v", v.At(), line.Length())
					}
				}
				blocks++
				if v.At() == before {
					held++
				} else if off := v.At() - (game + sound - since + ms(10)); blocks > 3 {
					worst = max(worst, off.Abs())
				}
				sound += time.Duration(block) * time.Second / time.Duration(c.rate)
			}
			t.Logf("off by %v at most, silent for %d of %d blocks", worst, held, blocks)
			if worst > c.most {
				t.Errorf("off by %v, want %v at most", worst, c.most)
			}
			if gap := float64(held) / float64(blocks); gap > c.gap {
				t.Errorf("silent for %.0f %% of the line, want %.0f %%", gap*100, c.gap*100)
			}
		})
	}
}

// A voice that nobody leads is silent, and one whose simulation stands still
// stops.
func TestVoiceHolds(t *testing.T) {
	v := speech.NewVoice(speech.Greeting())
	run := func(d time.Duration) (loud float32) {
		for range int(d * 48000 / time.Second) {
			l, r, done := v.Next(48000)
			if done || l != r {
				t.Fatal("done, or not the same on both sides")
			}
			loud = max(loud, l, -l)
		}
		return loud
	}
	if l := run(time.Second); l != 0 || v.At() != 0 {
		t.Errorf("it speaks up by itself, %v loud, at %v", l, v.At())
	}
	v.Follow(600 * time.Millisecond) // in the middle of a vowel
	if l := run(100 * time.Millisecond); l < .1 {
		t.Errorf("it is only %v loud", l)
	}
	run(100 * time.Millisecond)
	at := v.At()
	if l := run(time.Second); l != 0 || v.At() != at {
		t.Errorf("%v loud, and went from %v to %v, with nobody to follow", l, at, v.At())
	}
	if n := testing.AllocsPerRun(100, func() { v.Follow(time.Second); v.Next(48000) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
	v.Follow(speech.Greeting().Length())
	v.Next(48000)
	for range 48000 / 2 {
		if _, _, done := v.Next(48000); done {
			return
		}
	}
	t.Error("it does not come to an end")
}

func TestVoicePause(t *testing.T) {
	line := speech.Greeting()
	v := speech.NewVoice(line)
	silent := func() {
		t.Helper()
		if l, r, done := v.Next(48000); done || l != 0 || r != 0 {
			t.Fatalf("paused voice produced %g, %g, done %t", l, r, done)
		}
	}
	v.Pause()
	silent()
	v.Follow(line.Length() - 20*time.Millisecond)
	for range 720 {
		v.Next(48000)
	}
	// The fade can cross the last sample. Leave the stream resumable.
	v.Pause()
	for range 960 {
		silent()
	}
	v.Follow(530 * time.Millisecond)
	var peak float32
	for range 960 {
		l, _, done := v.Next(48000)
		if done {
			t.Fatal("voice ended on resume")
		}
		peak = max(peak, l, -l)
	}
	if peak < .01 || (v.At()-550*time.Millisecond).Abs() > time.Microsecond {
		t.Fatalf("resume at %v with peak %g", v.At(), peak)
	}
}

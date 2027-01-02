package speech_test

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/crowd/speech"
)

const window = 10 * time.Millisecond

// loudness is the level of a sound in windows, in decibels over a floor of
// -50, smoothed over 30 ms.
func loudness(sound []float32) []float64 {
	n := speech.Rate * int(window) / int(time.Second)
	var out []float64
	for i := range len(sound) / n {
		sum := 0.0
		for _, v := range sound[max(i-1, 0)*n : min((i+2)*n, len(sound))] {
			sum += float64(v) * float64(v)
		}
		out = append(out, max(10*math.Log10(sum/float64(3*n)+1e-12)+50, 0))
	}
	return out
}

// correlation is that of a[i] with b[i+lag].
func correlation(a, b []float64, lag int) float64 {
	var n, sa, sb, saa, sbb, sab float64
	for i := range a {
		if j := i + lag; j >= 0 && j < len(b) {
			n, sa, sb, saa, sbb, sab = n+1, sa+a[i], sb+b[j], saa+a[i]*a[i], sbb+b[j]*b[j], sab+a[i]*b[j]
		}
	}
	return (n*sab - sa*sb) / math.Sqrt((n*saa-sa*sa)*(n*sbb-sb*sb))
}

// offset is by how much b is later than a, and how well they go together
// then.
func offset(a, b []float64) (time.Duration, float64) {
	best, at := -1.0, 0
	for lag := -30; lag <= 30; lag++ {
		if c := correlation(a, b, lag); c > best {
			best, at = c, lag
		}
	}
	return time.Duration(at) * window, best
}

// TestLipsAndSound is the heart of a talking face: the mouth opens when the
// sound gets loud.
func TestLipsAndSound(t *testing.T) {
	people, err := person.Make()
	if err != nil {
		t.Fatal(err)
	}
	line := speech.Greeting()
	parts := make([]characters.Part, len(people.Parts))
	for i, p := range people.Parts {
		parts[i] = p.Part
	}
	c, err := characters.Assemble(people.Rig.Rig, parts, people.Presets[0].Preset)
	if err != nil {
		t.Fatal(err)
	}
	perform, err := c.Perform(line.Script([3]float64{0, 0, 1}))
	if err != nil {
		t.Fatal(err)
	}
	loud := loudness(line.Sound)
	mouth := make([]float64, len(loud))
	var f characters.Frame
	for i := range mouth {
		perform.Sample(time.Duration(i)*window+window/2, &f)
		mouth[i] = people.Opening(f.Weights) * 1000
	}
	late, fit := offset(loud, mouth)
	t.Logf("the mouth is %v after the sound, correlation %.2f (%.2f with no shift)", late, fit, correlation(loud, mouth, 0))
	if late.Abs() >= 50*time.Millisecond || fit < .7 {
		t.Errorf("offset %v, want under 50 ms; correlation %.2f, want .7", late, fit)
	}
	// Every stressed syllable is heard and seen; the pauses are neither.
	for _, b := range line.Beats {
		i := int(b / window)
		if loud[i] < 25 || mouth[i] < 4 {
			t.Errorf("at %v the sound is %.0f dB over the floor and the mouth %.1f mm open", b, loud[i], mouth[i])
		}
	}
	for _, w := range line.Words {
		i := int((w - 100*time.Millisecond) / window)
		if loud[i] > 5 || mouth[i] > 1 {
			t.Errorf("before %v the sound is %.0f dB over the floor and the mouth %.1f mm open", w, loud[i], mouth[i])
		}
	}
	// A shift that a person would notice is one that this test notices.
	if l, _ := offset(loud, mouth[12:]); l.Abs() < 50*time.Millisecond {
		t.Errorf("a mouth 120 ms early passes with an offset of %v", l)
	}
}

func TestGreeting(t *testing.T) {
	l, again := speech.Greeting(), speech.Greeting()
	peak := 0.0
	for i, v := range l.Sound {
		if v != again.Sound[i] {
			t.Fatal("the same line sounds different")
		}
		if v != v {
			t.Fatal("not a number at", i)
		}
		peak = max(peak, math.Abs(float64(v)))
	}
	if peak < .5 || peak > .9 || l.Sound[0] != 0 || l.Sound[len(l.Sound)-1] != 0 {
		t.Errorf("peak %v, ends %v and %v", peak, l.Sound[0], l.Sound[len(l.Sound)-1])
	}
	if d := l.Length(); d < 4*time.Second || d > 9*time.Second || len(l.Beats) != 8 || len(l.Words) != 4 {
		t.Errorf("%v long, %d beats, %d groups of words", d, len(l.Beats), len(l.Words))
	}
	if dir := os.Getenv("TROGON_CROWD_OUT"); dir != "" {
		b := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
		b = binary.LittleEndian.AppendUint32(b, speech.Rate)
		b = binary.LittleEndian.AppendUint32(b, 2*speech.Rate)
		b = append(b, 2, 0, 16, 0, 'd', 'a', 't', 'a')
		b = binary.LittleEndian.AppendUint32(b, uint32(2*len(l.Sound)))
		for _, v := range l.Sound {
			b = binary.LittleEndian.AppendUint16(b, uint16(int16(v*32767)))
		}
		binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
		if err := os.WriteFile(filepath.Join(dir, "greeting.wav"), b, 0o644); err != nil {
			t.Error(err)
		}
	}
}

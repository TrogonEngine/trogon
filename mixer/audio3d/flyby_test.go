package audio3d_test

import (
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/mixer/audio3d"
)

// A source passes a listener that walks forward at a fixed speed. The source
// approaches, rests relative to the listener, then passes 1.5 m to the right,
// or straight through the listener, and departs. Control updates happen once per 256-frame callback, as on a
// device, and the whole path runs on the CPU without an output device.
const (
	flybyRate    = 48000
	flybyBlock   = 256
	flybyTone    = 440
	flybySpeed   = 343.
	flybyWalk    = 10.
	flybySeconds = 3.5
)

// flybyPose returns forward positions and velocities in m/s. The default
// listener faces negative Z, so forward distance f maps to Z = -f.
func flybyPose(t, offset float64) (listener, source, listenerV, sourceV audio3d.Vec3) {
	f := 50 - 30*min(t, 1) + 10*min(max(t-1, 0), 1) - 30*max(t-2, 0)
	v := -30.
	if t >= 1 && t < 2 {
		v = flybyWalk
	}
	return audio3d.Vec3{Z: -flybyWalk * t}, audio3d.Vec3{X: offset, Z: -f},
		audio3d.Vec3{Z: -flybyWalk}, audio3d.Vec3{Z: -v}
}

// flybyExpected is the textbook moving-observer, moving-source ratio
// (c + vL·u) / (c + vS·u), with u pointing from listener to source.
func flybyExpected(t, offset float64) float64 {
	l, s, lv, sv := flybyPose(t, offset)
	d := audio3d.Vec3{X: s.X - l.X, Y: s.Y - l.Y, Z: s.Z - l.Z}
	n := math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
	proj := func(v audio3d.Vec3) float64 { return (v.X*d.X + v.Y*d.Y + v.Z*d.Z) / n }
	return (flybySpeed + proj(lv)) / (flybySpeed + proj(sv))
}

var flybyInput = sync.OnceValue(func() monoPCM {
	tone := make(monoPCM, int(1.2*flybySeconds*flybyRate))
	for i := range tone {
		tone[i] = float32(.5 * math.Sin(2*math.Pi*flybyTone*float64(i)/flybyRate))
	}
	return tone
})

// monoTap passes the resampled source through unchanged, so the pitch path
// can be compared across read sizes without the panner's per-read ramps.
type monoTap struct{}

func (monoTap) Channels() int { return 1 }
func (monoTap) Reset()        {}
func (monoTap) Mix(dst, mono []float32, _ audio3d.Cue) error {
	for i, x := range mono {
		dst[i] += x
	}
	return nil
}

// renderFlyby reads the voice in chunks of the given size. The pose is
// updated before the first read of every control block.
func renderFlyby(t testing.TB, r audio3d.Renderer, chunk int, offset float64) []float32 {
	t.Helper()
	tone := flybyInput()
	listener := audio3d.Listener{}
	point := func(t float64) (audio3d.Listener, audio3d.Point, float64) {
		l, s, lv, sv := flybyPose(t, offset)
		listener.Position = l
		p := audio3d.Point{Position: s, Gain: 1, Reference: 100}
		ratio, err := listener.Doppler(p, lv, sv, flybySpeed)
		if err != nil {
			panic(err)
		}
		return listener, p, ratio
	}
	l, p, ratio := point(0)
	cue, err := l.Locate(p)
	if err != nil {
		t.Fatal(err)
	}
	moving, err := audio3d.NewDopplerReader(&tone, ratio)
	if err != nil {
		t.Fatal(err)
	}
	voice, err := audio3d.NewVoice(moving, r, cue)
	if err != nil {
		t.Fatal(err)
	}
	ch := r.Channels()
	out := make([]float32, ch*int(flybySeconds*flybyRate))
	for block := 0; block < len(out); block += ch * flybyBlock {
		l, p, ratio := point(float64(block/ch) / flybyRate)
		cue, err := l.Locate(p)
		if err != nil || moving.SetRatio(ratio) != nil || voice.SetCue(cue) != nil {
			t.Fatal(block, ratio, cue, err)
		}
		end := min(block+ch*flybyBlock, len(out))
		for i := block; i < end; i += ch * chunk {
			b := out[i:min(i+ch*chunk, end)]
			if n, err := voice.ReadFloat32s(b); n != len(b) || err != nil {
				t.Fatal(i, n, err)
			}
		}
	}
	return out
}

// flybyPitch counts interpolated upward zero crossings of the left channel
// between two times and returns the frequency in Hz.
func flybyPitch(out []float32, from, to float64) float64 {
	first, last, cycles := -1., 0., -1
	for i := int(from * flybyRate); i < int(to*flybyRate); i++ {
		a, b := out[2*i], out[2*i+2]
		if a <= 0 && b > 0 {
			x := float64(i) + float64(a/(a-b))
			if first < 0 {
				first = x
			}
			last = x
			cycles++
		}
	}
	return float64(cycles) * flybyRate / (last - first)
}

func TestMovingSourceFlyby(t *testing.T) {
	for _, offset := range []float64{1.5, 0} {
		t.Logf("lateral offset %g m", offset)
		if !slices.Equal(renderFlyby(t, monoTap{}, flybyBlock, offset), renderFlyby(t, monoTap{}, 37, offset)) {
			t.Fatal("pitch path depends on the read size inside a control block")
		}
		out := renderFlyby(t, &audio3d.Stereo{}, flybyBlock, offset)
		for _, phase := range []struct {
			name     string
			from, to float64
		}{{"approach", .25, .75}, {"rest", 1.25, 1.75}, {"departure", 2.75, 3.25}} {
			var want float64
			const steps = 1000
			for i := range steps {
				want += flybyExpected(phase.from+(phase.to-phase.from)*(float64(i)+.5)/steps, offset)
			}
			want *= flybyTone / float64(steps)
			got := flybyPitch(out, phase.from, phase.to)
			cents := 1200 * math.Log2(got/want)
			t.Logf("%s: %.2f Hz, expected %.2f Hz (%+.2f cents)", phase.name, got, want, cents)
			if math.Abs(cents) > 1 {
				t.Fatal(phase.name, got, want)
			}
		}

		// A clean tone has a bounded slope and curvature. A dropped, repeated
		// or misaligned sample appears as a spike in the second difference,
		// most likely at a block seam or where the source crosses the listener.
		var slope, curve, seam, minRMS, maxRMS float64
		minRMS = 1
		for i := 2; i < len(out)/2; i++ {
			for c := range 2 {
				x0, x1, x2 := float64(out[2*i-4+c]), float64(out[2*i-2+c]), float64(out[2*i+c])
				slope = max(slope, math.Abs(x2-x1))
				curve = max(curve, math.Abs(x2-2*x1+x0))
				if i%flybyBlock <= 1 {
					seam = max(seam, math.Abs(x2-2*x1+x0))
				}
			}
		}
		const window = flybyRate / 20
		for i := 0; i+window <= len(out)/2; i += flybyBlock {
			var power float64
			for _, x := range out[2*i : 2*(i+window)] {
				power += float64(x * x)
			}
			rms := math.Sqrt(power / window)
			minRMS, maxRMS = min(minRMS, rms), max(maxRMS, rms)
		}
		t.Logf("max |Δ| %.4f, max |Δ²| %.5f (seams %.5f), 50 ms RMS %.4f..%.4f", slope, curve, seam, minRMS, maxRMS)
		// Peak slope of a 0.5 sine at 500 Hz is 0.0327 per sample, and peak
		// curvature is 0.00214. The equal-power RMS of the stereo pair is 0.354.
		if slope > .034 || curve > .0025 || seam > .0025 || minRMS < .35 || maxRMS > .358 {
			t.Fatal("discontinuity", slope, curve, seam, minRMS, maxRMS)
		}
	}
}

func BenchmarkMovingSourceFlyby(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		renderFlyby(b, &audio3d.Stereo{}, flybyBlock, 1.5)
	}
	b.ReportMetric(b.Elapsed().Seconds()/float64(b.N)/flybySeconds, "s/audio-s")
}

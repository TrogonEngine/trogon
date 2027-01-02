package voice

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// speech is something like a vowel: a tone of 150 Hz with overtones.
func speech(n int, from int) []float32 {
	out := make([]float32, n)
	for i := range out {
		t := float64(from+i) / Rate
		for h := 1; h <= 12; h++ {
			out[i] += float32(.2 / float64(h) * math.Sin(2*math.Pi*150*float64(h)*t))
		}
	}
	return out
}

func pieces(e *Encoder, samples []float32) (out [][]byte) {
	e.Push(samples, func(b []byte) { out = append(out, bytes.Clone(b)) })
	return out
}

func level(s []float32) float64 {
	sum := 0.
	for _, v := range s {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(max(len(s), 1)))
}

func play(t *Talker, n, rate int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i], _, _ = t.Next(rate)
	}
	return out
}

func TestQuality(t *testing.T) {
	in := speech(Rate, 0)
	var out []float32
	for _, p := range pieces(&Encoder{}, in) {
		if err := Check(p); err != nil {
			t.Fatal(err)
		}
		var s [Frame]float32
		decode(p, &s)
		out = append(out, s[:]...)
	}
	if len(out) != len(in) {
		t.Fatalf("%d samples of %d", len(out), len(in))
	}
	diff := make([]float32, len(in))
	for i := range in {
		diff[i] = out[i] - in[i]
	}
	if db := 20 * math.Log10(level(in)/level(diff[Frame:])); db < 25 {
		t.Errorf("the noise is %.1f dB below the voice, want 25", db)
	}
}

func TestSilenceIsNotSent(t *testing.T) {
	e := &Encoder{}
	quiet := make([]float32, Rate)
	for i := range quiet {
		quiet[i] = float32(i%2)*.004 - .002
	}
	if n := len(pieces(e, quiet)); n != 0 {
		t.Errorf("%d pieces of silence", n)
	}
	talk := pieces(e, speech(10*Frame, 0))
	if len(talk) != 11 || !e.Talking() {
		t.Errorf("%d pieces for 10, want one more from before the word", len(talk))
	}
	rest := pieces(e, quiet)
	if len(rest) != hang+1 || rest[len(rest)-1][1]&flagLast == 0 || rest[0][1] != 0 || e.Talking() {
		t.Errorf("%d pieces after the end", len(rest))
	}
	// A key that is let go ends the speech with one piece.
	pieces(e, speech(2*Frame+7, 0))
	n := 0
	e.Stop(func(b []byte) {
		if n++; b[1]&flagLast == 0 {
			t.Error("the last piece does not say so")
		}
	})
	e.Stop(func([]byte) { n++ })
	if n != 1 {
		t.Errorf("Stop sent %d pieces", n)
	}
	e.Gate = -1
	if n := len(pieces(e, quiet)); n != Rate/Frame {
		t.Errorf("%d pieces with an open microphone", n)
	}
	pieces(e, []float32{float32(math.NaN()), float32(math.Inf(1)), 5, -5})
}

// Pieces that come late, twice and out of order play as if they had not.
func TestTalkerOrder(t *testing.T) {
	all := pieces(&Encoder{}, speech(40*Frame, 0))
	clean, shuffled := NewTalker(3), NewTalker(3)
	var a, b []float32
	for i := range all {
		if err := clean.Push(all[i]); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			shuffled.Push(all[0])
		} else if j := (i - 1) ^ 1 + 1; j < len(all) { // pairs change places
			shuffled.Push(all[j])
			shuffled.Push(all[j])
		} else {
			shuffled.Push(all[i])
		}
		a = append(a, play(clean, Frame*3, 48000)...)
		b = append(b, play(shuffled, Frame*3, 48000)...)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("sample %d is %g, want %g", i, b[i], a[i])
		}
	}
	if clean.Lost() != 0 || level(a[20*Frame*3:]) < .1 {
		t.Errorf("%d lost, level %g", clean.Lost(), level(a))
	}
}

func TestTalkerLoss(t *testing.T) {
	all := pieces(&Encoder{}, speech(200*Frame, 0))
	v := NewTalker(3)
	rng := rand.New(rand.NewPCG(1, 1))
	var out []float32
	missing := 0
	for i, p := range all {
		if i > 0 && i < 190 && rng.IntN(10) == 0 {
			missing++
		} else {
			v.Push(p)
		}
		out = append(out, play(v, Frame, Rate)...)
	}
	if int(v.Lost()) != missing {
		t.Errorf("made up %d pieces of %d", v.Lost(), missing)
	}
	for i := 10; i < 190; i++ {
		if l := level(out[i*Frame : (i+1)*Frame]); l < .03 {
			t.Errorf("a hole at piece %d: level %g", i, l)
		}
	}
	// Nothing more comes, and no last piece: it falls silent, and a new
	// speech starts again.
	play(v, 40*Frame, Rate)
	if v.Talking() || level(play(v, Frame, Rate)) != 0 {
		t.Error("it goes on without pieces")
	}
	if v.Push(all[20]) != nil || v.Talking() {
		t.Error("an old piece starts a new speech")
	}
	e := &Encoder{number: 5000}
	for _, p := range pieces(e, speech(20*Frame, 0)) {
		v.Push(p)
		out = play(v, Frame, Rate)
	}
	if !v.Talking() || level(out) < .1 {
		t.Error("the next speech is not heard")
	}
	v.Close()
	if _, _, done := v.Next(Rate); !done {
		t.Error("Close does not end the sound")
	}
}

// A player who falls silent and speaks again at once has sent the start of the
// second speech before the end of the first is played.
func TestTalkerShortPause(t *testing.T) {
	const first, second = 20, 30
	for _, pause := range []int{1, 2, 3, 4, 9} {
		samples := speech(first*Frame, 0)
		samples = append(samples, make([]float32, (hang+pause)*Frame)...)
		start := len(samples) / Frame
		samples = append(samples, speech(second*Frame, 0)...)

		e, v := &Encoder{}, NewTalker(DefaultDelay)
		var out []float32
		speeches := 0
		for i := range start + second {
			for _, p := range pieces(e, samples[i*Frame:(i+1)*Frame]) {
				if p[1]&flagLast != 0 {
					speeches++
				}
				if err := v.Push(p); err != nil {
					t.Fatal(err)
				}
			}
			out = append(out, play(v, Frame, Rate)...)
		}
		if speeches != 1 {
			t.Fatalf("a pause of %d pieces ends %d speeches", pause, speeches)
		}
		// The interpolation adds a few samples to the delay.
		for i := start + DefaultDelay + 1; i < start+second; i++ {
			if l := level(out[i*Frame : (i+1)*Frame]); l < .1 {
				t.Errorf("a pause of %d pieces: piece %d of the second speech has level %g", pause, i-start-DefaultDelay, l)
			}
		}
		if v.Lost() != 0 {
			t.Errorf("a pause of %d pieces: %d pieces made up", pause, v.Lost())
		}
	}
}

// A new session counts its pieces from 1 again. The one who listens keeps the
// talker, whether the same player comes back or another gets the number.
func TestTalkerNewSession(t *testing.T) {
	const pause = given + DefaultDelay + 5
	for _, spoken := range []int{1, 20, 500} {
		for _, quiet := range []int{0, 4, pause} {
			v := NewTalker(DefaultDelay)
			if spoken > 1 { // the numbers start again from 0 on the way
				v.next.Store(math.MaxUint32 - 10)
				v.newest.Store(math.MaxUint32 - 11)
			}
			e := &Encoder{Gate: -1}
			for i := range spoken {
				for _, p := range pieces(e, speech(Frame, i*Frame)) {
					v.Push(p)
				}
				play(v, Frame, Rate)
			}
			play(v, quiet*Frame, Rate) // the session broke off: no last piece
			e = &Encoder{Gate: -1}
			for i := range 30 {
				for _, p := range pieces(e, speech(Frame, i*Frame)) {
					v.Push(p)
				}
				if l := level(play(v, Frame, Rate)); i > DefaultDelay && l < .1 {
					t.Errorf("%d pieces before, %d of silence: piece %d of the new session has level %g", spoken, quiet, i, l)
					break
				}
			}
		}
	}
}

// However many pieces are lost, what comes after them is heard, and the lost
// ones take as long as they would have.
func TestTalkerGap(t *testing.T) {
	const before, after = 30, 6
	for _, delay := range []int{1, DefaultDelay, 8, 32} {
		for lost := range 25 {
			e, v := &Encoder{Gate: -1}, NewTalker(delay)
			var out []float32
			for i := range before + lost + after {
				for _, p := range pieces(e, speech(Frame, i*Frame)) {
					if i < before || i >= before+lost {
						v.Push(p)
					}
				}
				out = append(out, play(v, Frame, Rate)...)
			}
			e.Stop(func(p []byte) { v.Push(p) })
			out = append(out, play(v, (delay+3)*Frame, Rate)...)

			heard, last := 0, 0
			for i := before + delay; i < len(out)/Frame; i++ {
				if level(out[i*Frame:(i+1)*Frame]) > .1 {
					heard, last = heard+1, i
				}
			}
			if heard != after {
				t.Errorf("delay %d, %d lost: %d loud pieces after them, want %d", delay, lost, heard, after)
			}
			if want := before + lost + after + delay - 1; last != want {
				t.Errorf("delay %d, %d lost: the end is played at %d, want %d", delay, lost, last, want)
			}
			if v.Talking() {
				t.Errorf("delay %d, %d lost: it does not end", delay, lost)
			}
		}
	}
}

// While the mixer is paused nobody reads the voice. After that the player hears
// what is said then, not what was said before the pause.
func TestTalkerPaused(t *testing.T) {
	for _, pause := range []int{window + 1, 100, 1000} {
		v := NewTalker(DefaultDelay)
		v.next.Store(math.MaxUint32 - 80) // the numbers start again on the way
		v.newest.Store(math.MaxUint32 - 81)
		said := 0
		push := func() {
			said++
			b := make([]byte, pieceSize)
			binary.BigEndian.PutUint32(b[2:], uint32(said))
			binary.BigEndian.PutUint16(b[6:], uint16(said*8)) // its level says when
			if err := v.Push(b); err != nil {
				t.Fatal(err)
			}
		}
		heard := func() int { return int(math.Round(float64(play(v, Frame, Rate)[Frame-1]) * 32768 / 8)) }
		for range 50 {
			push()
			heard()
		}
		for range pause {
			push()
		}
		for i := range 60 {
			push()
			old := said - heard()
			if old != said && old > DefaultDelay+2 || i > DefaultDelay+2 && old == said {
				t.Fatalf("pause of %d pieces: %d after it, the player hears number %d of %d", pause, i, said-old, said)
			}
		}
		if v.Lost() != 0 {
			t.Errorf("pause of %d pieces: %d were made up", pause, v.Lost())
		}
	}
}

// The two computers' clocks differ. The delay must not grow.
func TestDrift(t *testing.T) {
	for _, rate := range []int{47800, 48200} {
		v, e := NewTalker(3), &Encoder{}
		sum := 0
		for i := range 3000 { // a minute
			for _, p := range pieces(e, speech(Frame, i*Frame)) {
				v.Push(p)
			}
			play(v, Frame*3*rate/48000, 48000)
			if d := int(v.newest.Load()) - int(v.next.Load()); d > 3+extra+1 {
				t.Fatalf("rate %d: %d pieces wait", rate, d)
			}
			if !v.Talking() {
				sum++
			}
		}
		if sum > 0 {
			t.Errorf("rate %d: the speech broke off", rate)
		}
	}
}

func TestMalformedPieces(t *testing.T) {
	good := pieces(&Encoder{}, speech(Frame, 0))[0]
	SetTalker(good, 9)
	if Check(good) != nil || TalkerOf(good) != 9 {
		t.Fatal("a good piece")
	}
	v := NewTalker(1)
	for i, change := range []func([]byte) []byte{
		func(b []byte) []byte { return nil },
		func(b []byte) []byte { return b[:len(b)-1] },
		func(b []byte) []byte { b[1] = 2; return b },
		func(b []byte) []byte { b[8] = 89; return b },
		func(b []byte) []byte { clear(b[2:6]); return b },
	} {
		if v.Push(change(bytes.Clone(good))) == nil {
			t.Errorf("bad piece %d was taken", i)
		}
	}
	rng := rand.New(rand.NewPCG(4, 4))
	for range 20000 {
		b := bytes.Clone(good)
		for range 1 + rng.IntN(6) {
			b[rng.IntN(headSize)] = byte(rng.Uint32())
		}
		_ = v.Push(b)
		for _, s := range play(v, 50, 8000) {
			if s != s || s > 4 || s < -4 {
				t.Fatalf("it plays %g", s)
			}
		}
	}
}

// The game pushes while the mixer plays. Run it with -race.
func TestTalkerConcurrent(t *testing.T) {
	v := NewTalker(2)
	all := pieces(&Encoder{}, speech(3000*Frame, 0))
	var wg sync.WaitGroup
	wg.Go(func() {
		for _, p := range all {
			v.Push(p)
			for v.Talking() && v.newest.Load()-v.next.Load() > 5 {
				time.Sleep(time.Microsecond)
			}
		}
		v.Close()
	})
	for {
		s, _, done := v.Next(48000)
		if done {
			break
		}
		if s > 2 || s < -2 {
			t.Fatalf("it plays %g", s)
		}
	}
	wg.Wait()
}

func TestNextAllocatesNothing(t *testing.T) {
	v, e := NewTalker(3), &Encoder{}
	talk := speech(Frame, 0)
	send := func(b []byte) { v.Push(b) }
	if n := testing.AllocsPerRun(200, func() {
		e.Push(talk, send)
		for range Frame * 3 {
			v.Next(48000)
		}
	}); n != 0 {
		t.Errorf("%g allocations for each piece", n)
	}
}

// One player speaks through a server to another, over links that lose 5%.
func TestThroughServer(t *testing.T) {
	network, err := netcode.NewNetwork(3, netcode.Link{Delay: 40 * time.Millisecond, Jitter: 20 * time.Millisecond, Loss: .05})
	if err != nil {
		t.Fatal(err)
	}
	at := func(i int) netip.AddrPort { return netip.AddrPortFrom(netip.MustParseAddr("10.0.0.1"), uint16(1000+i)) }
	open := func(i int) *netcode.Endpoint {
		e, err := netcode.NewEndpoint(network.Port(at(i)), netcode.Config{Key: netcode.GenerateKey(), Authorize: func(netcode.PublicKey) bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	server, ends := open(0), []*netcode.Endpoint{open(1), open(2)}
	var players, sessions []*netcode.Peer
	for _, e := range ends {
		p, err := e.Dial(0, at(0), server.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		players = append(players, p)
	}
	encoder, talker := &Encoder{}, NewTalker(DefaultDelay)
	var heard []float32
	spoken := 0
	for frame := range 600 {
		now := time.Duration(frame) * time.Second / 50
		server.Poll(now)
		for ev, ok := server.NextEvent(); ok; ev, ok = server.NextEvent() {
			sessions = append(sessions, ev.Peer)
		}
		for i, from := range sessions {
			for b, ok := from.RecvVoice(); ok; b, ok = from.RecvVoice() {
				if Check(b) != nil {
					t.Fatal("a bad piece")
				}
				SetTalker(b, uint8(i+1))
				for j, to := range sessions {
					if j != i {
						_ = to.SendVoice(b)
					}
				}
			}
		}
		server.Flush(now)
		for i, e := range ends {
			e.Poll(now)
			if i == 0 && len(sessions) == 2 && players[0].Connected() && frame > 100 {
				encoder.Push(speech(Frame, spoken), func(b []byte) { _ = players[0].SendVoice(b) })
				spoken += Frame
			}
			if i == 1 {
				for b, ok := players[1].RecvVoice(); ok; b, ok = players[1].RecvVoice() {
					if TalkerOf(b) == 0 || talker.Push(b) != nil {
						t.Fatal("the server did not say who speaks")
					}
				}
				heard = append(heard, play(talker, Frame, Rate)...)
			}
			e.Flush(now)
		}
	}
	quiet := 0
	for i := 130; i < 600; i++ {
		if level(heard[i*Frame:(i+1)*Frame]) < .03 {
			quiet++
		}
	}
	if lost := talker.Lost(); lost > 80 || quiet > 8 {
		t.Errorf("%d of 470 pieces were made up, %d were silent", lost, quiet)
	}
}

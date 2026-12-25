package characters

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const ms = time.Millisecond

// frame is the authored animation rate used for lip timing, 30 per second.
const frame = time.Second / 30

func performer(t *testing.T) *Character {
	t.Helper()
	r, parts, preset := fixture()
	parts[1].Morphs = []string{"smile", "blink", "aa", "oh", "brow"}
	c, err := Assemble(r, parts, preset)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func weight(f Frame, morph string) float64 {
	i := slices.IndexFunc(f.Weights, func(w Weight) bool { return w.Morph == morph })
	return f.Weights[i].Value
}

func script() Script {
	return Script{
		Expression: []Track{
			{"smile", []Key{{0, 1}}}, {"aa", []Key{{0, .5}}}, {"blink", []Key{{0, .25}}},
			{"brow", []Key{{0, 0}, {400 * ms, 1}}},
		},
		Speech: Speech{Blend: 20 * ms, Mouth: []string{"smile"}, Cues: []Cue{
			{At: 100 * ms, Viseme: "aa", Weight: 1}, {At: 200 * ms, Viseme: "oh", Weight: .5}, {At: 300 * ms},
		}},
		Blink: Blink{Morph: "blink", Starts: []time.Duration{150 * ms}, Close: 50 * ms, Open: 100 * ms},
		Gaze: Gaze{
			Eyes:  Angles{Yaw: .5, Pitch: .3},
			Head:  Angles{Yaw: 1, Pitch: .5},
			Looks: []Look{{At: 0, Target: [3]float64{0, 0, 1}}, {At: 400 * ms, Target: [3]float64{4, 0, 1}}},
		},
	}
}

func TestPerformancePrecedence(t *testing.T) {
	c := performer(t)
	p, err := c.Perform(script())
	if err != nil {
		t.Fatal(err)
	}
	var f Frame
	for _, tc := range []struct {
		at                           time.Duration
		smile, aa, oh, blink, browUp float64
	}{
		{50 * ms, 1, .5, 0, .25, .125},      // expression only
		{110 * ms, .5, .75, 0, .25, .275},   // halfway into the first viseme
		{150 * ms, 0, 1, 0, .25, .375},      // speech owns the mouth, expression the brows
		{175 * ms, 0, 1, 0, .625, .4375},    // the blink closes over the expression
		{200 * ms, 0, 1, 0, 1, .5},          // fully closed as the next viseme starts
		{250 * ms, 0, 0, .5, .625, .625},    // reopening
		{310 * ms, .5, .25, .25, .25, .775}, // halfway back to rest
		{350 * ms, 1, .5, 0, .25, .875},     // rest returns the mouth to the expression
	} {
		p.Sample(tc.at, &f)
		for morph, want := range map[string]float64{"smile": tc.smile, "aa": tc.aa, "oh": tc.oh, "blink": tc.blink, "brow": tc.browUp} {
			if got := weight(f, morph); math.Abs(got-want) > 1e-12 {
				t.Errorf("%v %s = %v, want %v", tc.at, morph, got, want)
			}
		}
	}

	// Reversing the order lets the expression hold its tracked morphs over
	// speech and blinks; speech still silences the untracked viseme.
	s := script()
	s.Order = []Layer{LayerBlink, LayerSpeech, LayerExpression}
	if p, err = c.Perform(s); err != nil {
		t.Fatal(err)
	}
	p.Sample(200*ms, &f)
	if !slices.Equal(f.Weights, []Weight{{"aa", .5}, {"blink", .25}, {"brow", .5}, {"oh", 0}, {"smile", 1}}) {
		t.Fatal(f.Weights)
	}
	p.Sample(250*ms, &f)
	if weight(f, "oh") != .5 {
		t.Fatal(f.Weights)
	}
}

func TestGazeLimits(t *testing.T) {
	c := performer(t)
	g := Gaze{Eyes: Angles{Yaw: .5, Pitch: .3}, Head: Angles{Yaw: 1, Pitch: .5}}
	dir := func(yaw, pitch float64) [3]float64 {
		return [3]float64{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), math.Cos(yaw) * math.Cos(pitch)}
	}
	for _, tc := range []struct {
		target     [3]float64
		eyes, head Angles
	}{
		{[3]float64{0, 0, 2}, Angles{}, Angles{}},
		{dir(.3, -.2), Angles{.3, -.2}, Angles{}},
		{dir(-1.2, .6), Angles{-.5, .3}, Angles{-.7, .3}},
		{dir(2, -1), Angles{.5, -.3}, Angles{1, -.5}},
		{[3]float64{0, 0, -1}, Angles{.5, 0}, Angles{1, 0}},
	} {
		g.Looks = []Look{{At: 0, Target: tc.target}}
		p, err := c.Perform(Script{Gaze: g})
		if err != nil {
			t.Fatal(err)
		}
		var f Frame
		p.Sample(time.Second, &f)
		for _, pair := range [][2]float64{
			{f.Eyes.Yaw, tc.eyes.Yaw}, {f.Eyes.Pitch, tc.eyes.Pitch}, {f.Head.Yaw, tc.head.Yaw}, {f.Head.Pitch, tc.head.Pitch},
		} {
			if math.Abs(pair[0]-pair[1]) > 1e-12 {
				t.Errorf("%v: eyes %v head %v", tc.target, f.Eyes, f.Head)
				break
			}
		}
	}

	// Targets interpolate between looks; no looks keeps the gaze forward.
	p, err := c.Perform(script())
	if err != nil {
		t.Fatal(err)
	}
	var f Frame
	p.Sample(100*ms, &f)
	if want := math.Atan2(1, 1); math.Abs(f.Eyes.Yaw+f.Head.Yaw-want) > 1e-12 || f.Eyes.Yaw != .5 {
		t.Errorf("eyes %v head %v", f.Eyes, f.Head)
	}
	if p, err = c.Perform(Script{}); err != nil {
		t.Fatal(err)
	}
	p.Sample(time.Second, &f)
	if f.Eyes != (Angles{}) || f.Head != (Angles{}) || !slices.Equal(f.Weights, []Weight{{"aa", 0}, {"blink", 0}, {"brow", 0}, {"oh", 0}, {"smile", .3}}) {
		t.Fatal(f)
	}
}

func bits(f Frame) []uint64 {
	out := []uint64{math.Float64bits(f.Eyes.Yaw), math.Float64bits(f.Eyes.Pitch), math.Float64bits(f.Head.Yaw), math.Float64bits(f.Head.Pitch)}
	for _, w := range f.Weights {
		out = append(out, math.Float64bits(w.Value))
	}
	return out
}

func TestReplayIsBitIdentical(t *testing.T) {
	c := performer(t)
	a, err := c.Perform(script())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(script())
	if err != nil {
		t.Fatal(err)
	}
	var decoded Script
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	b, err := c.Perform(decoded)
	if err != nil {
		t.Fatal(err)
	}
	times := make([]time.Duration, 500)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range times {
		times[i] = time.Duration(rng.Int64N(int64(500 * ms)))
	}
	var fa, fb Frame
	first := make(map[time.Duration][]uint64)
	for _, at := range times {
		a.Sample(at, &fa)
		first[at] = bits(fa)
	}
	rng.Shuffle(len(times), func(i, j int) { times[i], times[j] = times[j], times[i] })
	for _, at := range times {
		b.Sample(at, &fb)
		if !slices.Equal(bits(fb), first[at]) {
			t.Fatalf("replay differs at %v", at)
		}
	}
	if got := testing.AllocsPerRun(100, func() { a.Sample(175*ms, &fa) }); got != 0 {
		t.Errorf("%g allocations per sample", got)
	}
}

func dominant(f Frame) string {
	best, morph := 0.0, ""
	for _, w := range f.Weights {
		if (w.Morph == "aa" || w.Morph == "oh") && w.Value > best {
			best, morph = w.Value, w.Morph
		}
	}
	return morph
}

func TestSeekAndPauseKeepLipTiming(t *testing.T) {
	c := performer(t)
	// Cues land on authored frames at least two frames apart.
	s := Script{Speech: Speech{Blend: frame}}
	rng := rand.New(rand.NewPCG(3, 4))
	for at, i := 2*frame, 0; at < 4*time.Second; at, i = at+time.Duration(2+rng.IntN(5))*frame, i+1 {
		viseme := [...]string{"aa", "oh", ""}[i%3]
		w := 0.0
		if viseme != "" {
			w = .5 + rng.Float64()/2
		}
		s.Speech.Cues = append(s.Speech.Cues, Cue{At: at, Viseme: viseme, Weight: w})
	}
	p, err := c.Perform(s)
	if err != nil {
		t.Fatal(err)
	}
	// authored is the viseme of the cue that starts at or before at.
	authored := func(at time.Duration) string {
		v := ""
		for _, cue := range s.Speech.Cues {
			if cue.At <= at {
				v = cue.Viseme
			}
		}
		return v
	}

	// Render at a jittery rate with pauses and seeks. The cursor is the speech
	// audio position: it stops while paused and jumps on seek.
	var (
		f, again, prev        Frame
		cursor, last          time.Duration
		paused                int
		seeks, pauses, onsets int
	)
	for step := 0; cursor < 4*time.Second && step < 10000; step++ {
		switch r := rng.IntN(100); {
		case paused > 0:
			paused--
		case r < 3:
			paused, pauses = 1+rng.IntN(20), pauses+1
		case r < 6:
			cursor, seeks = time.Duration(rng.Int64N(int64(4*time.Second))), seeks+1
		default:
			cursor += 5*ms + time.Duration(rng.Int64N(int64(20*ms)))
		}
		p.Sample(cursor, &f)
		if p.Sample(cursor, &again); !slices.Equal(bits(f), bits(again)) {
			t.Fatalf("replay at %v differs", cursor)
		}
		if paused > 0 && step > 0 && cursor == last && !slices.Equal(bits(f), bits(prev)) {
			t.Fatalf("pose moved while paused at %v", cursor)
		}
		// The dominant viseme was authored no more than one frame ago,
		// wherever the cursor came from.
		if d := dominant(f); d != authored(cursor) && d != authored(cursor-frame) {
			t.Fatalf("%v shows %q, authored %q then %q", cursor, d, authored(cursor-frame), authored(cursor))
		}
		// Crossing a cue in less than a frame must show its viseme.
		for _, cue := range s.Speech.Cues {
			if cue.Viseme != "" && last < cue.At && cue.At < cursor && cursor-last < frame {
				if weight(f, cue.Viseme) == 0 {
					t.Fatalf("cue at %v is silent at %v", cue.At, cursor)
				}
				onsets++
			}
		}
		last, prev = cursor, Frame{Weights: slices.Clone(f.Weights)}
	}
	if seeks == 0 || pauses == 0 || onsets == 0 {
		t.Fatalf("schedule covered %d seeks, %d pauses and %d onsets", seeks, pauses, onsets)
	}
}

type ramp []float64

func (ramp) Pose(at time.Duration, dst []float64) []float64 {
	return append(dst[:0], at.Seconds(), 2*at.Seconds())
}

func TestPerformerLeavesBodyUnchanged(t *testing.T) {
	c := performer(t)
	p, err := c.Perform(script())
	if err != nil {
		t.Fatal(err)
	}
	actor := Performer[[]float64]{Face: p, Body: ramp{}}
	var face, want Frame
	var body []float64
	for _, at := range []time.Duration{0, 175 * ms, 90 * ms} {
		body = actor.Sample(at, &face, body)
		p.Sample(at, &want)
		if !slices.Equal(body, ramp{}.Pose(at, nil)) || !slices.Equal(bits(face), bits(want)) {
			t.Fatalf("%v: body %v face %v", at, body, face)
		}
	}
}

func TestInvalidScripts(t *testing.T) {
	c := performer(t)
	for _, tc := range []struct {
		name, want string
		mutate     func(*Script)
	}{
		{"expression", "unknown morph", func(s *Script) { s.Expression[0].Morph = "lost" }},
		{"order missing", "order", func(s *Script) { s.Order = []Layer{LayerSpeech, LayerBlink} }},
		{"order repeated", "order", func(s *Script) { s.Order = []Layer{LayerSpeech, LayerBlink, LayerSpeech} }},
		{"order empty", "order", func(s *Script) { s.Order = []Layer{} }},
		{"negative blend", "blend", func(s *Script) { s.Speech.Blend = -1 }},
		{"mouth", "unknown morph", func(s *Script) { s.Speech.Mouth = []string{"lost"} }},
		{"viseme", "unknown morph", func(s *Script) { s.Speech.Cues[0].Viseme = "lost" }},
		{"cue weight", "invalid weight", func(s *Script) { s.Speech.Cues[0].Weight = 2 }},
		{"rest weight", "rest cue", func(s *Script) { s.Speech.Cues[2].Weight = .5 }},
		{"negative cue", "cue 0", func(s *Script) { s.Speech.Cues[0].At = -1 }},
		{"cue order", "cue 1", func(s *Script) { s.Speech.Cues[1].At = 50 * ms }},
		{"cue inside blend", "cue 1", func(s *Script) { s.Speech.Cues[1].At = 110 * ms }},
		{"blink morph", "unknown morph", func(s *Script) { s.Blink.Morph = "" }},
		{"blink close", "positive", func(s *Script) { s.Blink.Close = 0 }},
		{"blink open", "positive", func(s *Script) { s.Blink.Open = -1 }},
		{"blink overlap", "overlaps", func(s *Script) { s.Blink.Starts = append(s.Blink.Starts, 200*ms) }},
		{"negative blink", "blink 0", func(s *Script) { s.Blink.Starts[0] = -1 }},
		{"eye limit", "limits", func(s *Script) { s.Gaze.Eyes.Yaw = -1 }},
		{"head limit", "limits", func(s *Script) { s.Gaze.Head.Pitch = math.NaN() }},
		{"look order", "look 1", func(s *Script) { s.Gaze.Looks[1].At = 0 }},
		{"negative look", "look 0", func(s *Script) { s.Gaze.Looks[0].At = -1 }},
		{"look target", "non-finite", func(s *Script) { s.Gaze.Looks[0].Target[1] = math.Inf(1) }},
		{"look pivot", "pivot", func(s *Script) { s.Gaze.Looks[0].Target = [3]float64{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := script()
			tc.mutate(&s)
			p, err := c.Perform(s)
			if p != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, %v", p, err)
			}
		})
	}
}

// From its length on a performance stays as it is, and not before.
func TestPerformanceLength(t *testing.T) {
	actor, err := Assemble(Rig{ID: "r", BindPose: "b", Slots: []Slot{{ID: "s"}}},
		[]Part{{ID: "p", Slot: "s", Rig: "r", BindPose: "b", Source: "x", Rights: "x", Morphs: []string{"a", "b", "lid"}}}, Preset{ID: "c", Parts: []string{"p"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		script Script
		want   time.Duration
	}{
		{"empty", Script{}, 0},
		{"expression", Script{Expression: []Track{{Morph: "a", Keys: []Key{{At: 10 * ms}, {At: 70 * ms, Value: 1}}}}}, 70 * ms},
		{"speech", Script{Speech: Speech{Blend: 20 * ms, Cues: []Cue{{At: 30 * ms, Viseme: "a", Weight: 1}, {At: 60 * ms}}}}, 80 * ms},
		{"blink", Script{Blink: Blink{Morph: "lid", Starts: []time.Duration{0, 50 * ms}, Close: 10 * ms, Open: 30 * ms}}, 90 * ms},
		{"gaze", Script{Gaze: Gaze{Eyes: Angles{1, 1}, Looks: []Look{{Target: [3]float64{0, 0, 1}}, {At: 40 * ms, Target: [3]float64{1, 0, 1}}}}}, 40 * ms},
		{"the latest", Script{Expression: []Track{{Morph: "a", Keys: []Key{{At: 10 * ms, Value: 1}}}}, Blink: Blink{Morph: "lid", Starts: []time.Duration{0}, Close: 10 * ms, Open: 30 * ms}}, 40 * ms},
		{"all time", Script{Speech: Speech{Blend: ms, Cues: []Cue{{At: math.MaxInt64, Viseme: "a", Weight: 1}}}}, math.MaxInt64},
	} {
		p, err := actor.Perform(c.script)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := p.Length(); got != c.want {
			t.Errorf("%s lasts %v, want %v", c.name, got, c.want)
			continue
		}
		var end, at Frame
		p.Sample(c.want, &end)
		if c.want > 0 && c.want < time.Hour {
			if p.Sample(c.want-ms, &at); reflect.DeepEqual(at, end) {
				t.Errorf("%s is over before its end", c.name)
			}
		}
		if c.want < time.Hour {
			for _, more := range []time.Duration{1, ms, time.Second, time.Hour} {
				if p.Sample(c.want+more, &at); !reflect.DeepEqual(at, end) {
					t.Errorf("%s changes %v after its end", c.name, more)
				}
			}
		}
	}
}

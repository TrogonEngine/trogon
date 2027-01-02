// Package speech says a line: it makes the sound of it with a small formant
// synthesiser, and from the same phones the shapes of the mouth and the beats
// that a gesture goes with. Nobody has to understand it, but every syllable
// is where the script says.
package speech

import (
	"slices"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
)

// Rate is how many samples a second of sound has.
const Rate = 24000

// Blend is how long the mouth takes from one shape to the next. It is in the
// middle of its way when the sound changes.
const Blend = 66 * time.Millisecond

// Line is something to say. All times are from its start.
type Line struct {
	Sound []float32 // mono, at Rate
	Cues  []characters.Cue
	Beats []time.Duration // the middle of each stressed syllable
	Words []time.Duration // the start of each group of words
}

// Length is how long the line takes.
func (l Line) Length() time.Duration {
	return time.Duration(len(l.Sound)) * time.Second / Rate
}

// said is a phone in a line.
type said struct {
	phone  string
	ms     int
	stress bool
}

// greeting is "Hello! A hundred of us walk these roads. And I stop to say:
// good morning!"
var greeting = []said{
	{"-", 250, false},
	{"h", 70, false}, {"eh", 80, false}, {"l", 70, false}, {"ow", 270, true},
	{"-", 330, false},
	{"ah", 80, false}, {"h", 70, false}, {"ah", 120, true}, {"n", 70, false}, {"d", 50, false}, {"r", 70, false}, {"ih", 80, false}, {"d", 60, false},
	{"ah", 80, false}, {"v", 70, false}, {"ah", 120, false}, {"s", 100, false},
	{"w", 80, false}, {"ao", 170, true}, {"k", 100, false},
	{"dh", 70, false}, {"iy", 110, false}, {"z", 80, false}, {"r", 80, false}, {"ow", 240, true}, {"d", 60, false}, {"z", 120, false},
	{"-", 400, false},
	{"ae", 90, false}, {"n", 70, false}, {"d", 50, false}, {"ay", 190, true}, {"s", 100, false}, {"t", 70, false}, {"aa", 170, true}, {"p", 100, false},
	{"t", 70, false}, {"uw", 80, false}, {"s", 110, false}, {"ey", 230, true},
	{"-", 260, false},
	{"g", 80, false}, {"uh", 110, false}, {"d", 70, false}, {"m", 90, false}, {"ao", 200, true}, {"r", 80, false}, {"n", 80, false}, {"ih", 110, false}, {"ng", 160, false},
	{"-", 500, false},
}

// Greeting is the line that the sample says.
func Greeting() Line { return say(greeting) }

func say(text []said) Line {
	l := Line{Sound: synthesise(text)}
	var at time.Duration
	last := characters.Cue{At: -Blend}
	paused := true
	for _, s := range text {
		p, long := phones[s.phone], time.Duration(s.ms)*time.Millisecond
		if s.phone != "-" && paused {
			l.Words = append(l.Words, at)
		}
		paused = s.phone == "-"
		if s.stress {
			l.Beats = append(l.Beats, at+long/2)
		}
		cue := characters.Cue{At: max(at-Blend/2, 0), Viseme: p.viseme, Weight: p.weight}
		if p.viseme == "" && s.phone != "-" { // the tongue does it, the lips go on
			at += long
			continue
		}
		if cue.At-last.At >= Blend && (cue.Viseme != last.Viseme || cue.Weight != last.Weight) {
			l.Cues = append(l.Cues, cue)
			last = cue
		}
		at += long
		if p.glide != "" && long > 2*Blend { // the second half of a diphthong
			q := phones[p.glide]
			last = characters.Cue{At: at - long*2/5 - Blend/2, Viseme: q.viseme, Weight: q.weight}
			l.Cues = append(l.Cues, last)
		}
	}
	return l
}

// phone is how a sound is made and what the lips do meanwhile.
type phone struct {
	f      [3]float64 // the formants in Hz
	voice  float64    // how loud the voice is
	breath float64    // noise through the throat
	hiss   float64    // noise at the teeth or the lips, around hissAt
	hissAt float64
	burst  bool   // silence, then the hiss
	glide  string // what it ends as

	viseme string
	weight float64
}

var phones = map[string]phone{
	"-":  {f: [3]float64{500, 1500, 2500}},
	"aa": {f: [3]float64{750, 1120, 2450}, voice: 1, viseme: person.VisemeOpen, weight: 1},
	"ah": {f: [3]float64{640, 1190, 2390}, voice: .85, viseme: person.VisemeOpen, weight: .62},
	"ae": {f: [3]float64{680, 1700, 2420}, voice: .95, viseme: person.VisemeOpen, weight: .75},
	"ao": {f: [3]float64{580, 860, 2410}, voice: 1, viseme: person.VisemeRound, weight: 1},
	"eh": {f: [3]float64{530, 1840, 2480}, voice: .85, viseme: person.VisemeWide, weight: 1},
	"ih": {f: [3]float64{390, 1990, 2550}, voice: .65, viseme: person.VisemeWide, weight: .65},
	"iy": {f: [3]float64{280, 2250, 3000}, voice: .62, viseme: person.VisemeWide, weight: .8},
	"uh": {f: [3]float64{440, 1020, 2240}, voice: .7, viseme: person.VisemeSmall, weight: .8},
	"uw": {f: [3]float64{310, 880, 2240}, voice: .6, viseme: person.VisemeSmall, weight: 1},
	"ow": {f: [3]float64{500, 900, 2400}, voice: 1, glide: "uw", viseme: person.VisemeRound, weight: 1},
	"ay": {f: [3]float64{740, 1200, 2450}, voice: 1, glide: "ih", viseme: person.VisemeOpen, weight: .95},
	"ey": {f: [3]float64{520, 1800, 2500}, voice: .95, glide: "iy", viseme: person.VisemeWide, weight: 1},
	"r":  {f: [3]float64{400, 1200, 1600}, voice: .42, viseme: person.VisemeSmall, weight: .5},
	"l":  {f: [3]float64{360, 1050, 2700}, voice: .42, viseme: person.VisemeRest, weight: .6},
	"w":  {f: [3]float64{300, 650, 2200}, voice: .35, viseme: person.VisemeSmall, weight: .7},
	"m":  {f: [3]float64{270, 1000, 2200}, voice: .2, viseme: person.VisemeShut, weight: 1},
	"n":  {f: [3]float64{280, 1500, 2500}, voice: .2, viseme: person.VisemeRest, weight: .3},
	"ng": {f: [3]float64{280, 2100, 2700}, voice: .2, viseme: person.VisemeRest, weight: .3},
	"h":  {f: [3]float64{560, 1500, 2500}, breath: .16},
	"s":  {f: [3]float64{320, 1600, 2600}, hiss: .16, hissAt: 6200, viseme: person.VisemeRest, weight: .3},
	"z":  {f: [3]float64{280, 1600, 2600}, voice: .14, hiss: .10, hissAt: 6000, viseme: person.VisemeRest, weight: .3},
	"v":  {f: [3]float64{280, 1200, 2300}, voice: .2, hiss: .04, hissAt: 4000, viseme: person.VisemeTeeth, weight: 1},
	"dh": {f: [3]float64{300, 1400, 2500}, voice: .22, hiss: .03, hissAt: 4500, viseme: person.VisemeRest, weight: .35},
	"d":  {f: [3]float64{260, 1700, 2600}, voice: .08, hiss: .12, hissAt: 3800, burst: true},
	"t":  {f: [3]float64{350, 1700, 2600}, hiss: .20, hissAt: 4600, burst: true, viseme: person.VisemeRest, weight: .2},
	"k":  {f: [3]float64{350, 1700, 2300}, hiss: .20, hissAt: 1900, burst: true, viseme: person.VisemeRest, weight: .2},
	"g":  {f: [3]float64{260, 1500, 2200}, voice: .08, hiss: .12, hissAt: 1700, burst: true, viseme: person.VisemeRest, weight: .2},
	"p":  {f: [3]float64{350, 900, 2200}, hiss: .16, hissAt: 900, burst: true, viseme: person.VisemeShut, weight: 1},
}

// Script is what a face does while it says the line: lips, brows, blinks and
// a look at whoever listens, which is at a point from its head, then away and
// back.
func (l Line) Script(listener [3]float64) characters.Script {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	end := l.Length()
	s := characters.Script{
		Speech: characters.Speech{Cues: l.Cues, Blend: Blend, Mouth: []string{person.Smile}},
		Blink:  characters.Blink{Morph: person.Blink, Close: ms(60), Open: ms(110)},
		Gaze:   characters.Gaze{Eyes: characters.Angles{Yaw: .30, Pitch: .22}, Head: characters.Angles{Yaw: .6, Pitch: .35}},
	}
	smile := characters.Track{Morph: person.Smile, Keys: []characters.Key{{At: 0, Value: .2}, {At: end - ms(650), Value: .15}, {At: end - ms(350), Value: .9}, {At: end, Value: .6}}}
	brows := characters.Track{Morph: person.Brows, Keys: []characters.Key{{}}}
	for _, b := range l.Beats {
		if last := brows.Keys[len(brows.Keys)-1].At; b-ms(160) > last {
			brows.Keys = append(brows.Keys, characters.Key{At: b - ms(160)}, characters.Key{At: b, Value: .8}, characters.Key{At: b + ms(220)})
		}
	}
	s.Expression = []characters.Track{smile, brows}
	// People blink where they pause.
	for _, w := range l.Words {
		s.Blink.Starts = append(s.Blink.Starts, max(w-ms(170), 0))
	}
	s.Blink.Starts = append(s.Blink.Starts, l.Beats[2]+ms(150), end-ms(260))
	slices.Sort(s.Blink.Starts)
	// "A hundred of us": a glance at the others and back.
	if len(l.Words) > 1 {
		aside := [3]float64{listener[0] + 1.1*listener[2], listener[1] - .05, listener[2]}
		at := l.Words[1]
		s.Gaze.Looks = []characters.Look{{At: 0, Target: listener}, {At: at + ms(80), Target: listener}, {At: at + ms(210), Target: aside}, {At: at + ms(850), Target: aside}, {At: at + ms(1000), Target: listener}}
	}
	return s
}

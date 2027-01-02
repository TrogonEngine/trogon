package studio

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
)

type trackKind string

const (
	bodyTrack       trackKind = "joint"
	speechTrackKind trackKind = "speech"
	blinkTrack      trackKind = "blink"
	gazeTrack       trackKind = "gaze"
	expressionTrack trackKind = "expression"
)

type timelineTrack struct {
	kind  trackKind
	name  string
	times []time.Duration
}

func keyTimes[T any](keys []T, at func(T) time.Duration) []time.Duration {
	times := make([]time.Duration, len(keys))
	for i, k := range keys {
		times[i] = at(k)
	}
	return times
}

func (v *poseEditor) faceTracks(asm *character.Assembly) error {
	s := v.sample.Line().Script
	clip, err := asm.Character.Compile(s.Expression)
	if err != nil {
		return err
	}
	v.expression = clip
	v.tracks = []timelineTrack{
		{speechTrackKind, "Speech", keyTimes(s.Speech.Cues, func(k characters.Cue) time.Duration { return k.At })},
		{gazeTrack, "Gaze", keyTimes(s.Gaze.Looks, func(k characters.Look) time.Duration { return k.At })},
	}
	for _, w := range asm.Controls() {
		v.morphs = append(v.morphs, w.Morph)
	}
	if len(v.morphs) > 0 {
		v.tracks = append(v.tracks, timelineTrack{blinkTrack, "Blinks", s.Blink.Starts})
	}
	// Prefer viseme names when cycling, but support arbitrary morph names.
	for _, viseme := range []bool{true, false} {
		for _, m := range v.morphs {
			if strings.HasPrefix(m, "viseme.") == viseme {
				v.mouths = append(v.mouths, m)
			}
		}
	}
	for _, name := range v.morphs {
		var times []time.Duration
		for _, tr := range s.Expression {
			if tr.Morph == name {
				times = keyTimes(tr.Keys, func(k characters.Key) time.Duration { return k.At })
				break
			}
		}
		v.tracks = append(v.tracks, timelineTrack{expressionTrack, name, times})
	}
	return nil
}

func (v *poseEditor) expressionValue() float64 {
	// Speech or blinks may override a morph in the final sample. Editing
	// must start from the underlying expression, even during a crossfade.
	v.weights = v.expression.Sample(v.sample.Cursor(), v.weights)
	for _, w := range v.weights {
		if w.Morph == v.name() {
			return w.Value
		}
	}
	return 0
}

func (v *poseEditor) cue() characters.Cue {
	at := v.sample.Cursor()
	cues := v.sample.Line().Script.Speech.Cues
	i := sort.Search(len(cues), func(i int) bool { return cues[i].At > at })
	if i == 0 {
		return characters.Cue{At: at}
	}
	k := cues[i-1]
	k.At = at
	return k
}

func (v *poseEditor) blink() characters.Blink {
	b := v.sample.Line().Script.Blink
	if b.Morph == "" {
		b.Morph = v.morphs[0]
		if slices.Contains(v.morphs, "blink") {
			b.Morph = "blink"
		}
		b.Close, b.Open = 60*time.Millisecond, 100*time.Millisecond
	}
	return b
}

func (v *poseEditor) look() characters.Look {
	k := characters.Look{At: v.sample.Cursor(), Target: [3]float64{0, 0, 1}}
	keys := v.sample.Line().Script.Gaze.Looks
	i, on := v.selected()
	switch {
	case len(keys) == 0:
	case i == len(keys):
		k.Target = keys[i-1].Target
	case i == 0 || on:
		k.Target = keys[i].Target
	default:
		a, b := keys[i-1], keys[i]
		f := float64(k.At-a.At) / float64(b.At-a.At)
		for j, x := range a.Target {
			k.Target[j] = x + f*(b.Target[j]-x)
		}
	}
	return k
}

// Change a key in the journal's private copy. Source and destination
// positions come from the same ordered times as the displayed timeline.
func editTimed[T any](items *[]T, times []time.Duration, at, to time.Duration, action string, k T) error {
	i, found := slices.BinarySearch(times, at)
	if len(*items) != len(times) {
		return fmt.Errorf("track changed, reopen the timeline")
	}
	switch action {
	case "delete", "move":
		if !found {
			return fmt.Errorf("select a key first")
		}
		if action == "delete" {
			*items = slices.Delete(*items, i, i+1)
			return nil
		}
		j, busy := slices.BinarySearch(times, to)
		if busy {
			return fmt.Errorf("there is already a key at %s", clock(to))
		}
		*items = slices.Delete(*items, i, i+1)
		if j > i {
			j--
		}
		*items = slices.Insert(*items, j, k)
	default:
		if found {
			(*items)[i] = k
		} else {
			*items = slices.Insert(*items, i, k)
		}
	}
	return nil
}

func (v *poseEditor) editFace(s *characters.Script, action string, dir int, to time.Duration, typed *float64) error {
	tr := v.tracks[v.track]
	at := v.sample.Cursor()
	step := func(w float64) float64 {
		if typed != nil {
			return *typed
		}
		return max(0, min(1, w+float64(dir)*weightStep))
	}
	switch tr.kind {
	case speechTrackKind:
		k := v.cue()
		k.At = to
		switch action {
		case "viseme":
			n := len(v.mouths) + 1
			i := (slices.Index(v.mouths, k.Viseme) + 1 + dir + n) % n
			if i == 0 {
				k.Viseme, k.Weight = "", 0
			} else {
				if k.Viseme == "" {
					k.Weight = 1
				}
				k.Viseme = v.mouths[i-1]
			}
		case "weight":
			if k.Viseme == "" {
				return fmt.Errorf("select a viseme before changing its weight")
			}
			k.Weight = step(k.Weight)
		case "blend":
			if dir > 0 && s.Speech.Blend > math.MaxInt64-10*time.Millisecond {
				return fmt.Errorf("speech blend too long")
			}
			s.Speech.Blend = max(0, s.Speech.Blend+time.Duration(dir)*10*time.Millisecond)
			if typed != nil {
				var err error
				s.Speech.Blend, err = typedMillis(*typed)
				return err
			}
			return nil
		}
		return editTimed(&s.Speech.Cues, tr.times, at, to, action, k)
	case blinkTrack:
		b := &s.Blink
		if b.Morph == "" {
			*b = v.blink()
		}
		switch action {
		case "morph":
			n := len(v.morphs)
			b.Morph = v.morphs[(slices.Index(v.morphs, b.Morph)+dir+n)%n]
		case "close", "open":
			d := &b.Close
			if action == "open" {
				d = &b.Open
			}
			if dir > 0 && *d > math.MaxInt64-10*time.Millisecond {
				return fmt.Errorf("blink duration too long")
			}
			*d = max(time.Millisecond, *d+time.Duration(dir)*10*time.Millisecond)
			if typed != nil {
				var err error
				if *d, err = typedMillis(*typed); err != nil {
					return err
				}
			}
			if b.Open > math.MaxInt64-b.Close {
				return fmt.Errorf("blink duration too long")
			}
		default:
			return editTimed(&b.Starts, tr.times, at, to, action, to)
		}
		return nil
	case gazeTrack:
		k := v.look()
		k.At = to
		if len(s.Gaze.Looks) == 0 && s.Gaze.Eyes == (characters.Angles{}) && s.Gaze.Head == (characters.Angles{}) {
			s.Gaze.Eyes = characters.Angles{Yaw: .5, Pitch: .35}
			s.Gaze.Head = characters.Angles{Yaw: 1, Pitch: .5}
		}
		for i, field := range []string{"x", "y", "z"} {
			if field == action {
				k.Target[i] += float64(dir) * .1
				if typed != nil {
					k.Target[i] = *typed
				}
			}
		}
		return editTimed(&s.Gaze.Looks, tr.times, at, to, action, k)
	case expressionTrack:
		i := slices.IndexFunc(s.Expression, func(t characters.Track) bool { return t.Morph == tr.name })
		if i < 0 {
			i = len(s.Expression)
			s.Expression = append(s.Expression, characters.Track{Morph: tr.name})
		}
		k := characters.Key{At: to, Value: v.expressionValue()}
		if action == "weight" {
			k.Value = step(k.Value)
		}
		keys := &s.Expression[i].Keys
		if err := editTimed(keys, tr.times, at, to, action, k); err != nil {
			return err
		}
		if len(*keys) == 0 {
			s.Expression = slices.Delete(s.Expression, i, i+1)
		}
		return nil
	}
	return fmt.Errorf("unknown face track")
}

// typedMillis reads the unit that the durations of a face are typed in.
func typedMillis(v float64) (time.Duration, error) {
	if v > math.MaxInt64/4/float64(time.Millisecond) {
		return 0, errors.New("This duration is too long")
	}
	return time.Duration(math.Round(v * float64(time.Millisecond))), nil
}

func (e *studio) changeFace(action string, dir int, typed *float64) error {
	c := &e.char
	v := c.pose
	line := v.sample.Line().ID
	at := v.sample.Cursor()
	if action == "move" {
		at = v.stepTime(dir)
		if at == v.sample.Cursor() {
			return nil
		}
	}
	err := c.ed.Edit("Edit face track", func(p *character.Preset) error {
		if c.line >= len(p.Lines) || p.Lines[c.line].ID != line {
			return fmt.Errorf("line changed")
		}
		return v.editFace(&p.Lines[c.line].Script, action, dir, at, typed)
	})
	if err != nil {
		return err
	}
	e.status = "Edited " + v.name() + "    /    Ctrl+Z to undo"
	return e.loadPose(line, v.tracks[v.track], at)
}

func (v *poseEditor) faceRows(row func(string, string, string, ...number)) string {
	millis := func(d time.Duration, lo float64) number {
		return number{unit: "ms", now: float64(d) / float64(time.Millisecond), lo: lo, hi: endless}
	}
	switch v.tracks[v.track].kind {
	case speechTrackKind:
		k := v.cue()
		row("viseme", "Viseme", orElse(strings.TrimPrefix(k.Viseme, "viseme."), "Rest"))
		row("weight", "Weight", fmt.Sprintf("%.2f", k.Weight), number{now: k.Weight, hi: 1})
		row("blend", "Blend", v.sample.Line().Script.Speech.Blend.String(), millis(v.sample.Line().Script.Speech.Blend, 0))
		return "Select Rest to release the mouth. Blend applies to all speech cues."
	case blinkTrack:
		b := v.blink()
		row("morph", "Morph", b.Morph)
		row("close", "Close", b.Close.String(), millis(b.Close, 1))
		row("open", "Open", b.Open.String(), millis(b.Open, 1))
		return "Add a key to start a blink. The morph and durations apply to every blink."
	case gazeTrack:
		k := v.look()
		for i, axis := range []string{"x", "y", "z"} {
			row(axis, "Target "+strings.ToUpper(axis), fmt.Sprintf("%+.2f", k.Target[i]), number{now: k.Target[i], lo: -endless, hi: endless})
		}
		return "Aim relative to the head. The eyes turn first, then the head follows."
	default:
		row("weight", "Weight", fmt.Sprintf("%.2f", v.expressionValue()), number{now: v.expressionValue(), hi: 1})
		return "The preview combines this expression with speech and blinks. Each step changes the expression by 0.05."
	}
}

func (v *poseEditor) keyNote(i int) string {
	line := v.sample.Line()
	at := v.keys()[i]
	if at > line.Length {
		return "Beyond end"
	}
	switch v.tracks[v.track].kind {
	case speechTrackKind:
		k := line.Script.Speech.Cues[i]
		if k.Viseme == "" {
			return "Rest"
		}
		return fmt.Sprintf("%s   %.2f", strings.TrimPrefix(k.Viseme, "viseme."), k.Weight)
	case expressionTrack:
		for _, tr := range line.Script.Expression {
			if tr.Morph == v.name() {
				return fmt.Sprintf("%.2f", tr.Keys[i].Value)
			}
		}
	}
	return fmt.Sprintf("Frame %d", nearestFrame(at, line.FPS))
}

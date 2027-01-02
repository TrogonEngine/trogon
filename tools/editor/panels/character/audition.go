package character

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
)

// Pose is a body pose: one rotation per body track, in track order.
type Pose []JointKey

// Motion is a line's body motion. It implements [characters.Body]: its
// pose depends only on the cursor.
type Motion []JointTrack

// Pose samples every track at the cursor into dst. JointKey.At holds the
// cursor.
func (m Motion) Pose(at time.Duration, dst Pose) Pose {
	dst = dst[:0]
	for _, tr := range m {
		keys := tr.Keys
		j := sort.Search(len(keys), func(j int) bool { return keys[j].At >= at })
		var k JointKey
		switch {
		case j == 0:
			k = keys[0]
		case j == len(keys):
			k = keys[j-1]
		default:
			a, b := keys[j-1], keys[j]
			t := float64(at-a.At) / float64(b.At-a.At)
			k = JointKey{Yaw: mix(a.Yaw, b.Yaw, t), Pitch: mix(a.Pitch, b.Pitch, t), Roll: mix(a.Roll, b.Roll, t)}
		}
		k.At = at
		dst = append(dst, k)
	}
	return dst
}

func mix(a, b, t float64) float64 { return a + (b-a)*t }

// TickRate is how many times a second an audition steps, as Studio's
// simulation does.
const TickRate = 60

// Audition plays one dialogue line on a copy of the character: speech,
// expression, blinks, gaze and body from one cursor. It holds its own
// copy of the line and of the assembled character, so it cannot change
// the preset, its journal or a source. Frames depend only on the cursor:
// a replay, seek or pause samples the same weights for the same time.
type Audition struct {
	// MuteBody previews the embedded clip without the authored additive
	// joint track. Speech, gaze and the original key data are unchanged.
	MuteBody  bool
	offsets   map[string]JointOffset
	sources   map[string]string
	clip      *clipPlayer
	line      Line
	frame     time.Duration // one authored animation frame
	performer characters.Performer[Pose]
	from      time.Duration // the cursor at the last seek
	ticks     int64         // ticks run since the last seek
	paused    bool
	// Face and Body are the latest sample.
	Face characters.Frame
	Body Pose
}

// StartAudition assembles the preset from fsys and starts the line at 0.
func StartAudition(fsys fs.FS, p *Preset, line string) (*Audition, error) {
	// Validate imported binary keys (including non-finite floats) before
	// making the JSON copy for the audition.
	asm, err := Assemble(fsys, p)
	if err != nil {
		return nil, err
	}
	return assembledAudition(asm, p, line)
}

func assembledAudition(asm *Assembly, p *Preset, line string) (*Audition, error) {
	p = p.Clone()
	l, ok := p.Line(line)
	if !ok {
		return nil, fmt.Errorf("no line %q", line)
	}
	return performLine(asm, p, l)
}

// performLine keeps l, which the caller must not change afterwards.
func performLine(asm *Assembly, p *Preset, l Line) (*Audition, error) {
	perf, err := asm.perform(l)
	if err != nil {
		return nil, err
	}
	clip, err := l.Clip.compile(asm.Joints)
	if err != nil {
		return nil, err
	}
	a := &Audition{offsets: asm.Offsets, clip: clip, line: l, frame: time.Second / time.Duration(l.FPS), performer: perf}
	a.sources = map[string]string{}
	for _, j := range asm.Joints {
		a.sources[j] = p.jointRole(j)
	}
	a.sample()
	return a, nil
}

// Line is the line being auditioned.
func (a *Audition) Line() Line { return a.line }

// FrameTime is one authored animation frame.
func (a *Audition) FrameTime() time.Duration { return a.frame }

// Cursor is the audio cursor: where in the line the audition is.
func (a *Audition) Cursor() time.Duration {
	return min(a.line.Length, a.from+time.Duration(a.ticks*int64(time.Second)/TickRate))
}

// Done reports whether the cursor reached the end of the line.
func (a *Audition) Done() bool { return a.Cursor() >= a.line.Length }

// Paused reports whether Step holds the cursor.
func (a *Audition) Paused() bool { return a.paused }

// SetPaused holds or releases the cursor. Sampling is unchanged.
func (a *Audition) SetPaused(p bool) { a.paused = p }

// Seek moves the cursor, clamped to the line, and samples there.
func (a *Audition) Seek(at time.Duration) {
	a.from, a.ticks = max(0, min(a.line.Length, at)), 0
	a.sample()
}

// Step advances the cursor one tick, unless paused or done, and samples.
func (a *Audition) Step() error {
	if a.performer.Face == nil {
		return errors.New("audition stopped")
	}
	if !a.paused && !a.Done() {
		a.ticks++
	}
	a.sample()
	return nil
}

func (a *Audition) sample() {
	a.clip.sample(a.Cursor())
	a.Body = a.performer.Sample(a.Cursor(), &a.Face, a.Body)
}

// Head is the head joint's yaw and pitch: the body's head track plus the
// gaze's head offset.
func (a *Audition) Head() characters.Angles {
	h := a.Face.Head
	if a.MuteBody {
		return h
	}
	for i, tr := range a.line.Body {
		if a.role(tr.Joint) == "head" && i < len(a.Body) {
			h.Yaw += a.Body[i].Yaw
			h.Pitch += a.Body[i].Pitch
		}
	}
	return h
}

// Viseme is the cue the speech track has active at the cursor, or "" at
// rest.
func (a *Audition) Viseme() string { return a.line.Viseme(a.Cursor()) }

// Viseme is the cue a line's speech has active at a time, or "" at rest.
func (l Line) Viseme(at time.Duration) string {
	cues := l.Script.Speech.Cues
	j := sort.Search(len(cues), func(j int) bool { return cues[j].At > at }) - 1
	if j < 0 {
		return ""
	}
	return cues[j].Viseme
}

package character

import (
	"fmt"
	"reflect"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
)

// Machine uses the engine's guards, priority order and interruption rules.
// Each state plays the embedded body clip of a line, without its dialogue.
// An empty line holds the rest pose for a one-second cycle.
type Machine struct {
	Entry       string            `json:"entry"`
	States      []MotionState     `json:"states"`
	Parameters  []anim.Parameter  `json:"parameters,omitempty"`
	Transitions []anim.Transition `json:"transitions,omitempty"`
	Saved       *Checkpoint       `json:"checkpoint,omitempty"`
}

type MotionState struct {
	Name   string        `json:"name"`
	Line   string        `json:"line,omitempty"`
	Loop   bool          `json:"loop,omitempty"`
	Events []anim.Marker `json:"markers,omitempty"`
}

type Checkpoint struct {
	Tick  uint64          `json:"tick"`
	State anim.GraphState `json:"state"`
}

// Preserve checkpoints across unrelated edits. A changed source track or
// graph invalidates the old playheads, even if the state indices still fit.
func (p *Preset) invalidateCheckpoint(before *Preset) {
	m, old := p.Machine, before.Machine
	if m == nil || m.Saved == nil || old == nil || !reflect.DeepEqual(m.Saved, old.Saved) {
		return
	}
	if !reflect.DeepEqual(m, old) {
		m.Saved = nil
		return
	}
	for _, s := range m.States {
		if s.Line == "" {
			continue
		}
		l, _ := p.Line(s.Line)
		prev, _ := before.Line(s.Line)
		if !reflect.DeepEqual(l.Clip, prev.Clip) {
			m.Saved = nil
			return
		}
	}
}

// Playback owns the graph clock and a pose for the character viewport.
// Pose is sampled by Playback only, never by the dialogue transport.
type Playback struct {
	Graph *anim.Graph
	Checkpoint
	Pose *Audition
}

func (m *Machine) Preview(p *Preset, a *Assembly) (*Playback, error) {
	if m == nil || a == nil || p == nil {
		return nil, fmt.Errorf("missing machine or character")
	}
	spec := anim.GraphSpec{Entry: m.Entry, Parameters: m.Parameters, Transitions: m.Transitions}
	player := &clipPlayer{index: map[string]int{}}
	r := &player.rig
	for i, name := range a.Joints {
		player.index[name] = i
	}
	r.Joints = make([]anim.Joint, max(1, len(a.Joints)))
	for i := range r.Joints {
		r.Joints[i] = anim.Joint{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()}
	}
	// Several states can reuse one set of keys with different markers.
	type motion struct {
		duration uint16
		tracks   []anim.Track
	}
	sources := map[string]motion{"": {TickRate, make([]anim.Track, len(r.Joints))}}
	for _, s := range m.States {
		clip := anim.Clip{Name: s.Name, Duration: TickRate, Loop: s.Loop, Events: s.Events}
		src, exists := sources[s.Line]
		if !exists {
			l, ok := p.Line(s.Line)
			if !ok || l.Clip == nil {
				return nil, fmt.Errorf("state %q needs a body clip on line %q", s.Name, s.Line)
			}
			from, err := l.Clip.compile(a.Joints)
			if err != nil {
				return nil, err
			}
			src = motion{from.rig.Clips[0].Duration, make([]anim.Track, len(r.Joints))}
			for name, j := range from.index {
				src.tracks[player.index[name]] = from.rig.Tracks[0][j]
			}
			sources[s.Line] = src
		}
		clip.Duration = src.duration
		r.Clips = append(r.Clips, clip)
		r.Tracks = append(r.Tracks, src.tracks)
		spec.States = append(spec.States, anim.State{Name: s.Name, Clip: s.Name})
	}
	g, err := spec.Compile(r)
	if err != nil {
		return nil, err
	}
	player.pose = r.NewPose()
	pose := &Audition{clip: player, offsets: a.Offsets, line: Line{Length: time.Duration(1<<63 - 1)}}
	pose.Face.Weights = a.Controls()
	v := &Playback{Graph: g, Pose: pose}
	v.State = g.Start()
	if m.Saved != nil {
		if err := g.Check(&m.Saved.State); err != nil {
			return nil, fmt.Errorf("checkpoint: %w", err)
		}
		v.Checkpoint = *m.Saved
		if (v.Tick == 0) != (v.State.Playing == 0) {
			return nil, fmt.Errorf("checkpoint tick and playheads disagree")
		}
	}
	v.sample()
	return v, nil
}

func (v *Playback) Step(emit func(uint16)) {
	v.Graph.Advance(&v.State, uint32(anim.One), emit)
	v.Tick++
	v.sample()
}

func (v *Playback) sample() {
	v.Graph.Pose(&v.State, v.Pose.clip.pose)
	// A bounded cursor gives the mesh cache a new key on each step.
	v.Pose.from = time.Duration(v.Tick%(24*60*60*TickRate)) * time.Second / TickRate
}

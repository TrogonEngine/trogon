// Package posegraph connects gameplay animation state machines to the
// renderer. Simulation owns clocks, transitions, markers and root motion.
// Playback only reads the resulting states on the render thread.
package posegraph

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Player is the playback operation on render.Renderer.
type Player interface {
	SetPosePlayback(*render.PoseClip, []render.PoseTrack) error
}

type span struct {
	first  int
	length uint32
}

// Playback holds one shared sample table for actors using the same rig.
// Use Graph.Start and Graph.Advance to drive each actor. Treat the rig and
// compiled graph as immutable. Use one Playback per rendering thread.
type Playback struct {
	Graph *anim.Graph
	// Adjust has a function for each actor that changes the pose of its graph,
	// such as for inverse kinematics, aiming or an inertialized transition. It
	// may be shorter than the actors. One without a function, or with nil,
	// keeps the graph's pose and can play from the table.
	Adjust []func(anim.Pose)

	shared int
	clip   *render.PoseClip
	frames map[string]span
	tracks []render.PoseTrack
	pose   anim.Pose
	model  []mgl32.Mat4
}

// Compile samples every clip tick, including the held final frame.
// maxBytes limits the shared matrix table. Pass the device storage binding
// limit, a smaller application budget, or zero to evaluate every pose.
// Blend spaces and states that do not fit are evaluated in each frame.
func Compile(spec anim.GraphSpec, rig *anim.Rig, maxBytes uint64) (*Playback, error) {
	graph, err := spec.Compile(rig)
	if err != nil {
		return nil, err
	}
	n := len(rig.Joints)
	if n == 0 || n > gfx.MaxPaletteJoints {
		return nil, fmt.Errorf("posegraph: unsupported palette size %d", n)
	}
	b := &Playback{Graph: graph, pose: rig.NewPose(), model: make([]mgl32.Mat4, n), frames: make(map[string]span)}
	maxFrames := min(uint64(1<<24), min(maxBytes, uint64(math.MaxInt))/(64*uint64(n)))
	lengths := make(map[string]uint32, len(rig.Clips))
	for _, c := range rig.Clips {
		lengths[c.Name] = uint32(c.Duration)
	}
	baked := make(map[string]span)
	var samples []mgl32.Mat4
	for i, state := range spec.States {
		if state.Clip == "" {
			continue
		}
		// Rates, transitions and markers affect the playhead, not the
		// sampled geometry. Reuse the table across aliases of the same clip.
		if f, ok := baked[state.Clip]; ok {
			b.frames[state.Name] = f
			continue
		}
		ticks := lengths[state.Clip]
		first := len(samples) / n
		if uint64(first)+uint64(ticks)+1 > maxFrames {
			continue
		}
		st := graph.Start()
		st.Playing = 1
		st.Heads[0] = anim.Playhead{State: uint16(i), Length: ticks * uint32(anim.One)}
		if graph.Current(&st) != state.Name {
			return nil, errors.New("posegraph: unexpected compiled state order")
		}
		b.frames[state.Name] = span{first, st.Heads[0].Length}
		baked[state.Clip] = b.frames[state.Name]
		for k := uint32(0); k <= ticks; k++ {
			st.Heads[0].Time = k * uint32(anim.One)
			samples = slices.Grow(samples, n)[:len(samples)+n]
			b.sample(&st, samples[len(samples)-n:])
		}
	}
	if len(samples) > 0 {
		b.clip, err = render.NewPoseClip(n, samples)
		if err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (b *Playback) sample(s *anim.GraphState, skin []mgl32.Mat4) {
	b.Graph.Pose(s, b.pose)
	b.Graph.Rig().Matrices(b.pose, b.model, skin)
}

// track finds an actor's pose in the table. Between two ticks of a clip the
// pose is a mix of their matrices.
func (b *Playback) track(actor int, s *anim.GraphState) (render.PoseTrack, bool) {
	if s.Playing != 1 || actor < len(b.Adjust) && b.Adjust[actor] != nil {
		return render.PoseTrack{}, false
	}
	h := s.Heads[0]
	f, ok := b.frames[b.Graph.Current(s)]
	if !ok || h.Length != f.length {
		return render.PoseTrack{}, false
	}
	return render.PoseTrack{Frame: float32(float64(f.first) + float64(h.Time)/float64(anim.One))}, true
}

// Shared returns how many actors the renderer plays from the table since the
// last Apply. The others have their own matrices in the packet.
func (b *Playback) Shared() int { return b.shared }

// Apply adds a palette for each actor and returns the first: actor i has
// palette first+i. It owns the renderer's playback binding.
//
// Call it before anything else adds a palette. Each actor that plays one clip
// then comes from the shared table, and one in a fade, in a blend space, in a
// state outside the table or with an Adjust function has its own matrices, in
// the same frame. Other characters can add their palettes afterwards. In a
// packet that already has palettes, the actors' matrices are all written into
// the packet, which looks the same and costs more to upload.
//
// Keep the order of the actors from frame to frame. Call Apply without actors
// to release the playback binding.
func (b *Playback) Apply(r Player, p *gfx.FramePacket, actors []anim.GraphState) (first uint32, err error) {
	if b == nil || b.Graph == nil || len(b.model) == 0 {
		return 0, errors.New("posegraph: call Compile before Apply")
	}
	n := len(b.model)
	if r == nil || p == nil {
		return 0, errors.New("posegraph: expected a renderer and a packet")
	}
	if len(actors) > (gfx.MaxFrameJoints-min(len(p.Joints), gfx.MaxFrameJoints))/n {
		return 0, fmt.Errorf("posegraph: %d actors with %d joints do not fit the packet", len(actors), n)
	}
	b.tracks = slices.Grow(b.tracks[:0], len(actors))
	found := 0
	for i := range actors {
		if err := b.Graph.Check(&actors[i]); err != nil {
			return 0, fmt.Errorf("posegraph: actor %d: %w", i, err)
		}
		track, ok := b.track(i, &actors[i])
		if ok {
			found++
		} else {
			track.Packet = true
		}
		b.tracks = append(b.tracks, track)
	}
	b.shared = 0
	play := len(actors) > 0 && b.clip != nil && len(p.Palettes) == 0 && len(p.Joints) == 0
	if play {
		err = r.SetPosePlayback(b.clip, b.tracks)
	} else {
		err = r.SetPosePlayback(nil, nil)
	}
	if err != nil {
		return 0, err
	}
	if play {
		b.shared = found
	}
	first = uint32(len(p.Palettes)) + 1
	for i := range actors {
		_, joints := p.AddPalette(n)
		switch track := b.tracks[i]; {
		case track.Packet:
			b.Graph.Pose(&actors[i], b.pose)
			if i < len(b.Adjust) && b.Adjust[i] != nil {
				b.Adjust[i](b.pose)
			}
			b.Graph.Rig().Matrices(b.pose, b.model, joints)
		case play:
			clear(joints)
		default:
			b.clip.Sample(track, joints)
		}
	}
	return first, nil
}

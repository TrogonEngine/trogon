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
	anim "github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render"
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
	Graph  *anim.Graph
	clip   *render.PoseClip
	frames map[string]span
	tracks []render.PoseTrack
	pose   anim.Pose
	model  []mgl32.Mat4
}

// Compile samples integer clip ticks, including the held final frame.
// maxBytes limits the shared matrix table. Pass the device storage binding
// limit, a smaller application budget, or zero for exact host sampling only.
// Blend spaces and states that do not fit stay available through Graph.Pose.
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

func (b *Playback) track(s *anim.GraphState) (render.PoseTrack, bool) {
	if s.Playing != 1 {
		return render.PoseTrack{}, false
	}
	h := s.Heads[0]
	f, ok := b.frames[b.Graph.Current(s)]
	if !ok || h.Length != f.length || h.Time%uint32(anim.One) != 0 {
		return render.PoseTrack{}, false
	}
	return render.PoseTrack{Frame: float32(f.first + int(h.Time/uint32(anim.One)))}, true
}

// Apply owns the renderer playback binding and the packet's entire palette
// array. Start with empty Palettes and Joints. Actor i uses palette i+1.
// A true result selects the shared clip. The renderer may still sample it
// on the CPU on unsupported devices. If any actor needs a fade, fractional
// tick or unsampled state, the whole batch uses exact graph matrices.
// Call Apply with an empty state slice to release the playback binding.
func (b *Playback) Apply(r Player, p *gfx.FramePacket, actors []anim.GraphState) (bool, error) {
	if b == nil || b.Graph == nil || len(b.model) == 0 {
		return false, errors.New("posegraph: call Compile before Apply")
	}
	n := len(b.model)
	if r == nil || p == nil || len(p.Palettes) != 0 || len(p.Joints) != 0 || len(actors) > gfx.MaxFrameJoints/n {
		return false, errors.New("posegraph: expected a renderer and empty palette arrays with enough joint capacity")
	}
	b.tracks = slices.Grow(b.tracks[:0], len(actors))
	shared := len(actors) > 0 && b.clip != nil
	for i := range actors {
		if err := b.Graph.Check(&actors[i]); err != nil {
			return false, fmt.Errorf("posegraph: actor %d: %w", i, err)
		}
		track, ok := b.track(&actors[i])
		shared = shared && ok
		b.tracks = append(b.tracks, track)
	}
	var err error
	if shared {
		err = r.SetPosePlayback(b.clip, b.tracks)
	} else {
		err = r.SetPosePlayback(nil, nil)
	}
	if err != nil {
		return false, err
	}
	for i := range actors {
		_, joints := p.AddPalette(n)
		if shared {
			clear(joints)
		} else {
			b.sample(&actors[i], joints)
		}
	}
	return shared, nil
}

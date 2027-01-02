package character

import (
	"fmt"
	"io/fs"
	"math"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
)

// BodyClip embeds bind-relative motion in the preset. Playback never
// reopens the source asset, so recovery and undo reproduce the same pose.
type BodyClip struct {
	Source   string        `json:"source"`
	Name     string        `json:"name"`
	Channels []ClipChannel `json:"channels"`
}

// ClipChannel animates a local joint property. Translation is a parent-space
// offset, rotation a local XYZW quaternion and scale a per-axis multiplier.
type ClipChannel struct {
	Check *LoopCheck `json:"check,omitempty"`
	Joint string     `json:"joint"`
	Path  string     `json:"path"`
	Step  bool       `json:"step,omitempty"`
	Keys  []ClipKey  `json:"keys"`
}

type ClipKey struct {
	Tick  float32    `json:"tick"` // fractional 60 Hz tick
	Value [4]float32 `json:"value"`
}

const (
	maxClipTicks    = 60 * 60 * 10
	maxClipKeys     = 65536
	maxClipChannels = 768
)

func (c *BodyClip) Duration() time.Duration {
	var tick float32
	for _, ch := range c.Channels {
		if n := len(ch.Keys); n > 0 {
			tick = max(tick, ch.Keys[n-1].Tick)
		}
	}
	return time.Duration(math.Round(float64(tick) * float64(time.Second) / TickRate))
}

type clipPlayer struct {
	loop  time.Duration // the clip starts again after this long, 0 for never
	rig   anim.Rig
	pose  anim.Pose
	index map[string]int
}

func quaternion(v [4]float32) mgl32.Quat { return mgl32.Quat{V: mgl32.Vec3{v[0], v[1], v[2]}, W: v[3]} }

func validVector(v [4]float32) bool {
	for _, x := range v {
		if !(x >= -1e6 && x <= 1e6) {
			return false
		}
	}
	return true
}

// Compile only joint-local tracks. The mesh retains its original hierarchy,
// inverse bind matrices and palette order.
func (c *BodyClip) compile(joints []string) (*clipPlayer, error) {
	if c == nil {
		return nil, nil
	}
	if c.Name == "" || !fs.ValidPath(c.Source) || !IsSource(c.Source) || len(c.Channels) == 0 || len(c.Channels) > maxClipChannels {
		return nil, fmt.Errorf("invalid motion clip %q", c.Name)
	}
	p := &clipPlayer{index: make(map[string]int)}
	tracks := []anim.Track{}
	total := 0
	var end float32
	for _, ch := range c.Channels {
		if ch.Joint == "" || !slices.Contains(joints, ch.Joint) {
			return nil, fmt.Errorf("unknown joint %q", ch.Joint)
		}
		i, ok := p.index[ch.Joint]
		if !ok {
			i = len(tracks)
			p.index[ch.Joint] = i
			tracks = append(tracks, anim.Track{})
			p.rig.Joints = append(p.rig.Joints, anim.Joint{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()})
		}
		tr := &tracks[i]
		if len(ch.Keys) == 0 || len(ch.Keys) > maxClipKeys-total {
			return nil, fmt.Errorf("invalid key count for %s", ch.Joint)
		}
		total += len(ch.Keys)
		last := float32(-1)
		for j, k := range ch.Keys {
			if !(k.Tick >= 0 && k.Tick > last && k.Tick <= maxClipTicks) || !validVector(k.Value) {
				return nil, fmt.Errorf("invalid key %d for %s", j, ch.Joint)
			}
			last = k.Tick
			end = max(end, k.Tick)
			switch ch.Path {
			case "rotation":
				q := quaternion(k.Value)
				if math.Abs(float64(q.Len())-1) > 0.001 {
					return nil, fmt.Errorf("invalid rotation for %s", ch.Joint)
				}
				if j == 0 && len(tr.Rotation) > 0 {
					return nil, fmt.Errorf("duplicate rotation for %s", ch.Joint)
				}
				tr.Rotation = append(tr.Rotation, anim.Key[mgl32.Quat]{Tick: k.Tick, Value: q.Normalize(), Step: ch.Step})
			case "translation", "scale":
				dst := &tr.Position
				if ch.Path == "scale" {
					dst = &tr.Scale
				}
				if j == 0 && len(*dst) > 0 {
					return nil, fmt.Errorf("duplicate %s for %s", ch.Path, ch.Joint)
				}
				*dst = append(*dst, anim.Key[mgl32.Vec3]{Tick: k.Tick, Value: mgl32.Vec3{k.Value[0], k.Value[1], k.Value[2]}, Step: ch.Step})
			default:
				return nil, fmt.Errorf("unsupported channel %q", ch.Path)
			}
		}
	}
	p.rig.Tracks = [][]anim.Track{tracks}
	p.rig.Clips = []anim.Clip{{Name: c.Name, Duration: uint16(max(1, math.Ceil(float64(end))))}}
	if err := p.rig.Validate(); err != nil {
		return nil, err
	}
	p.pose = p.rig.NewPose()
	return p, nil
}

func (p *clipPlayer) sample(at time.Duration) {
	if p == nil {
		return
	}
	if p.loop > 0 {
		at %= p.loop
	}
	t := uint64(min(at, 10*time.Minute)) * TickRate * anim.One
	p.rig.SampleClip(p.pose, 0, (t+uint64(time.Second)/2)/uint64(time.Second))
}

// ClipTransform applies the sampled local delta before the authored
// performance. Keep translation outside the rotated and scaled basis.
func (a *Audition) ClipTransform(joint string, bind mgl32.Mat4) mgl32.Mat4 {
	if a == nil || a.clip == nil {
		return bind
	}
	i, ok := a.clip.index[joint]
	if !ok {
		return bind
	}
	local := a.clip.pose[i]
	var scale mgl32.Vec3
	for j := range 3 {
		axis := bind.Col(j).Vec3()
		scale[j] = axis.Len()
		if scale[j] < 1e-8 {
			return bind
		}
	}
	if bind.Mat3().Det() < 0 {
		scale[0] = -scale[0]
	}
	for j := range 3 {
		for k := range 3 {
			bind[j*4+k] /= scale[j]
		}
		bind[12+j] += local.Position[j]
		local.Scale[j] *= scale[j]
	}
	local.Position = mgl32.Vec3{}
	return bind.Mul4(local.Matrix())
}

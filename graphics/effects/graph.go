package effects

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Graph connects named events to reusable emitters. Time is in 60 Hz
// ticks, shared with FramePacket. Clips are independent of submission order.
type Graph struct {
	Emitters []Template
	Clips    []Clip
}
type Template struct {
	Name   string
	Source gfx.GPUEmitter
	Look   gfx.ParticleLook
}
type Clip struct {
	Folder               string `json:"folder,omitempty"`
	Locked               bool   `json:"locked,omitempty"`
	Event                string
	Template             int
	Delay, Duration      uint32
	Offset               mgl32.Vec3
	Size, Opacity, Speed []Key
}
type Key struct {
	Tick  uint32
	Value float32
}
type Event struct {
	Name   string
	Tick   uint64
	Origin mgl32.Vec3
	Seed   uint32
}

func (g Graph) Validate() error {
	if len(g.Emitters) == 0 || len(g.Emitters) > 64 || len(g.Clips) == 0 || len(g.Clips) > 256 {
		return fmt.Errorf("effects: expected 1–64 templates and 1–256 clips")
	}
	for i, t := range g.Emitters {
		s := t.Source
		if t.Name == "" || s.Count == 0 || s.Count > gfx.MaxEmitterParticles || s.Lifetime == 0 || s.Lifetime > 1<<24 || s.Distance < 0 || s.Significance < 0 || s.Significance > 1 || s.Restitution < 0 || s.Restitution > 1 || s.FieldSize < 0 || s.TrailSeconds < 0 || s.Mesh != 0 && (s.Ribbon || s.TrailSeconds > 0) || min(s.Start[0], s.Start[1], s.End[0], s.End[1]) < 0 || t.Look.Blend > gfx.ParticleUnseen || !(t.Look.Heat >= 0 && t.Look.Heat <= 100) {
			return fmt.Errorf("effects: invalid template %d", i)
		}
	}
	for i, c := range g.Clips {
		if !validFolder(c.Folder) || c.Event == "" || c.Template < 0 || c.Template >= len(g.Emitters) || c.Duration == 0 || c.Duration > 1<<24 {
			return fmt.Errorf("effects: invalid event link %d", i)
		}
		for _, curve := range [][]Key{c.Size, c.Opacity, c.Speed} {
			for j, k := range curve {
				if k.Tick > c.Duration || j > 0 && curve[j-1].Tick >= k.Tick || !(k.Value >= 0 && k.Value <= 1024) {
					return fmt.Errorf("effects: invalid key %d in clip %d", j, i)
				}
			}
		}
	}
	return nil
}
func sampleCurve(keys []Key, tick float32) float32 {
	if len(keys) == 0 {
		return 1
	}
	j, _ := slices.BinarySearchFunc(keys, tick, func(k Key, t float32) int {
		if float32(k.Tick) < t {
			return -1
		}
		if float32(k.Tick) > t {
			return 1
		}
		return 0
	})
	if j == 0 {
		return keys[0].Value
	}
	if j == len(keys) {
		return keys[j-1].Value
	}
	a, b := keys[j-1], keys[j]
	return a.Value + (b.Value-a.Value)*((tick-float32(a.Tick))/float32(b.Tick-a.Tick))
}

// Append samples only the event envelopes. Births, trajectories, contacts,
// visibility, sorting and draws remain on the GPU. Events may overlap.
func (g Graph) Append(p *gfx.FramePacket, events []Event) error {
	if err := g.Validate(); err != nil {
		return err
	}
	if !(p.Alpha >= 0 && p.Alpha <= 1) {
		return fmt.Errorf("effects: invalid subframe")
	}
	for _, ev := range events {
		if ev.Tick > p.Tick {
			continue
		}
		for _, c := range g.Clips {
			if ev.Name != c.Event || p.Tick-ev.Tick < uint64(c.Delay) {
				continue
			}
			start := ev.Tick + uint64(c.Delay)
			age := p.Tick - start
			if age >= uint64(c.Duration) {
				continue
			}
			t := g.Emitters[c.Template]
			s := t.Source
			if s.Burst && age >= uint64(s.Lifetime) {
				continue
			}
			s.StartTick = start
			s.Origin = s.Origin.Add(ev.Origin).Add(c.Offset)
			s.Seed ^= ev.Seed
			tick := float32(age) + p.Alpha
			size, speed := sampleCurve(c.Size, tick), sampleCurve(c.Speed, tick)
			s.Start, s.End = s.Start.Mul(size), s.End.Mul(size)
			opacity := sampleCurve(c.Opacity, tick)
			if s.Mesh == 0 && t.Look.Blend == gfx.ParticlePremultiplied {
				s.Color = s.Color.Vec3().Mul(opacity).Vec4(s.Color[3])
			}
			s.Color[3] = min(1, s.Color[3]*opacity)
			s.Velocity, s.Jitter = s.Velocity.Mul(speed), s.Jitter.Mul(speed)
			s.Look = 0
			if s.Mesh == 0 {
				idx := slices.Index(p.Looks, t.Look)
				if idx < 0 {
					idx = len(p.Looks)
					p.Looks = append(p.Looks, t.Look)
				}
				s.Look = uint32(idx + 1)
			}
			p.GPUEmitters = append(p.GPUEmitters, s)
		}
	}
	return nil
}

// Showcase is a reusable event library and the starting point for Studio.
func Showcase() Graph {
	var g Graph
	for i, name := range []string{"Explosion", "Fire", "Sparks", "Rain", "Smoke"} {
		s := gfx.GPUEmitter{Count: 128, Lifetime: 60, Seed: uint32(i + 17), Distance: 36, Significance: 1, Color: mgl32.Vec4{3, .6, .08, 1}, Start: mgl32.Vec2{.1, .1}, End: mgl32.Vec2{.02, .02}, Jitter: mgl32.Vec3{.4, .4, .4}}
		look := gfx.ParticleLook{Blend: gfx.ParticleAdditive, Soft: .04}
		switch name {
		case "Explosion":
			s.Burst = true
			s.Jitter = mgl32.Vec3{2, 2, 2}
			s.Acceleration[1] = -3
		case "Fire":
			s.Velocity[1] = 1.25
			s.Origin[1] = -.65
			s.Spread[0] = .18
			s.Significance = .75
		case "Sparks":
			s.DepthCollision = true
			s.Restitution = .45
			s.TrailSeconds = .06
			s.Start = mgl32.Vec2{.012, .012}
			s.End = mgl32.Vec2{}
			s.Jitter = mgl32.Vec3{1.6, 1, .7}
			s.Velocity[1] = 2
			s.Acceleration[1] = -6
		case "Rain":
			s.DepthCollision = true
			s.Count = 256
			s.Spread = mgl32.Vec3{2, .2, 1}
			s.Origin[1] = 2
			s.Velocity[1] = -4
			s.TrailSeconds = .035
			s.Start = mgl32.Vec2{.009, .009}
			s.End = s.Start
			s.Color = mgl32.Vec4{.38, .54, .85, .65}
			s.Significance = .5
		case "Smoke":
			s.Color = mgl32.Vec4{.6, .6, .6, .65}
			s.Start = mgl32.Vec2{.16, .16}
			s.End = mgl32.Vec2{.48, .48}
			s.Velocity[1] = 1
			s.Origin[1] = -.65
			s.Count = 32
			look = gfx.ParticleLook{Light: .95, Scatter: .55, Round: .7, Soft: .12}
		}
		g.Emitters = append(g.Emitters, Template{Name: name, Source: s, Look: look})
		g.Clips = append(g.Clips, Clip{Template: i, Event: name, Duration: 240, Size: []Key{{0, 1}, {30, 1.25}, {60, 1}}, Opacity: []Key{{0, 1}, {180, 1}, {240, 0}}})
	}
	return g
}

func LoadGraph(data []byte) (Graph, error) {
	var g Graph
	if err := json.Unmarshal(data, &g, json.RejectUnknownMembers(true)); err != nil {
		return Graph{}, err
	}
	if err := g.Validate(); err != nil {
		return Graph{}, err
	}
	return g, nil
}
func (g Graph) Save() ([]byte, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(g, jsontext.WithIndent("  "))
}

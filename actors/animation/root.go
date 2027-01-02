package anim

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
)

// Motion is a rigid movement in the character's own space.
type Motion struct {
	Translation mgl32.Vec3
	Rotation    mgl32.Quat
}

// Still is no movement.
func Still() Motion { return Motion{Rotation: mgl32.QuatIdent()} }

// Then follows m by n, where n is relative to where m ends. Accumulate a
// character's placement with placement = placement.Then(delta).
func (m Motion) Then(n Motion) Motion {
	return Motion{m.Translation.Add(m.Rotation.Rotate(n.Translation)), unit(m.Rotation.Mul(n.Rotation))}
}

func (m Motion) inverse() Motion {
	q := m.Rotation.Conjugate()
	return Motion{q.Rotate(m.Translation.Mul(-1)), q}
}

func (m Motion) repeat(n uint64) Motion {
	out := Still()
	for ; n > 0; n >>= 1 {
		if n&1 != 0 {
			out = out.Then(m)
		}
		m = m.Then(m)
	}
	return out
}

func (m Motion) blend(n Motion, w float32) Motion {
	if w >= 1 {
		return n
	}
	return Motion{lerp(m.Translation, n.Translation, w), mgl32.QuatSlerp(m.Rotation, n.Rotation, w)}
}

type RootMode string

const (
	RootNone   RootMode = ""
	RootPlanar RootMode = "planar" // X, Z and yaw, the bob stays in the pose
	RootFull   RootMode = "full"   // all translation and rotation
)

// Root moves the travel of one joint out of the pose and into the result of
// [Graph.Advance]. Y is up. Joints above it must not be animated.
type Root struct {
	Joint int
	Mode  RootMode
}

// rootTrack measures travel in model space from each clip's first frame.
type rootTrack struct {
	mode   RootMode
	joint  int
	parent Local
	first  []Motion // per clip, the joint's placement at tick zero
	cycle  []Motion // per clip, the travel of one pass
}

func (c *compiler) compileRoot() error {
	root := c.spec.Root
	if root.Mode == RootNone {
		return nil
	}
	if root.Mode != RootPlanar && root.Mode != RootFull {
		return fmt.Errorf("unknown root motion mode %q", root.Mode)
	}
	if root.Joint < 0 || root.Joint >= len(c.rig.Joints) {
		return fmt.Errorf("root motion joint %d does not exist", root.Joint)
	}
	t := rootTrack{mode: root.Mode, joint: root.Joint, parent: Identity()}
	for j := c.rig.Joints[root.Joint].Parent; j >= 0; j = c.rig.Joints[j].Parent {
		for i, tracks := range c.rig.Tracks {
			if len(tracks[j].Position)+len(tracks[j].Rotation)+len(tracks[j].Scale) > 0 {
				return fmt.Errorf("clip %q animates joint %d above root motion joint %d", c.rig.Clips[i].Name, j, root.Joint)
			}
		}
		t.parent = c.rig.Joints[j].Bind.then(t.parent)
	}
	for _, s := range t.parent.Scale {
		if mgl32.Abs(s) < 1e-6 {
			return fmt.Errorf("root motion joint %d has a parent scaled to zero", root.Joint)
		}
	}
	c.root = t
	for i, clip := range c.rig.Clips {
		c.root.first = append(c.root.first, t.place(c.rig.at(uint16(i), t.joint, 0)))
		c.root.cycle = append(c.root.cycle, c.rootAt(uint16(i), uint64(clip.Duration)*One))
	}
	return nil
}

func (r *Rig) at(clip uint16, joint int, tick uint64) Local {
	return r.Tracks[clip][joint].at(r.Joints[joint].Bind, tick)
}

// then places a child transform under l. It is exact without shear, so
// rotated joints need uniform scale above them.
func (l Local) then(c Local) Local {
	return Local{
		Position: l.Position.Add(l.Rotation.Rotate(scaled(l.Scale, c.Position))),
		Scale:    scaled(l.Scale, c.Scale),
		Rotation: unit(l.Rotation.Mul(c.Rotation)),
	}
}

func scaled(a, b mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{a[0] * b[0], a[1] * b[1], a[2] * b[2]} }

func (t *rootTrack) place(l Local) Motion {
	p := t.parent.then(l)
	return Motion{p.Position, p.Rotation}
}

func (t *rootTrack) travel(clip uint16, at Motion) Motion {
	first := t.first[clip]
	turn := unit(at.Rotation.Mul(first.Rotation.Conjugate()))
	if t.mode == RootPlanar {
		turn = unit(mgl32.Quat{W: turn.W, V: mgl32.Vec3{0, turn.V[1], 0}})
	}
	move := at.Translation.Sub(turn.Rotate(first.Translation))
	if t.mode == RootPlanar {
		move[1] = 0
	}
	return Motion{move, turn}
}

// rootAt returns the travel from the first frame to a tick.
func (g *Graph) rootAt(clip uint16, tick uint64) Motion {
	return g.root.travel(clip, g.root.place(g.rig.at(clip, g.root.joint, tick)))
}

// inPlace removes the travel from the root joint's own transform.
func (t *rootTrack) inPlace(clip uint16, l Local) Local {
	at := t.place(l)
	p := t.travel(clip, at).inverse().Then(at)
	back := t.parent.Rotation.Conjugate()
	v := back.Rotate(p.Translation.Sub(t.parent.Position))
	for i, s := range t.parent.Scale {
		v[i] /= s
	}
	l.Position, l.Rotation = v, unit(back.Mul(p.Rotation))
	return l
}

// delta is a mixture's movement from one point of the cycle to another,
// laps seams later.
func (g *Graph) delta(mix *[3]ClipWeight, t0, len0, t1, len1, laps uint64) Motion {
	var sum Local
	for _, c := range mix {
		if c.Weight == 0 {
			continue
		}
		d := g.rootAt(c.Clip, g.tick(c.Clip, t0, len0)).inverse()
		if laps > 0 {
			d = d.Then(g.root.cycle[c.Clip].repeat(laps))
		}
		d = d.Then(g.rootAt(c.Clip, g.tick(c.Clip, t1, len1)))
		sum.accumulate(Local{Position: d.Translation, Rotation: d.Rotation}, float32(c.Weight)/float32(One))
	}
	return Motion{sum.Position, unit(sum.Rotation)}
}

// tick converts a position in a state's cycle to a clip's own 16.16 tick. The
// product fits 64 bits because durations have 16.
func (g *Graph) tick(clip uint16, t, length uint64) uint64 {
	return t * (uint64(g.rig.Clips[clip].Duration) * One) / length
}
